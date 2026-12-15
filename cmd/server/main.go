package main

import (
	"context"
	"net/http"

	"github.com/sonaops/sonaops-openapi/internal/platform"
	"github.com/sonaops/sonaops-openapi/internal/server"
)

func main() {
	var resources *platform.Resources
	platform.Run(platform.Env("LISTEN_ADDR", ":28410"), func(ctx context.Context) http.Handler {
		resources = platform.Open(ctx)
		return server.New(ctx, resources)
	})
	resources.Close()
}
