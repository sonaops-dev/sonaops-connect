package webhook

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func TestEventIdentityBindsOrderedDestinationsAndOriginalBytes(t *testing.T) {
	input := EventInput{ID: "source-1", Targets: []string{"beta", "alpha"}, Payload: []byte(`{"kind": "created"}`)}
	targets, digest, err := validateEvent("principal", input)
	if err != nil || !reflect.DeepEqual(targets, []string{"alpha", "beta"}) || input.Targets[0] != "beta" {
		t.Fatal(targets, err)
	}
	input.Targets = targets
	_, same, _ := validateEvent("principal", input)
	input.Payload = []byte(`{"kind":"created"}`)
	_, different, _ := validateEvent("principal", input)
	if digest != same || digest == different {
		t.Fatal("target order and exact payload digest disagree")
	}
	input.Targets = []string{"alpha", "alpha"}
	if _, _, err := validateEvent("principal", input); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

type staticResolver []netip.Addr

func (r staticResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return r, nil
}

func TestWebhookEgressRejectsRestrictedDestinationsBeforeDial(t *testing.T) {
	policy, err := newEgress([]string{"8.8.4.0/24"}, []string{"gateway.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{
		"http://example.com/", "https://example.com:444/", "https://user:pass@example.com",
		"https://example.com/?secret=x", "https://example.com/#fragment",
		"https://gateway.example.com/", "https://127.0.0.1/", "https://metadata.internal/",
		"https://example.com./", "https://[::1]/", "https://example.com\\@host.test/",
	} {
		if _, err := policy.target(url); err == nil {
			t.Fatalf("accepted restricted destination %q", url)
		}
	}
	target, err := policy.target("https://EXAMPLE.COM:443/path%2Furl")
	if err != nil || target.String() != "https://example.com/path%2Furl" {
		t.Fatal(target, err)
	}
	for _, address := range []string{"8.8.4.4", "127.0.0.1", "::ffff:10.1.2.3", "192.0.2.1", "fe80::1", "64:ff9b::a00:1", "100.100.100.200"} {
		if policy.allowAddress(netip.MustParseAddr(address)) {
			t.Fatalf("accepted restricted address %q", address)
		}
	}
	policy.resolver = staticResolver{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")}
	if _, err := policy.dial(t.Context(), "tcp", "example.com:443"); !errors.Is(err, errRestricted) {
		t.Fatal("mixed DNS answer did not fail before dial", err)
	}
}

type receivedWebhook struct {
	id        string
	signature string
	timestamp string
	body      []byte
}

func TestDurableWebhookRecoveryAndReplay(t *testing.T) {
	dsn := os.Getenv("SONAOPS_TEST_WEBHOOK_DB")
	if dsn == "" {
		t.Skip("set SONAOPS_TEST_WEBHOOK_DB to a disposable empty-baseline database as sona_server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	master := platform.GenerateUpstreamKey()
	service, err := New(pool, master, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan receivedWebhook, 16)
	responses := make(chan int, 16)
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		received <- receivedWebhook{r.Header.Get(contract.WebhookIDHeader),
			r.Header.Get(contract.WebhookSignatureHeader), r.Header.Get(contract.WebhookTimestampHeader), body}
		select {
		case status := <-responses:
			w.WriteHeader(status)
		default:
			t.Error("unplanned outbound call")
			w.WriteHeader(400)
		}
	}))
	defer fixture.Close()
	client := fixture.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "example.com:443" {
			return nil, errors.New("unexpected test dial")
		}
		return (&net.Dialer{}).DialContext(ctx, network, fixture.Listener.Addr().String())
	}
	client.Transport = transport
	defer transport.CloseIdleConnections()
	service.client = client
	credential, err := service.CreateTarget(ctx, TargetInput{Key: "fixture", URL: "https://example.com/receiver"})
	if err != nil || credential.Target.ID == "" {
		t.Fatal("create target", err)
	}
	initialKey, err := contract.ParseStandardWebhookSecret(credential.Secret)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("{ \"fixture\" : true }")
	input := EventInput{ID: "fixture-event", Targets: []string{"fixture"}, Payload: payload}
	accepted, err := service.Accept(ctx, "fixture-source", input)
	if err != nil || len(accepted.Deliveries) != 1 || accepted.Replayed {
		t.Fatal("accept", accepted, err)
	}
	receipt, err := service.Accept(ctx, "fixture-source", input)
	if err != nil || receipt.ID != accepted.ID || !receipt.Replayed || receipt.Deliveries[0].ID != accepted.Deliveries[0].ID {
		t.Fatal("idempotent accept", receipt, err)
	}
	conflict := input
	conflict.Payload = []byte(`{"fixture":false}`)
	if _, err := service.Accept(ctx, "fixture-source", conflict); !errors.Is(err, ErrConflict) {
		t.Fatal("conflicting accept", err)
	}
	deliveryID := accepted.Deliveries[0].ID
	assertReceived := func(expected []byte) {
		t.Helper()
		select {
		case call := <-received:
			stamp, _ := strconv.ParseInt(call.timestamp, 10, 64)
			if !bytes.Equal(call.body, payload) || call.id != accepted.ID ||
				call.signature != contract.SignStandardWebhook(expected, accepted.ID, time.Unix(stamp, 0), payload) {
				t.Fatal("webhook bytes, identifier or signature disagreed")
			}
		default:
			t.Fatal("expected an outbound attempt")
		}
	}
	due := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE management.webhook_deliveries SET next_attempt_at=now() WHERE id=$1", deliveryID); err != nil {
			t.Fatal(err)
		}
	}
	second, err := New(pool, master, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	second.client = client
	// Competing workers can claim only one row. Worker one receives the TLS
	// reply but stops before recording it, as with a crash after delivery.
	var grants sync.WaitGroup
	items := make(chan *claimedDelivery, 2)
	for _, contender := range []*Service{service, second} {
		grants.Go(func() {
			item, _, err := contender.claim(ctx)
			if err != nil {
				t.Error(err)
			}
			items <- item
		})
	}
	grants.Wait()
	close(items)
	var stale *claimedDelivery
	for claim := range items {
		if claim != nil {
			if stale != nil {
				t.Fatal("two workers claimed the same delivery")
			}
			stale = claim
		}
	}
	if stale == nil {
		t.Fatal("worker failed to claim")
	}
	claimed, err := service.ListDeliveries(ctx, "fixture", 1, 10)
	if err != nil || claimed.Summary.Backlog.Sending != 1 || claimed.Summary.Backlog.Due != 0 {
		t.Fatal("leased backlog", claimed, err)
	}
	responses <- 204
	if outcome := service.dispatch(ctx, stale); outcome.reason != "delivered" {
		t.Fatal(outcome)
	}
	assertReceived(initialKey)
	rotated, err := service.RotateTarget(ctx, "fixture")
	if err != nil || credential.Target.ID != rotated.Target.ID || credential.Target.CredentialID == rotated.Target.CredentialID {
		t.Fatal("rotate", err)
	}
	currentKey, err := contract.ParseStandardWebhookSecret(rotated.Secret)
	if err != nil {
		t.Fatal(err)
	}
	due()
	responses <- 503
	if ran, err := second.workOne(ctx); err != nil || !ran {
		t.Fatal("recovery", ran, err)
	}
	assertReceived(currentKey)
	if err := service.settle(ctx, stale, attemptResult{reason: "delivered"}); err != nil {
		t.Fatal("stale settlement", err)
	}
	page, err := service.ListDeliveries(ctx, "fixture", 1, 10)
	rows := page.Rows
	if err != nil || page.Total != 1 || len(rows) != 1 || rows[0].State != "pending" || rows[0].LastReason != "http_retryable" || rows[0].NextAttemptAt.Before(time.Now()) {
		t.Fatal("durable backoff", rows, err)
	}
	if b := page.Summary.Backlog; b.Pending != 1 || b.Due != 0 || b.OldestSeconds == nil {
		t.Fatal("backoff misclassified", b)
	}
	due()
	ready, err := service.ListDeliveries(ctx, "fixture", 2, 10)
	if err != nil || ready.Summary.Backlog.Due != 1 {
		t.Fatal("due work omitted", ready, err)
	}
	responses <- 400
	if ran, err := second.workOne(ctx); err != nil || !ran {
		t.Fatal("permanent failure", ran, err)
	}
	assertReceived(currentKey)
	if _, err := pool.Exec(ctx, "UPDATE management.webhook_deliveries SET updated_at=now()-interval '25 hours' WHERE id=$1", deliveryID); err != nil {
		t.Fatal(err)
	}
	failed, err := service.ListDeliveries(ctx, "fixture", 2, 10)
	if err != nil || failed.Summary.Backlog.FailedOverDay != 1 || len(failed.Summary.Backlog.Failures) != 1 || failed.Summary.Backlog.OldestSeconds != nil {
		t.Fatal("unresolved failure", failed, err)
	}
	var longFailure bytes.Buffer
	if err := service.Metrics(ctx, &longFailure); err != nil || !strings.Contains(longFailure.String(), `sonaops_webhook_backlog{state="failed_over_day"} 1`) {
		t.Fatal("failed backlog metric", err, longFailure.String())
	}
	if replay, err := service.Replay(ctx, deliveryID); err != nil || replay.ID != deliveryID || replay.EventID != accepted.ID || replay.Replays != 1 {
		t.Fatal("replay", replay, err)
	}
	responses <- 204
	if ran, err := second.workOne(ctx); err != nil || !ran {
		t.Fatal("replayed delivery", ran, err)
	}
	assertReceived(currentKey)
	page, err = service.ListDeliveries(ctx, "fixture", 2, 10)
	if err != nil || len(page.Rows) != 0 || page.Summary.Backlog.Failed != 0 || page.Summary.Backlog.FailedOverDay != 0 || page.Summary.Total != 1 || page.Summary.Succeeded != 1 || page.Summary.P50MS == nil || page.Summary.P95MS == nil || *page.Summary.P50MS != *page.Summary.P95MS || len(page.Summary.Failures) != 0 {
		t.Fatal("replayed delivery must count once across pages", page, err)
	}
	records, err := service.ListAttempts(ctx, deliveryID)
	if err != nil || len(records) != 4 || records[0].Outcome != "lease_expired" ||
		records[1].Outcome != "retry" || records[2].Outcome != "failed" || records[3].Outcome != "succeeded" {
		t.Fatal("attempt audit", records, err)
	}
	if err := service.DisableTarget(ctx, "fixture"); err != nil {
		t.Fatal(err)
	}
	input.ID = "rejected-after-disable"
	if _, err := service.Accept(ctx, "fixture-source", input); !errors.Is(err, ErrNotFound) {
		t.Fatal("new event accepted after disabling destination", err)
	}
	var buf bytes.Buffer
	if err := service.Metrics(ctx, &buf); err != nil || !bytes.Contains(buf.Bytes(), []byte(`sonaops_webhook_deliveries{state="succeeded"} 1`)) {
		t.Fatal("bounded webhook metrics", buf.String(), err)
	}
}
