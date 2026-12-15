package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const defaultAdminEmail = "admin@sonaops.local"

func initializeAdmin(ctx context.Context, db *pgxpool.Pool, consoleOrigin string, output io.Writer) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('sonaops.admin.bootstrap', 0))"); err != nil {
		return err
	}
	var initialized, hasAdmin bool
	err = tx.QueryRow(ctx, `SELECT
EXISTS (SELECT 1 FROM auth.initialization WHERE name='admin'),
EXISTS (SELECT 1 FROM auth.accounts WHERE role='admin')`).Scan(&initialized, &hasAdmin)
	if err != nil {
		return err
	}
	if initialized {
		if !hasAdmin {
			return errors.New("admin was initialized but is missing; restore the administrator from backup")
		}
		return nil
	}

	var password string
	if !hasAdmin {
		password = platform.Secret()[:24]
		hash, err := passwordHash(password)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO auth.accounts(email,password_hash,role,must_change_password,temporary_password_expires_at)
VALUES ($1,$2,'admin',true,$3) ON CONFLICT (email) DO NOTHING RETURNING id::text`, defaultAdminEmail, string(hash), time.Now().Add(temporaryPasswordTTL)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("default administrator email %s is already in use", defaultAdminEmail)
		}
		if err != nil {
			return err
		}
		if err := authAudit(ctx, tx, id, "identity.bootstrap", id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO auth.initialization(name) VALUES ('admin')"); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if password != "" {
		return printAdminCredentials(output, "Default administrator account created", consoleOrigin, defaultAdminEmail, password)
	}
	return nil
}

func ResetAdminPassword(ctx context.Context, db *pgxpool.Pool, consoleOrigin string, output io.Writer) error {
	password := platform.Secret()[:24]
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id, email string
	err = tx.QueryRow(ctx, `UPDATE auth.accounts SET password_hash=$1,must_change_password=true,temporary_password_expires_at=$2,credential_version=credential_version+1
WHERE role='admin' RETURNING id::text,email`, string(hash), time.Now().Add(temporaryPasswordTTL)).Scan(&id, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("administrator account not found")
	}
	if err != nil {
		return err
	}
	if err := revokeAccountSessions(ctx, tx, id); err != nil {
		return err
	}
	if err := authAudit(ctx, tx, "system", "identity.password.reset", id); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return printAdminCredentials(output, "Administrator password reset", consoleOrigin, email, password)
}

func revokeAccountSessions(ctx context.Context, tx pgx.Tx, id string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM auth.sessions WHERE account_id=$1", id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DELETE FROM auth.codes WHERE account_id=$1", id)
	return err
}

func printAdminCredentials(output io.Writer, heading, origin, email, password string) error {
	_, err := fmt.Fprintf(output, "\n%s\n  Console URL    %s\n  Username      %s\n  Initial password    %s\n\nChange the password on first sign-in within 24 hours. Keep this output secure.\n\n",
		heading, origin, email, password)
	if err != nil {
		return errors.New("could not print administrator credentials; run reset-admin-password to generate a new password")
	}
	return nil
}
