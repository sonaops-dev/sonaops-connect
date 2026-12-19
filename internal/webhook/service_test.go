package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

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
	master := platform.GenerateServiceKey()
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
		var challenge map[string]any
		if json.Unmarshal(body, &challenge) == nil && challenge["type"] == "webhook.challenge" {
			if r.Header.Get(contract.WebhookSignatureHeader) == "" {
				t.Error("unsigned challenge")
			}
			if r.URL.Path == "/reflect" {
				w.Write(body)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"challenge": challenge["challenge"]})
			return
		}
		if r.URL.Path != "/one" {
			t.Error("delivery crossed ownership or address boundary")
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
	var source, group, owner, app, other, otherApp string
	if err := pool.QueryRow(ctx, `SELECT c.id::text,g.id::text,a.developer_id::text,a.id::text,b.developer_id::text,b.id::text
 FROM management.clients c,management.api_groups g,management.applications a,management.applications b
 WHERE a.name='one' AND b.name='two'`).Scan(&source, &group, &owner, &app, &other, &otherApp); err != nil {
		t.Fatal(err)
	}
	typ, err := service.CreateType(ctx, EventTypeInput{Key: "order.created", Version: "v1", GroupID: group, SourceID: source, Schema: contract.Schema{Type: "object", Required: []string{"fixture"}, Properties: map[string]contract.Schema{"fixture": {Type: "boolean"}}}})
	if err != nil {
		t.Fatal("type", err)
	}
	if _, err = service.UpdateType(ctx, typ.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = service.UpdateType(ctx, typ.ID, &Grants{DeveloperIDs: []string{owner, other}}); err != nil {
		t.Fatal(err)
	}
	create := func(dev, id, path string) Credential {
		t.Helper()
		v, err := service.CreateEndpoint(ctx, dev, EndpointInput{ApplicationID: id, EndpointUpdate: EndpointUpdate{URL: "https://example.com/" + path, EventTypeIDs: []string{typ.ID}}})
		if err != nil {
			t.Fatal("create", err)
		}
		return v
	}
	credential := create(owner, app, "one")
	epID := credential.Endpoint.ID
	if !credential.Endpoint.Enabled || !create(other, otherApp, "two").Endpoint.Enabled || create(owner, app, "reflect").Endpoint.Enabled {
		t.Fatal("bad challenge behavior")
	}
	if _, err := service.ChangeEndpoint(ctx, other, epID, "rotate", EndpointUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross tenant access", err)
	}
	for kind, id := range map[string]string{"event_type": typ.ID, "application": app, "developer": owner} {
		if _, err := pool.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,'events:publish',$2,$3,gen_random_uuid())`, source, kind, id); err != nil {
			t.Fatal(err)
		}
	}
	initialKey, err := contract.ParseStandardWebhookSecret(credential.Secret)
	if err != nil {
		t.Fatal(err)
	}
	input := EventInput{EventKey: "fixture-event", EventType: typ.Key, Version: typ.Version, Recipient: Recipient{Kind: "application", ID: app}, Data: json.RawMessage(`{"fixture":true}`)}
	payload, _ := json.Marshal(input)
	wrong := input
	wrong.Recipient.ID = otherApp
	if _, err := service.Accept(ctx, source, wrong); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong recipient", err)
	}
	if _, err := service.Accept(ctx, platform.UUID(), input); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong source", err)
	}
	var wg sync.WaitGroup
	results := make(chan EventReceipt, 8)
	for range 8 {
		wg.Go(func() {
			v, e := service.Accept(ctx, source, input)
			if e != nil {
				t.Error(e)
				return
			}
			results <- v
		})
	}
	wg.Wait()
	close(results)
	var accepted EventReceipt
	originals := 0
	for v := range results {
		if !v.Replayed {
			accepted = v
			originals++
		}
	}
	if originals != 1 || len(accepted.Deliveries) != 1 || accepted.Deliveries[0].EndpointID != epID {
		t.Fatal("recipient fanout or concurrency", accepted, originals)
	}
	receipt, err := service.Accept(ctx, source, input)
	if err != nil || receipt.ID != accepted.ID || !receipt.Replayed || receipt.Deliveries[0].ID != accepted.Deliveries[0].ID {
		t.Fatal("idempotent accept", receipt, err)
	}
	conflict := input
	conflict.Data = []byte(`{"fixture":false}`)
	if _, err := service.Accept(ctx, source, conflict); !errors.Is(err, ErrConflict) {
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
	claimed, err := service.ListDeliveries(ctx, epID, 1, 10)
	if err != nil || claimed.Summary.Backlog.Sending != 1 || claimed.Summary.Backlog.Due != 0 {
		t.Fatal("leased backlog", claimed, err)
	}
	responses <- 204
	if outcome := service.dispatch(ctx, stale); outcome.reason != "delivered" {
		t.Fatal(outcome)
	}
	assertReceived(initialKey)
	rotated, err := service.ChangeEndpoint(ctx, owner, epID, "rotate", EndpointUpdate{})
	if err != nil || credential.Endpoint.ID != rotated.Endpoint.ID || credential.Secret == rotated.Secret {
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
	page, err := service.ListDeliveries(ctx, epID, 1, 10)
	rows := page.Rows
	if err != nil || page.Total != 1 || len(rows) != 1 || rows[0].State != "pending" || rows[0].LastReason != "http_retryable" || rows[0].NextAttemptAt.Before(time.Now()) {
		t.Fatal("durable backoff", rows, err)
	}
	if b := page.Summary.Backlog; b.Pending != 1 || b.Due != 0 || b.OldestSeconds == nil {
		t.Fatal("backoff misclassified", b)
	}
	due()
	ready, err := service.ListDeliveries(ctx, epID, 2, 10)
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
	failed, err := service.ListDeliveries(ctx, epID, 2, 10)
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
	page, err = service.ListDeliveries(ctx, epID, 2, 10)
	if err != nil || len(page.Rows) != 0 || page.Summary.Backlog.Failed != 0 || page.Summary.Backlog.FailedOverDay != 0 || page.Summary.Total != 1 || page.Summary.Succeeded != 1 || page.Summary.P50MS == nil || page.Summary.P95MS == nil || *page.Summary.P50MS != *page.Summary.P95MS || len(page.Summary.Failures) != 0 {
		t.Fatal("replayed delivery must count once across pages", page, err)
	}
	records, err := service.ListAttempts(ctx, deliveryID)
	if err != nil || len(records) != 4 || records[0].Outcome != "lease_expired" ||
		records[1].Outcome != "retry" || records[2].Outcome != "failed" || records[3].Outcome != "succeeded" {
		t.Fatal("attempt audit", records, err)
	}
	input.EventKey = "move-test"
	input.Recipient = Recipient{Kind: "developer", ID: owner}
	moved, err := service.Accept(ctx, source, input)
	if err != nil || len(moved.Deliveries) != 1 {
		t.Fatal("developer scope", err)
	}
	responses <- 400
	if _, err = service.workOne(ctx); err != nil {
		t.Fatal(err)
	}
	<-received
	update := EndpointUpdate{URL: "https://example.com/new", EventTypeIDs: []string{typ.ID}}
	if _, err = service.ChangeEndpoint(ctx, owner, epID, "update", update); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Replay(ctx, moved.Deliveries[0].ID); !errors.Is(err, ErrConflict) {
		t.Fatal("redirected historical delivery", err)
	}
	update.URL = "https://example.com/one"
	if _, err = service.ChangeEndpoint(ctx, owner, epID, "update", update); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Replay(ctx, moved.Deliveries[0].ID); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision", err)
	}
	input.EventKey = "revoked"
	revoked, err := service.Accept(ctx, source, input)
	if err != nil {
		t.Fatal(err)
	}
	deliveryID = revoked.Deliveries[0].ID
	responses <- 503
	if _, err = service.workOne(ctx); err != nil {
		t.Fatal(err)
	}
	<-received
	if _, err = service.UpdateType(ctx, typ.ID, &Grants{DeveloperIDs: []string{other}}); err != nil {
		t.Fatal(err)
	}
	due()
	if _, err = service.workOne(ctx); err != nil {
		t.Fatal(err)
	}
	attempts, err := service.ListAttempts(ctx, deliveryID)
	if err != nil || len(attempts) != 2 || attempts[1].Outcome != "cancelled" || len(received) > 0 {
		t.Fatal("revoked retry", attempts, err)
	}
	input.EventKey = "no-recipient"
	if _, err := service.Accept(ctx, source, input); !errors.Is(err, ErrDenied) {
		t.Fatal("revoked recipient", err)
	}
	var buf bytes.Buffer
	if err := service.Metrics(ctx, &buf); err != nil || !bytes.Contains(buf.Bytes(), []byte(`sonaops_webhook_deliveries{state="succeeded"} 1`)) {
		t.Fatal("bounded webhook metrics", buf.String(), err)
	}
	verifyEndpointFairness(t, ctx, service, second, source, typ.ID, epID, owner, other, app, otherApp, input)
	verifyExpiredDeliveryMaintenance(t, ctx, service, typ.ID, app)
}

func verifyEndpointFairness(t *testing.T, ctx context.Context, service, otherWorker *Service, source, typeID, endpoint, owner, other, app, otherApp string, input EventInput) {
	t.Helper()
	if _, err := service.UpdateType(ctx, typeID, &Grants{DeveloperIDs: []string{owner, other}}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ChangeEndpoint(ctx, owner, endpoint, "update", EndpointUpdate{
		URL: "https://example.com/one", EventTypeIDs: []string{typeID},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ('management_client',$1,'events:publish','application',$2,gen_random_uuid())`, source, otherApp); err != nil {
		t.Fatal(err)
	}

	const slowCount = 5
	input.Recipient = Recipient{Kind: "application", ID: app}
	var slowEndpoint string
	for idx := range slowCount {
		input.EventKey = "slow-" + strconv.Itoa(idx)
		event, err := service.Accept(ctx, source, input)
		if err != nil || len(event.Deliveries) != 1 {
			t.Fatal("queue slow endpoint", event, err)
		}
		slowEndpoint = event.Deliveries[0].EndpointID
		if _, err := service.db.Exec(ctx, "UPDATE management.webhook_deliveries SET next_attempt_at=now()-interval '1 minute' WHERE id=$1", event.Deliveries[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	input.EventKey = "healthy"
	input.Recipient.ID = otherApp
	healthy, err := service.Accept(ctx, source, input)
	if err != nil || len(healthy.Deliveries) != 1 {
		t.Fatal("queue healthy endpoint", healthy, err)
	}
	healthyEndpoint := healthy.Deliveries[0].EndpointID

	var workers sync.WaitGroup
	claims := make(chan *claimedDelivery, 8)
	for index := range cap(claims) {
		worker := service
		if index%2 != 0 {
			worker = otherWorker
		}
		workers.Go(func() {
			claim, _, err := worker.claim(ctx)
			if err != nil {
				t.Error(err)
			}
			if claim != nil {
				claims <- claim
			}
		})
	}
	workers.Wait()
	close(claims)
	claimed := make(map[string]*claimedDelivery)
	for claim := range claims {
		if claimed[claim.endpointID] != nil {
			t.Fatal("two workers leased the same endpoint")
		}
		claimed[claim.endpointID] = claim
	}
	// A worker may have skipped a locked row just before a competing commit.
	for len(claimed) < 2 {
		claim, _, err := otherWorker.claim(ctx)
		if err != nil || claim == nil || claimed[claim.endpointID] != nil {
			t.Fatal("a busy endpoint delayed an independent endpoint", claim, err)
		}
		claimed[claim.endpointID] = claim
	}
	if claimed[slowEndpoint] == nil || claimed[healthyEndpoint] == nil {
		t.Fatal("unexpected leased endpoints", claimed)
	}
	var metrics bytes.Buffer
	if err := service.Metrics(ctx, &metrics); err != nil ||
		!strings.Contains(metrics.String(), `sonaops_webhook_backlog{state="waiting_for_endpoint"} 4`) {
		t.Fatal("same-endpoint backlog metric", err, metrics.String())
	}
	if _, err := service.db.Exec(ctx, "UPDATE management.webhook_deliveries SET next_attempt_at=now() WHERE id=$1", claimed[slowEndpoint].id); err != nil {
		t.Fatal(err)
	}
	recovered, _, err := otherWorker.claim(ctx)
	if err != nil || recovered == nil || recovered.id != claimed[slowEndpoint].id || recovered.lease == claimed[slowEndpoint].lease {
		t.Fatal("did not recover the oldest expired lease before new same-endpoint work", recovered, err)
	}
}

func verifyExpiredDeliveryMaintenance(t *testing.T, ctx context.Context, service *Service, typeID, application string) {
	t.Helper()
	var cleanupOnly bool
	if err := service.db.QueryRow(ctx, `
SELECT NOT has_table_privilege('sona_server','management.webhook_delivery_events','DELETE')
AND NOT has_function_privilege('sona_gateway','management.prune_webhook_delivery_events(integer)','EXECUTE')
AND NOT has_function_privilege('sona_auth','management.prune_webhook_delivery_events(integer)','EXECUTE')`).Scan(&cleanupOnly); err != nil || !cleanupOnly {
		t.Fatal("unexpected delivery retention privileges", err)
	}
	// Fill the head of the expiry index with events whose active leases must
	// survive cleanup. An unrelated expired event should still be removed.
	if _, err := service.db.Exec(ctx, `
WITH endpoints AS (
  INSERT INTO management.event_endpoints(id,application_id,url,credential_id,credential_ciphertext)
  SELECT gen_random_uuid(),$1,'https://example.com/retention/' || n,gen_random_uuid(),decode(repeat('00',60),'hex')
  FROM generate_series(1,$3::int) AS rows(n) RETURNING id
), events AS (
  INSERT INTO management.webhook_delivery_events(id,source,event_type_id,recipient_kind,recipient_id,
    synthetic,source_event_id,digest,body_ciphertext,expires_at)
  SELECT gen_random_uuid(),'cleanup-fixture',$2,'application',$1,true,id::text,
    decode(repeat('00',32),'hex'),decode(repeat('00',29),'hex'),now()-interval '2 hours'
  FROM endpoints RETURNING id,source_event_id
)
INSERT INTO management.webhook_deliveries(id,event_id,endpoint_id,endpoint_revision,selection_id,
  target_url,state,next_attempt_at,lease_token)
SELECT gen_random_uuid(),e.id,ep.id,1,gen_random_uuid(),
  'https://example.com/retention/lease','sending',now()+interval '30 seconds',gen_random_uuid()
FROM events e JOIN endpoints ep ON ep.id=e.source_event_id::uuid`, application, typeID, cleanupBatch); err != nil {
		t.Fatal("seed expiring leases", err)
	}
	if _, err := service.db.Exec(ctx, `
INSERT INTO management.webhook_delivery_events(id,source,event_type_id,recipient_kind,recipient_id,
  synthetic,source_event_id,digest,body_ciphertext,expires_at)
VALUES(gen_random_uuid(),'cleanup-fixture',$1,'application',$2,true,'expired-free',
  decode(repeat('00',32),'hex'),decode(repeat('00',29),'hex'),now()-interval '1 hour')`, typeID, application); err != nil {
		t.Fatal("seed deletable event", err)
	}
	removed, err := service.purgeExpired(ctx)
	if err != nil || removed != 1 {
		t.Fatal("live leases blocked retention", removed, err)
	}
	var protected int
	err = service.db.QueryRow(ctx, "SELECT count(*) FROM management.webhook_delivery_events WHERE source='cleanup-fixture'").Scan(&protected)
	if err != nil || protected != cleanupBatch {
		t.Fatal("retention removed a live lease", protected, err)
	}
	var metrics bytes.Buffer
	if err := service.Metrics(ctx, &metrics); err != nil ||
		!strings.Contains(metrics.String(), "sonaops_webhook_cleanup_removed_events_total 1") ||
		strings.Contains(metrics.String(), "sonaops_webhook_oldest_expired_seconds 0\n") {
		t.Fatal("retention progress and remaining expiry metrics", err, metrics.String())
	}
}
