package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const defaultAdminEmail = "admin@sonaops.local"

func initializeAdmin(ctx context.Context, db *pgxpool.Pool, passwordFile string) error {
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

	if !hasAdmin {
		raw, err := os.ReadFile(passwordFile)
		if err != nil {
			return errors.New("cannot read the initial administrator password from ADMIN_PASSWORD_FILE")
		}
		password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if strings.ContainsAny(password, "\r\n") {
			return errors.New("ADMIN_PASSWORD_FILE must contain a single password")
		}
		hash, err := passwordHash(password)
		if err != nil {
			return fmt.Errorf("invalid initial administrator password: %w", err)
		}
		var id string
		err = tx.QueryRow(ctx, `INSERT INTO auth.accounts(email,password_hash,role)
VALUES ($1,$2,'admin') ON CONFLICT (email) DO NOTHING RETURNING id::text`, defaultAdminEmail, string(hash)).Scan(&id)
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
	return tx.Commit(ctx)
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
	err = tx.QueryRow(ctx, `UPDATE auth.accounts SET password_hash=$1,must_change_password=false,temporary_password_expires_at=NULL,credential_version=credential_version+1
WHERE role='admin' RETURNING id::text,email`, string(hash)).Scan(&id, &email)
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
	_, err := fmt.Fprintf(output, "\n%s\n  Console URL    %s\n  Username      %s\n  Password      %s\n\nUse this password to sign in. Keep this output secure.\n\n",
		heading, origin, email, password)
	if err != nil {
		return errors.New("could not print administrator credentials; run reset-admin-password to generate a new password")
	}
	return nil
}
