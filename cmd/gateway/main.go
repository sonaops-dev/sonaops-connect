package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/sonaops/sonaops-openapi/internal/gateway"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func main() {
	config, err := runtimeConfig()
	if err != nil {
		slog.Error("gateway configuration failed", "error", err)
		os.Exit(1)
	}
	var resources *platform.Resources
	var service *gateway.Service
	platform.Run(platform.Env("LISTEN_ADDR", ":28410"), func(ctx context.Context) http.Handler {
		resources = platform.Open(ctx)
		issuer := platform.Origin(platform.Required("AUTH_ISSUER")).String()
		service, err = gateway.New(ctx, resources, issuer, platform.Required("JWKS_URL"), config)
		if err != nil {
			slog.Error("gateway configuration failed", "error", err)
			os.Exit(1)
		}
		return service
	})
	service.Close()
	resources.Close()
}

func runtimeConfig() (gateway.Config, error) {
	allowHTTP, err := strconv.ParseBool(platform.Env("UPSTREAM_ALLOW_HTTP", "false"))
	if err != nil {
		return gateway.Config{}, errors.New("invalid UPSTREAM_ALLOW_HTTP")
	}
	master, err := platform.ReadUpstreamMasterKey(platform.Required("UPSTREAM_MASTER_KEY_FILE"))
	if err != nil {
		return gateway.Config{}, err
	}
	control, err := os.ReadFile(platform.Required("UPSTREAM_CONTROL_TOKEN_FILE"))
	if err != nil {
		return gateway.Config{}, errors.New("could not read upstream control token")
	}
	token := strings.TrimSpace(string(control))
	raw, err := hex.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return gateway.Config{}, errors.New("upstream control token must contain 32 hex-encoded bytes")
	}
	clear(raw)
	return gateway.Config{
		MasterKey: master, ControlToken: token, ProtectedHosts: os.Getenv("UPSTREAM_PROTECTED_HOSTS"),
		ControlCIDR:  platform.Required("UPSTREAM_CONTROL_CIDR"),
		PortalOrigin: platform.Origin(platform.Required("PORTAL_ORIGIN")).String(),
		Egress: gateway.EgressConfig{
			AllowedCIDRs: os.Getenv("UPSTREAM_EGRESS_CIDRS"),
			DeniedCIDRs:  os.Getenv("UPSTREAM_DENIED_CIDRS"),
			AllowedPorts: platform.Env("UPSTREAM_EGRESS_PORTS", "443"),
			AllowHTTP:    allowHTTP,
		},
	}, nil
}
