package gateway

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func rawTarget(t *testing.T, handler http.HandlerFunc, rawOutput bool) *route {
	t.Helper()
	spec := contract.Route{RequestMode: "passthrough", ResponseMode: "transform",
		ID: platform.UUID(), ProductID: platform.UUID(), Product: "Fixture product", GroupID: platform.UUID(), ServiceID: platform.UUID(),
		Name: "Opaque transfer", Method: "POST", Path: "/api/v1/files", ServiceMethod: "POST", ServicePath: "/files", TimeoutMS: 1000,
		PublicRequest:  contract.RequestSpec{Format: "raw", BodyRequired: true, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf", "multipart/form-data"}, MaxBytes: 1 << 20}},
		ServiceRequest: contract.RequestSpec{Format: "raw", BodyRequired: true, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf", "multipart/form-data"}, MaxBytes: 1 << 20}},
		PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 200},
		Outcome:        contract.Outcome{SuccessStatuses: []int{200}, Errors: []contract.ErrorRule{{ServiceStatus: 403, Status: 403, Code: "DENIED", Message: "Denied"}}},
		TransferPolicy: &contract.TransferPolicy{MaxDurationMS: 10000, IdleTimeoutMS: 1000, WriteTimeoutMS: 1000},
	}
	if rawOutput {
		spec.ResponseMode = "passthrough"
		spec.PublicResponse = contract.ResponseSpec{Mode: "single", Format: "raw", Status: 200, Raw: &contract.RawBodySpec{MediaTypes: []string{"application/pdf"}, MaxBytes: 65536}}
	}
	plan, err := contract.Compile(spec)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	origin, _ := url.Parse(server.URL)
	item := &route{spec: spec, plan: plan, evaluation: contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit), service: &service{pool: fixtureNodes(*origin), pools: outboundPools{short: server.Client(), continuous: server.Client()}, spec: fixtureService(spec.ServiceID)}}
	item.media = parseAccept(nil).negotiate(item)
	return item
}

func TestRawUploadAndDownloadPreserveBytesAndIsolateHeaders(t *testing.T) {
	payload := []byte("--boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"image.pdf\"\r\n\r\n%PDF-1.7\x00\xff\r\n--boundary--\r\n")
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(raw, payload) || r.Header.Get("Content-Type") != "multipart/form-data; boundary=boundary" {
			t.Error("upload changed", err)
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "Bearer trusted" {
			t.Error("untrusted headers escaped")
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="../../report.pdf"`)
		w.Header().Set("Set-Cookie", "private=must-not-leak")
		w.Header().Set("X-Private", "must-not-leak")
		_, _ = w.Write(payload)
	}, true)
	request := httptest.NewRequest("POST", "/api/v1/files", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")
	request.Header.Set("Cookie", "private=forged")
	response := httptest.NewRecorder()
	input, invalid := readAPIRequest(response, request, nil, item)
	if invalid != nil {
		t.Fatal(invalid)
	}
	mapped, err := item.plan.Build(input, contract.Invocation{})
	if err != nil {
		t.Fatal(err)
	}
	mapped.Headers.Set("Authorization", "Bearer forged")
	mapped.Headers.Set("Cookie", "private=forged")
	r, finish := beginTransfer(response, request, item, &mapped, nil, nil)
	defer finish()
	record := callRecord{requestID: platform.UUID()}
	item.sendTransfer(response, r, &record, mapped, "trusted")
	if response.Code != 200 || !bytes.Equal(response.Body.Bytes(), payload) || response.Header().Get("Content-Disposition") != `attachment; filename=report.pdf` {
		t.Fatal(response.Code, response.Header(), response.Body.String())
	}
	if response.Header().Get("Set-Cookie") != "" || response.Header().Get("X-Private") != "" {
		t.Fatal("private response header escaped")
	}
}

func TestRawKnownOversizeAndInvalidMediaRejectBeforeTransfer(t *testing.T) {
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) { t.Error("service called") }, true)
	for _, test := range []struct {
		media  string
		size   int64
		status int
	}{
		{"application/pdf", 2 << 20, 413}, {"text/html", 10, 415}, {"multipart/form-data", 10, 415},
	} {
		r := httptest.NewRequest("POST", "/api/v1/files", strings.NewReader("ten bytes!"))
		r.ContentLength = test.size
		r.Header.Set("Content-Type", test.media)
		_, invalid := readAPIRequest(httptest.NewRecorder(), r, nil, item)
		if invalid == nil || invalid.status != test.status {
			t.Fatal("unsafe upload accepted", invalid)
		}
	}
}

func TestRawUnknownDownloadLimitAbortsWithoutAppendingJSON(t *testing.T) {
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("first"))
		w.(http.Flusher).Flush()
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 100000))
	}, true)
	request := httptest.NewRequest("POST", "/api/v1/files", strings.NewReader("test"))
	request.Header.Set("Content-Type", "application/pdf")
	response := httptest.NewRecorder()
	input, invalid := readAPIRequest(response, request, nil, item)
	if invalid != nil {
		t.Fatal(invalid)
	}
	mapped, _ := item.plan.Build(input, contract.Invocation{})
	r, finish := beginTransfer(response, request, item, &mapped, nil, nil)
	defer finish()
	record := callRecord{requestID: platform.UUID()}
	aborted := false
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				if failure != http.ErrAbortHandler {
					panic(failure)
				}
				aborted = true
			}
		}()
		item.sendTransfer(response, r, &record, mapped, "trusted")
	}()
	if !aborted || !record.committed || record.code != "SERVICE_RESPONSE_INVALID" || record.execution.reason != reasonResponseLimit || !bytes.HasPrefix(response.Body.Bytes(), []byte("first")) || bytes.Contains(response.Body.Bytes(), []byte(`{"code"`)) {
		t.Fatal("partial transfer was concealed", record.code, response.Body.Len())
	}
}

func TestTransferCancellationStopsAnServiceRead(t *testing.T) {
	closed := make(chan struct{})
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("first"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}, true)
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "/api/v1/files", strings.NewReader("x")).WithContext(ctx)
	r.Header.Set("Content-Type", "application/pdf")
	response := httptest.NewRecorder()
	input, _ := readAPIRequest(response, r, nil, item)
	mapped, _ := item.plan.Build(input, contract.Invocation{})
	request, finish := beginTransfer(response, r, item, &mapped, nil, nil)
	defer finish()
	time.AfterFunc(100*time.Millisecond, cancel)
	func() {
		defer func() { _ = recover() }()
		item.sendTransfer(response, request, &callRecord{}, mapped, "trusted")
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("service survived cancellation")
	}
}

type delayedUpload struct{ remaining int }

func (r *delayedUpload) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	time.Sleep(50 * time.Millisecond)
	p[0] = 'x'
	r.remaining--
	return 1, nil
}

func TestRawHeaderBudgetStartsAfterTheUploadCompletes(t *testing.T) {
	item := rawTarget(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) != 5 {
			t.Error("incomplete upload", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}, false)
	item.spec.TimeoutMS = 100
	request := httptest.NewRequest("POST", "/api/v1/files", &delayedUpload{remaining: 5})
	request.ContentLength = -1
	request.Header.Set("Content-Type", "application/pdf")
	response := httptest.NewRecorder()
	input, invalid := readAPIRequest(response, request, nil, item)
	if invalid != nil {
		t.Fatal(invalid)
	}
	mapped, err := item.plan.Build(input, contract.Invocation{})
	if err != nil {
		t.Fatal(err)
	}
	r, finish := beginTransfer(response, request, item, &mapped, nil, nil)
	defer finish()
	if err := requireRawByte(r, item, mapped); err != nil {
		t.Fatal(err)
	}
	item.sendTransfer(response, r, &callRecord{occurred: time.Now()}, mapped, "trusted")
	if response.Code != 200 {
		t.Fatalf("upload incorrectly consumed the response-header budget: %d %s", response.Code, response.Body)
	}
}
