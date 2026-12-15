package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/sonaops/sonaops-connect/internal/auth"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func main() {
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || os.Args[1] != "reset-admin-password" {
			fmt.Fprintln(os.Stderr, "usage: sonaops [reset-admin-password]")
			os.Exit(2)
		}
		if err := resetAdminPassword(); err != nil {
			slog.Error("admin password reset failed", "error", err)
			os.Exit(1)
		}
		return
	}
	var resources *platform.Resources
	platform.Run(platform.Env("LISTEN_ADDR", ":28410"), func(ctx context.Context) http.Handler {
		resources = platform.Open(ctx)
		return auth.New(ctx, resources)
	})
	resources.Close()
}

func resetAdminPassword() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	origin := platform.Origin(platform.Required("CONSOLE_ORIGIN")).String()
	resources := platform.Open(ctx)
	defer resources.Close()
	return auth.ResetAdminPassword(ctx, resources.DB, origin, os.Stdout)
}
