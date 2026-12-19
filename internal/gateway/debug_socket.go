package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const debugPath = "/debug/websocket"
const envelopeLimit = 128

type pendingSockets struct {
	mu     sync.Mutex
	counts map[string]int
	total  int
}

func (p *pendingSockets) reserve(session, ip string) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.total >= 256 || p.counts[session] >= 2 || p.counts[ip] >= 8 {
		return nil
	}
	if p.counts == nil {
		p.counts = make(map[string]int)
	}
	p.total++
	p.counts[session]++
	p.counts[ip]++
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.total--
		for _, key := range []string{session, ip} {
			p.counts[key]--
			if p.counts[key] == 0 {
				delete(p.counts, key)
			}
		}
	}
}

type debugSocket struct {
	conn    *websocket.Conn
	session []byte
	closed  bool
	channel string
}

type socketOpen struct {
	API     string
	Path    map[string]string
	Query   url.Values
	Headers map[string]string
	Token   string
}

func stringFields(value any) map[string]string {
	fields, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(fields))
	for key, raw := range fields {
		text, ok := raw.(string)
		if !ok {
			return nil
		}
		out[key] = text
	}
	return out
}

func decodeOpen(data []byte) *socketOpen {
	value, err := contract.DecodeJSON(data)
	fields, ok := value.(map[string]any)
	if err != nil || !ok || len(fields) != 6 || fields["type"] != "open" {
		return nil
	}
	api, _ := fields["api_id"].(string)
	token, _ := fields["access_token"].(string)
	path, headers := stringFields(fields["path"]), stringFields(fields["headers"])
	query, ok := fields["query"].(map[string]any)
	if !ok || api == "" || token == "" || path == nil || headers == nil {
		return nil
	}
	values := make(url.Values, len(query))
	for name, raw := range query {
		list, ok := raw.([]any)
		if !ok || len(list) == 0 {
			return nil
		}
		for _, v := range list {
			text, ok := v.(string)
			if !ok {
				return nil
			}
			values.Add(name, text)
		}
	}
	return &socketOpen{API: api, Token: token, Path: path, Headers: headers, Query: values}
}

// Only a client that received ready can construct a business frame for this socket.
func (d *debugSocket) unwrap(data []byte) []byte {
	var frame map[string]json.RawMessage
	if !utf8.Valid(data) || contract.DecodeDocument(data, &frame) != nil || len(frame) != 3 ||
		string(frame["type"]) != `"message"` || string(frame["channel"]) != `"`+d.channel+`"` ||
		len(data)-len(frame["data"]) > envelopeLimit {
		return nil
	}
	return frame["data"]
}

func (s *Service) openDebug(w http.ResponseWriter, r *http.Request, record *callRecord) (*debugSocket, *socketOpen) {
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	origin := "https://" + s.portalHost
	if !s.portalSecure || !strings.EqualFold(r.Host, s.portalHost) || r.URL.RequestURI() != debugPath ||
		!platform.TrustedProxy(net.ParseIP(peer)) || r.Header.Get("X-Forwarded-Proto") != "https" {
		record.fail(w, executionFailure{reasonRequestRejected, 404, "API_NOT_FOUND", "API not found"})
		return nil, nil
	}
	if r.Header.Get("Origin") != origin || len(r.Header.Values("Authorization")) != 0 {
		record.fail(w, executionFailure{reasonAuthorization, 403, "DEBUG_DENIED", "Portal origin required"})
		return nil, nil
	}
	if failure := validateWebSocketHandshake(r, contract.WebSocketLimits{AllowedOrigins: []string{origin}}); failure != nil {
		record.fail(w, *failure)
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	digest, _, ok := s.portalDeveloper(ctx, w, r, record)
	if !ok {
		return nil, nil
	}
	release := s.pending.reserve(string(digest), platform.RemoteIP(r))
	if release == nil {
		record.fail(w, executionFailure{reasonRate, 429, "DEBUG_BUSY", "Too many pending connections"})
		return nil, nil
	}
	defer release()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		record.terminate(reasonDisconnected)
		return nil, nil
	}
	socket := &debugSocket{conn: conn, session: digest}
	record.status, record.code = 101, "INVALID_DEBUG_OPEN"
	conn.SetReadLimit(16 << 10)
	first, stop := context.WithTimeout(r.Context(), 5*time.Second)
	defer stop()
	if s.lifecycle != nil {
		defer context.AfterFunc(s.lifecycle, stop)()
	}
	kind, data, err := conn.Read(first)
	if err == nil && kind == websocket.MessageText {
		if open := decodeOpen(data); open != nil {
			return socket, open
		}
	}
	if errors.Is(first.Err(), context.DeadlineExceeded) {
		record.code = "DEBUG_OPEN_TIMEOUT"
	}
	record.terminate(reasonRequestRejected)
	return socket, nil
}

func (s *Service) verifySession(ctx context.Context, digest []byte, owner string) error {
	developer, err := s.queries.GetPortalSessionDeveloper(ctx, digest)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return errors.Join(errLiveDependency, err)
	}
	if !developer.Valid || developer.String() != owner {
		return errTransferAuthorizationLost
	}
	return nil
}

// Rebuild only the public request. The active snapshot owns both destination and parameter names.
func (open *socketOpen) request(r *http.Request, current *snapshot) *http.Request {
	for _, item := range current.routes[http.MethodGet] {
		if item.spec.ID != open.API || !item.plan.IsWebSocket() || !slices.Contains(item.plan.WebSocketLimits().AllowedOrigins, r.Header.Get("Origin")) {
			continue
		}
		parts := strings.Split(item.spec.Path, "/")
		for i, part := range parts {
			if strings.HasPrefix(part, "{") {
				parts[i] = open.Path[part[1:len(part)-1]]
				if !contract.Segment(parts[i]) {
					return nil
				}
			}
		}
		req := r.Clone(r.Context())
		req.URL = &url.URL{Path: strings.Join(parts, "/"), RawQuery: open.Query.Encode()}
		req.RequestURI = req.URL.RequestURI()
		req.Body = http.NoBody
		req.Header = make(http.Header)
		for _, key := range []string{"Cookie", "Origin", "Upgrade", "Connection", "Sec-WebSocket-Key", "Sec-WebSocket-Version", "X-Real-IP"} {
			req.Header.Set(key, r.Header.Get(key))
		}
		for key, value := range open.Headers {
			if _, ok := item.spec.PublicRequest.Headers[key]; !ok || strings.ContainsAny(value, "\r\n\x00") {
				return nil
			}
			req.Header.Set(key, value)
		}
		req.Header.Set("Authorization", "Bearer "+open.Token)
		matched, fields := current.match(req)
		if matched != item || !maps.Equal(fields, open.Path) {
			return nil
		}
		return req
	}
	return nil
}

func (d *debugSocket) control(kind, id, code string) error {
	var channel string
	if kind == "ready" {
		channel = rand.Text()
		d.channel = channel
	}
	data, err := json.Marshal(struct {
		Channel string `json:"channel,omitempty"`
		Type    string `json:"type"`
		Request string `json:"request_id"`
		Code    string `json:"code,omitempty"`
	}{channel, kind, id, code})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return d.conn.Write(ctx, websocket.MessageText, data)
}

func (d *debugSocket) close(status websocket.StatusCode, id, code string) {
	if d.closed {
		return
	}
	d.closed = true
	_ = d.control("closed", id, code)
	_ = d.conn.Close(status, code)
}
