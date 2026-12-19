package main

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/gateway"
	"github.com/sonaops/sonaops-connect/internal/platform"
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
	name := strings.TrimSpace(os.Getenv("GATEWAY_INSTANCE_NAME"))
	if name == "" {
		name, err = os.Hostname()
		if err != nil {
			return gateway.Config{}, err
		}
	}
	if strings.TrimSpace(name) == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 120 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return gateway.Config{}, errors.New("gateway instance name must contain 1 to 120 printable characters")
	}
	return gateway.Config{
		TraceEndpoint:    os.Getenv("GATEWAY_OTLP_TRACES_ENDPOINT"),
		TraceSampleRatio: os.Getenv("GATEWAY_TRACE_SAMPLE_RATIO"),
		InstanceName:     name,
		MasterKey:        master,
		ControlToken:     token,
		ControlCIDR:      platform.Required("UPSTREAM_CONTROL_CIDR"),
		ConsoleOrigin:    platform.Origin(platform.Required("CONSOLE_ORIGIN")).String(),
		PortalOrigin:     platform.Origin(platform.Required("PORTAL_ORIGIN")).String(),
		PlatformCIDRs:    strings.Split(platform.Required("PLATFORM_NETWORK_CIDRS"), ","),
	}, nil
}
