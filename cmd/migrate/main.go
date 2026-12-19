package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/db"
)

//go:embed baseline_structure.sql
var baselineStructureSQL string

var errBaselineMismatch = errors.New("database does not match the Sonaops baseline; use an empty database or restore a backup from this baseline")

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

	// PostgreSQL deparses expressions against the session settings. Set the
	// same reference environment for installation, restart, and restoration.
	if _, err := tx.Exec(ctx, `SET LOCAL search_path = pg_catalog;
SET LOCAL TimeZone = 'UTC';
SET LOCAL DateStyle = 'ISO, MDY';
SET LOCAL IntervalStyle = 'postgres';
SET LOCAL quote_all_identifiers = off;
SET LOCAL standard_conforming_strings = on`); err != nil {
		return fmt.Errorf("set database baseline verification environment: %w", err)
	}
	var existing, recorded bool
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM pg_namespace WHERE nspname IN ('management', 'auth', 'gateway', 'audit')),
		to_regclass('gateway.schema_baseline') IS NOT NULL`).Scan(&existing, &recorded)
	if err != nil {
		return fmt.Errorf("inspect database baseline: %w", err)
	}

	var installedStructure map[string]string
	if existing {
		if !recorded {
			return errBaselineMismatch
		}
		var installedDigest string
		err := tx.QueryRow(ctx, "SELECT digest, structure FROM gateway.schema_baseline WHERE singleton").Scan(&installedDigest, &installedStructure)
		if errors.Is(err, pgx.ErrNoRows) {
			return errBaselineMismatch
		}
		if err != nil {
			return fmt.Errorf("%w: read the recorded identity: %v", errBaselineMismatch, err)
		}
		if installedDigest != digest {
			return errBaselineMismatch
		}
	} else if _, err := tx.Exec(ctx, string(baseline)); err != nil {
		return fmt.Errorf("install database baseline: %w", err)
	}

	var currentStructure map[string]string
	if err := tx.QueryRow(ctx, baselineStructureSQL).Scan(&currentStructure); err != nil {
		return fmt.Errorf("verify database baseline structure: %w", err)
	}
	if existing {
		if err := verifyStructure(installedStructure, currentStructure); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, "INSERT INTO gateway.schema_baseline(digest, structure) VALUES ($1, $2)", digest, currentStructure); err != nil {
		return fmt.Errorf("record database baseline: %w", err)
	}

	var pointerValid bool
	if err := tx.QueryRow(ctx, activePointerSQL).Scan(&pointerValid); err != nil {
		return fmt.Errorf("verify active release pointer: %w", err)
	}
	if !pointerValid {
		return fmt.Errorf("%w: active release pointer or published catalog is invalid", errBaselineMismatch)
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

func verifyStructure(expected, actual map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(expected)) {
		digest, found := actual[key]
		if !found {
			return fmt.Errorf("%w: missing %s", errBaselineMismatch, key)
		}
		if digest != expected[key] {
			return fmt.Errorf("%w: changed %s", errBaselineMismatch, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(actual)) {
		if _, found := expected[key]; !found {
			return fmt.Errorf("%w: unexpected %s", errBaselineMismatch, key)
		}
	}
	return nil
}

// Compare both directions, including duplicates. The singleton and its release
// projection are read from one database snapshot during concurrent publication.
const activePointerSQL = `
WITH pointer AS (
  SELECT a.singleton, a.generation, a.version_id, v.snapshot #> '{payload,routes}' AS routes
  FROM gateway.active a LEFT JOIN gateway.versions v ON v.id = a.version_id
), routed AS (
  SELECT route->>'id' AS api, route->>'service_id' AS service,
         route->>'group_id' AS api_group, route->>'product_id' AS product
  FROM pointer p CROSS JOIN LATERAL jsonb_array_elements(
    CASE WHEN jsonb_typeof(p.routes) = 'array' THEN p.routes ELSE '[]'::jsonb END
  ) AS route
), projected AS (
  SELECT c.api_id::text, c.service_id::text, c.group_id::text, c.product_id::text
  FROM management.release_api_catalog c JOIN pointer p ON c.version_id = p.version_id
)
SELECT (SELECT count(*) = 1 FROM pointer)
  AND EXISTS (SELECT FROM pointer WHERE singleton AND (
    (generation = 0 AND version_id IS NULL) OR
    (generation > 0 AND version_id IS NOT NULL AND jsonb_typeof(routes) = 'array')
  ))
  AND NOT EXISTS (SELECT * FROM routed EXCEPT ALL SELECT * FROM projected)
  AND NOT EXISTS (SELECT * FROM projected EXCEPT ALL SELECT * FROM routed)`
