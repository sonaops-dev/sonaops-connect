package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/sonaops/sonaops-openapi/db"
)

func main() {
	target := flag.Int64("to", 0, "migrate up to this version (default: latest)")
	flag.Parse()
	if *target < 0 || flag.NArg() != 0 {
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
	if *target != 0 {
		err = goose.UpToContext(context.Background(), conn, "migrations", *target)
	} else {
		err = goose.UpContext(context.Background(), conn, "migrations")
	}
	if err != nil {
		log.Fatal(err)
	}
}
