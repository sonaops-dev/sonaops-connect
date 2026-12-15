package managementmcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type testScopesKey struct{}

func TestScopedToolsThroughStreamableHTTP(t *testing.T) {
	type input struct {
		Message string `json:"message"`
	}
	type output struct {
		Message string `json:"message"`
	}
	var haveWrite atomic.Bool
	var writes atomic.Int32
	haveWrite.Store(true)

	handler := New(Options{
		Authorize: func(ctx context.Context, scope string) bool {
			scopes, _ := ctx.Value(testScopesKey{}).(map[string]bool)
			return scopes[scope]
		},
		Tools: []Tool{
			BuildTool("read", "Read configuration.", []string{"read"}, true, func(_ context.Context, in input) (output, error) {
				switch in.Message {
				case "public failure":
					return output{}, ToolError{Code: "INVALID_CONFIG", Message: "Invalid configuration", Field: "message"}
				case "private failure":
					return output{}, errors.New("private detail")
				}
				return output(in), nil
			}),
			BuildTool("write", "Write configuration.", []string{"read", "write"}, false, func(_ context.Context, in input) (output, error) {
				writes.Add(1)
				return output(in), nil
			}),
		},
	})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scopes := map[string]bool{"read": true, "write": haveWrite.Load()}
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), testScopesKey{}, scopes)))
	}))
	defer httpServer.Close()
	ctx := t.Context()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 2 {
		t.Fatalf("list with all scopes = %#v, %v", list, err)
	}

	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	callText := func(result *mcp.CallToolResult) string {
		t.Helper()
		if len(result.Content) == 0 {
			t.Fatal("tool returned no text content")
		}
		return result.Content[0].(*mcp.TextContent).Text
	}
	result := call("read", map[string]any{"message": "orders"})
	text := callText(result)
	if result.IsError || text != `{"message":"orders"}` || result.StructuredContent == nil {
		t.Fatalf("read result is invalid: %#v", result)
	}

	failure := call("read", map[string]any{"message": "public failure"})
	var diagnostic ToolError
	if err := json.Unmarshal([]byte(callText(failure)), &diagnostic); err != nil || !failure.IsError || diagnostic.Code != "INVALID_CONFIG" || diagnostic.Field != "message" {
		t.Fatalf("bad public error: %#v, %v", failure, err)
	}
	failure = call("read", map[string]any{"message": "private failure"})
	if text := callText(failure); !failure.IsError || !strings.Contains(text, "INTERNAL_ERROR") || strings.Contains(text, "private detail") {
		t.Fatalf("bad private error: %q", text)
	}
	if invalid := call("write", map[string]any{"message": 1}); !invalid.IsError || writes.Load() != 0 {
		t.Fatalf("wrong argument type reached write handler: %#v", invalid)
	}
	valid := call("write", map[string]any{"message": "orders"})
	if valid.IsError || writes.Load() != 1 {
		t.Fatalf("allowed write failed: %#v", valid)
	}

	haveWrite.Store(false)
	list, err = session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "read" || list.NextCursor != "" {
		t.Fatalf("list after scope revocation = %#v, %v", list, err)
	}
	denied := call("write", map[string]any{"message": "orders"})
	if !denied.IsError || !strings.Contains(callText(denied), "TOOL_UNAVAILABLE") || writes.Load() != 1 {
		t.Fatalf("write after scope revocation = %#v", denied)
	}
}

func TestRejectForeignOriginAndUnboundedBody(t *testing.T) {
	handler := New(Options{
		AllowedOrigin: "https://management.example.com",
		Authorize:     func(context.Context, string) bool { return false },
	})
	req := httptest.NewRequest(http.MethodPost, "https://management.example.com/mcp", nil)
	req.Header.Set("Origin", "https://elsewhere.example.com")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin status = %d", resp.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "https://management.example.com/mcp", strings.NewReader(strings.Repeat(" ", maxRequestBytes+1)))
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("large request status = %d", resp.Code)
	}
}

func TestProtectedResourceMetadata(t *testing.T) {
	const resourceURL = "https://management.example.com/mcp"
	const issuerURL = "https://auth.example.com"
	req := httptest.NewRequest(http.MethodGet, "https://management.example.com/.well-known/oauth-protected-resource/mcp", nil)
	resp := httptest.NewRecorder()
	ProtectedResourceMetadata(resourceURL, []string{issuerURL}, []string{"apis:read"}).ServeHTTP(resp, req)
	var report struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		BearerMethods        []string `json:"bearer_methods_supported"`
		Scopes               []string `json:"scopes_supported"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || report.Resource != resourceURL ||
		len(report.AuthorizationServers) != 1 || report.AuthorizationServers[0] != issuerURL ||
		len(report.BearerMethods) != 1 || report.BearerMethods[0] != "header" ||
		len(report.Scopes) != 1 || report.Scopes[0] != "apis:read" {
		t.Fatalf("protected resource metadata = %#v", report)
	}
}
