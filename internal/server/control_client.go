package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type controlClient struct {
	origin     string
	controlKey string
	http       *http.Client
}

func loadControlClient(urlEnv, tokenEnv string) controlClient {
	tokenBytes, err := os.ReadFile(platform.Required(tokenEnv))
	token := strings.TrimSpace(string(tokenBytes))
	key, decodeErr := hex.DecodeString(token)
	if err != nil || decodeErr != nil || len(key) != 32 {
		slog.Error("control token must contain 32 hex-encoded bytes", "setting", tokenEnv)
		os.Exit(1)
	}
	origin, err := url.Parse(platform.Required(urlEnv))
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" ||
		origin.ForceQuery || origin.Fragment != "" || (origin.Scheme != "http" && origin.Scheme != "https") {
		slog.Error("invalid control origin", "setting", urlEnv)
		os.Exit(1)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return controlClient{
		origin:     origin.String(),
		controlKey: token,
		http: &http.Client{
			Transport: transport,
			Timeout:   12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c controlClient) request(ctx context.Context, method, path string, input, output any) (int, error) {
	return c.requestWithLimit(ctx, method, path, input, output, 4096)
}

func (c controlClient) requestWithLimit(ctx context.Context, method, path string, input, output any, limit int64) (int, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, body)
	if err != nil {
		return 0, errors.New("could not form control request")
	}
	req.Header.Set("Authorization", "Bearer "+c.controlKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return 0, errors.New("control request failed")
	}
	defer response.Body.Close()
	if output != nil && (response.StatusCode == http.StatusOK || response.StatusCode == http.StatusCreated) {
		data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
		if err != nil || int64(len(data)) > limit || json.Unmarshal(data, output) != nil {
			return 0, errors.New("invalid control response")
		}
	}
	return response.StatusCode, nil
}
