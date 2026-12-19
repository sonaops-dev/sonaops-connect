package managementmcp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

const (
	maxRequestBytes = 5 << 20
	toolTimeout     = 20 * time.Second
)

type Options struct {
	// AllowedOrigin is the canonical origin of this MCP endpoint. Requests
	// from native clients can omit Origin.
	AllowedOrigin string
	// Authorize reports whether the request's current identity has a scope.
	// The caller must authenticate every HTTP request before it reaches New.
	Authorize func(context.Context, string) bool
	Tools     []Tool
}

type Tool struct {
	Name         string
	Description  string
	Scopes       []string
	InputSchema  any
	OutputSchema any
	ReadOnly     bool

	// Run is for tools with an explicit input schema. Prefer BuildTool for
	// operations whose input and result are represented by Go types.
	Run      func(context.Context, json.RawMessage) (any, error)
	register func(*mcp.Server, *mcp.Tool)
}

// BuildTool derives input and result schemas from I and O. A tool can
// override these via InputSchema or OutputSchema for custom JSON types.
func BuildTool[I, O any](name, description string, scopes []string, readOnly bool, run func(context.Context, I) (O, error)) Tool {
	return Tool{
		Name: name, Description: description, Scopes: scopes, ReadOnly: readOnly,
		register: func(server *mcp.Server, definition *mcp.Tool) {
			if definition.InputSchema == nil {
				definition.InputSchema = toolSchema[I](name)
			}
			if definition.OutputSchema == nil && reflect.TypeFor[O]().Kind() != reflect.Interface {
				definition.OutputSchema = toolSchema[O](name)
			}
			registerTool(server, definition, run)
		},
	}
}

func toolSchema[T any](name string) any {
	schema, err := SchemaFor[T](nil)
	if err != nil {
		panic("management MCP tool " + name + ": " + err.Error())
	}
	return schema
}

func registerTool[I, O any](server *mcp.Server, definition *mcp.Tool, run func(context.Context, I) (O, error)) {
	mcp.AddTool(server, definition, func(ctx context.Context, _ *mcp.CallToolRequest, input I) (*mcp.CallToolResult, O, error) {
		ctx, cancel := context.WithTimeout(ctx, toolTimeout)
		defer cancel()
		output, err := run(ctx, input)
		if err != nil {
			return toolFailure(ctx, err), output, nil
		}
		return nil, output, nil
	})
}

// ToolError carries a diagnostic suitable for sending to the calling model.
// Other errors are logged as internal failures and are redacted on the wire.
type ToolError struct {
	Diagnostics []contract.BundleDiagnostic `json:"diagnostics,omitempty"`
	Truncated   *bool                       `json:"truncated,omitempty"`
	Code        string                      `json:"code"`
	Message     string                      `json:"message"`
	Field       string                      `json:"field,omitempty"`
}

func (e ToolError) Error() string               { return e.Message }
func (e ToolError) publicDiagnostic() ToolError { return e }

func toolFailure(ctx context.Context, err error) *mcp.CallToolResult {
	var exposed interface{ publicDiagnostic() ToolError }
	diagnostic := ToolError{Code: "INTERNAL_ERROR", Message: "The tool could not complete the operation"}
	switch {
	case errors.As(err, &exposed):
		diagnostic = exposed.publicDiagnostic()
	case errors.Is(err, context.DeadlineExceeded):
		diagnostic = ToolError{Code: "TIMEOUT", Message: "The tool exceeded its execution time limit"}
	case errors.Is(err, context.Canceled):
		diagnostic = ToolError{Code: "CANCELED", Message: "The tool execution was canceled"}
	default:
		// Some parser and database errors contain supplied configuration or
		// credentials. Record the error type for debugging and omit its text.
		slog.WarnContext(ctx, "management MCP operation failed", "error_type", reflect.TypeOf(err).String())
	}
	return diagnosticResult(diagnostic)
}

func diagnosticResult(diagnostic ToolError) *mcp.CallToolResult {
	payload, _ := json.Marshal(diagnostic)
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(payload)}},
	}
}

func New(options Options) http.Handler {
	if options.Authorize == nil {
		panic("management MCP requires a scope authorizer")
	}
	toolScopes := make(map[string][]string, len(options.Tools))
	server := mcp.NewServer(&mcp.Implementation{Name: "sonaops-management", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		// The tool inventory is fixed, so the authorized list fits one page.
		PageSize: len(options.Tools) + 1,
	})
	for _, tool := range options.Tools {
		if _, exists := toolScopes[tool.Name]; exists {
			panic("duplicate management MCP tool " + tool.Name)
		}
		toolScopes[tool.Name] = slices.Clone(tool.Scopes)
		definition := &mcp.Tool{
			Name: tool.Name, Description: tool.Description,
			InputSchema: tool.InputSchema, OutputSchema: tool.OutputSchema,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: tool.ReadOnly, OpenWorldHint: new(bool)},
		}
		if tool.register != nil {
			tool.register(server, definition)
		} else {
			if tool.Run == nil || tool.InputSchema == nil {
				panic("management MCP tool requires a handler and input schema: " + tool.Name)
			}
			registerTool(server, definition, func(ctx context.Context, arguments map[string]json.RawMessage) (any, error) {
				payload, err := json.Marshal(arguments)
				if err != nil {
					return nil, err
				}
				return tool.Run(ctx, payload)
			})
		}
	}

	allowed := func(ctx context.Context, toolName string) bool {
		scopes, exists := toolScopes[toolName]
		if !exists {
			return false
		}
		for _, scope := range scopes {
			if !options.Authorize(ctx, scope) {
				return false
			}
		}
		return true
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "tools/list":
				listRequest := req.(*mcp.ListToolsRequest)
				if listRequest.Params != nil && listRequest.Params.Cursor != "" {
					// The server has no paginated tool inventory. Discard cursors
					// rather than probing the unfiltered SDK tool inventory.
					listRequest.Params.Cursor = ""
				}
				result, err := next(ctx, method, req)
				if err != nil {
					return nil, err
				}
				page := result.(*mcp.ListToolsResult)
				page.Tools = slices.DeleteFunc(page.Tools, func(tool *mcp.Tool) bool {
					return !allowed(ctx, tool.Name)
				})
				return page, nil
			case "tools/call":
				callRequest := req.(*mcp.CallToolRequest)
				if callRequest.Params == nil {
					return next(ctx, method, req)
				}
				if !allowed(ctx, callRequest.Params.Name) {
					return diagnosticResult(ToolError{Code: "TOOL_UNAVAILABLE", Message: "This tool is unavailable for the current credentials"}), nil
				}
				result, err := next(ctx, method, req)
				if err != nil {
					return toolFailure(ctx, err), nil
				}
				return result, nil
			}
			return next(ctx, method, req)
		}
	})

	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          maxRequestBytes,
		PropagateRequestCancellation: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins := r.Header.Values("Origin")
		if len(origins) != 0 && (len(origins) != 1 || options.AllowedOrigin == "" || origins[0] != options.AllowedOrigin) {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		transport.ServeHTTP(w, r)
	})
}
