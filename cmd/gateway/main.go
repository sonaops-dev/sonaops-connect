package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/sonaops/sonaops-openapi/internal/gateway"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func main() {
	var resources *platform.Resources
	var service *gateway.Service
	platform.Run(platform.Env("LISTEN_ADDR", ":28410"), func(ctx context.Context) http.Handler {
		resources = platform.Open(ctx)
		issuer := platform.Origin(platform.Required("AUTH_ISSUER")).String()
		var err error
		service, err = gateway.New(ctx, resources, issuer, platform.Required("JWKS_URL"), platform.Required("UPSTREAM_FILE"))
		if err != nil {
			slog.Error("gateway configuration failed", "error", err)
			os.Exit(1)
		}
		return service
	})
	service.Close()
	resources.Close()
}
