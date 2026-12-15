package main

import (
	"context"
	"database/sql"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sonaops/sonaops-openapi/db"
)

func main() {
	if len(os.Args) != 1 {
		log.Fatal("invalid migration arguments")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	var existing, current bool
	err = conn.QueryRowContext(ctx, `SELECT
		to_regnamespace('management') IS NOT NULL OR
		to_regnamespace('auth') IS NOT NULL OR
		to_regnamespace('gateway') IS NOT NULL OR
		to_regnamespace('audit') IS NOT NULL,
		to_regclass('gateway.structured_contract_baseline') IS NOT NULL`).Scan(&existing, &current)
	if err != nil {
		log.Fatal(err)
	}
	if existing && !current {
		log.Fatal("database contains a different Sonaops baseline. Configure a new database for this release")
	}
	if err := goose.UpContext(ctx, conn, "migrations"); err != nil {
		log.Fatal(err)
	}
}
