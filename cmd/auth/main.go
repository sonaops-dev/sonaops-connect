package main

import (
	"context"
	"net/http"

	"github.com/sonaops/sonaops-openapi/internal/auth"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func main() {
	var resources *platform.Resources
	platform.Run(platform.Env("LISTEN_ADDR", ":28410"), func(ctx context.Context) http.Handler {
		resources = platform.Open(ctx)
		return auth.New(ctx, resources)
	})
	resources.Close()
}
