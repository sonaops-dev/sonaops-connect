package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestPreviewAPIMapsWithoutPersistenceOrGateway(t *testing.T) {
	// No database, Gateway client or upstream secrets are configured.
	s := &service{Resources: &platform.Resources{}}
	data := []byte(`{
        "route":{"name":"Preview","path":"/api/stock/{id}","method":"GET",
        "upstream_method":"GET","upstream_path":"/internal/{sku}",
        "request_mode":"transform","response_mode":"transform","public_request":{"format":"none","path":{"id":{"required":true,"schema":{"type":"string"}}}},
        "upstream_request":{"format":"none","path":{"sku":{"required":true,"schema":{"type":"string"}}}},
        "bindings":[{"target":"path.sku","source":{"kind":"public","ref":"path.id"}}],
        "public_response":{"format":"json","mode":"single","status":200},
        "outcome":{"success_statuses":[200],"errors":[{"upstream_status":404,"status":404,"code":"MISSING","message":"Missing"}]}},
        "input":{"path":{"id":"AB-123"}},"fixture":{"status":404,"body":{"internal":"sensitive"}}
    }`)
	var in apiPreviewInput
	if err := json.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	in.Route.GroupID = platform.UUID()
	in.Route.UpstreamID = platform.UUID()
	send := func(role string) *httptest.ResponseRecorder {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/apis/preview", bytes.NewReader(b))
		req = req.WithContext(context.WithValue(req.Context(), identityKey{}, identity{Role: role}))
		w := httptest.NewRecorder()
		s.previewAPI(w, req)
		return w
	}
	if w := send("operator"); w.Code != 403 {
		t.Fatalf("unauthorized preview: %d", w.Code)
	}
	w := send("admin")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || bytes.Contains(w.Body.Bytes(), []byte("sensitive")) {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	var result apiPreviewResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Upstream.Path["sku"] != "AB-123" || result.Response == nil || result.Response.Code != "MISSING" || result.Response.Status != 404 {
		t.Fatal(w.Body.String())
	}
	in.Fixture = nil
	if w := send("admin"); w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte(`"response"`)) {
		t.Fatal(w.Body.String())
	}
	in.Input.Path = nil
	if w := send("admin"); w.Code != 422 {
		t.Fatalf("missing path: %d %s", w.Code, w.Body.String())
	}
}

func TestCheckExpressionType(t *testing.T) {
	in := expressionCheckInput{Expression: contract.Expression{Code: "1+1"}}
	if got := checkExpression(in); got.Output != "int" {
		t.Fatal(got)
	}
	in.Condition = true
	if got := checkExpression(in); got.Diagnostic == "" {
		t.Fatal("accepted non-boolean condition")
	}
	in.Expression.Code = "missingAlias > 0"
	if got := checkExpression(in); got.Diagnostic == "" {
		t.Fatal("undeclared reference")
	}
}

func TestExpressionReferencePositions(t *testing.T) {
	in := expressionCheckInput{Expression: contract.Expression{Code: `"😀x".size() + x + [1].map(x, x + 1)[0] + x`, Inputs: map[string]contract.ExpressionInput{"x": {Ref: "body.count", Schema: contract.Schema{Type: "integer"}}}}}
	got := checkExpression(in)
	if len(got.References) != 2 || got.References[0].Offset != 14 || got.References[1].Offset != len([]rune(in.Expression.Code))-1 {
		t.Fatalf("incorrect references %+v", got)
	}
}
