package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/db"
)

func main() {
	if len(os.Args) != 1 {
		log.Fatal("invalid migration arguments")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		log.Fatal("invalid DATABASE_URL")
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		log.Fatalf("connect to the database: %v", err)
	}
	defer conn.Close(context.Background())
	if err := installBaseline(ctx, conn); err != nil {
		log.Fatal(err)
	}
	log.Print("database baseline verified")
}

func installBaseline(ctx context.Context, conn *pgx.Conn) error {
	baseline, err := db.Migrations.ReadFile("migrations/00001_platform.sql")
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(baseline))
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("start baseline transaction: %w", err)
	}
	defer tx.Rollback(context.Background())
	// Serialize initializers for this database. The next statement takes a new
	// snapshot after any earlier installer has committed.
	if _, err := tx.Exec(ctx, "SELECT pg_catalog.pg_advisory_xact_lock(802550)"); err != nil {
		return fmt.Errorf("acquire database baseline lock: %w", err)
	}

	var existing, recorded bool
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM pg_catalog.pg_namespace WHERE nspname IN ('management', 'auth', 'gateway', 'audit')),
		pg_catalog.to_regclass('gateway.schema_baseline') IS NOT NULL`).Scan(&existing, &recorded)
	if err != nil {
		return fmt.Errorf("inspect database baseline: %w", err)
	}
	mismatch := errors.New("database does not match the Sonaops baseline; use an empty database or restore a backup from this baseline")
	switch {
	case !existing:
		if _, err := tx.Exec(ctx, string(baseline)); err != nil {
			return fmt.Errorf("install database baseline: %w", err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO gateway.schema_baseline(digest) VALUES ($1)", digest); err != nil {
			return fmt.Errorf("record database baseline: %w", err)
		}
	case !recorded:
		return mismatch
	default:
		var installed string
		err := tx.QueryRow(ctx, "SELECT digest FROM gateway.schema_baseline WHERE singleton").Scan(&installed)
		if errors.Is(err, pgx.ErrNoRows) {
			return mismatch
		}
		if err != nil {
			return fmt.Errorf("read database baseline: %w", err)
		}
		if installed != digest {
			return mismatch
		}
		var complete bool
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM unnest(ARRAY[
				'management.products', 'management.api_groups', 'management.services',
				'management.apis', 'management.developers', 'management.applications',
				'auth.accounts', 'gateway.active', 'gateway.versions', 'audit.calls', 'audit.events'
			]) AS required(name) WHERE pg_catalog.to_regclass(required.name) IS NULL
		)`).Scan(&complete)
		if err != nil {
			return fmt.Errorf("verify database baseline relations: %w", err)
		}
		if !complete {
			return mismatch
		}
	}
	// An existing deployment can outlive the partition horizon while Server
	// is stopped. Prepare current coverage before Compose starts listening.
	if _, err := tx.Exec(ctx, "SELECT audit.prepare_call_partitions()"); err != nil {
		return fmt.Errorf("prepare call log partitions: %w", err)
	}
	var callLogsReady bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM audit.call_partitions() WHERE utc_day = (now() AT TIME ZONE 'UTC')::date
	)`).Scan(&callLogsReady)
	if err != nil {
		return fmt.Errorf("verify current call log partition: %w", err)
	}
	if !callLogsReady {
		return errors.New("current UTC call log partition is missing; retry initialization after database partition maintenance")
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit database baseline transaction: %w", err)
	}
	return nil
}
