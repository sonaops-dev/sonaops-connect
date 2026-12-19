package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// RFC 9110 §7.6.1. Never promote a connection option to a business
// parameter. Other fields are rebuilt explicitly for each hop.
func nominatedBusinessField(headers http.Header) bool {
	for _, line := range headers.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			name = strings.TrimSpace(name)
			switch strings.ToLower(name) {
			case "content-type", "content-encoding", "content-digest", "idempotency-key", "last-event-id":
				return true
			}
			if businessHeader(name) {
				return true
			}
		}
	}
	return false
}

func directJSONMedia(headers http.Header) bool {
	if nominatedBusinessField(headers) || len(headers.Values("Content-Type")) != 1 {
		return false
	}
	encodings := headers.Values("Content-Encoding")
	if len(encodings) > 1 || len(encodings) == 1 && !strings.EqualFold(encodings[0], "identity") {
		return false
	}
	value := headers.Get("Content-Type")
	if !jsonContentType(value) || strings.Contains(value, "*") {
		return false
	}
	_, params, _ := mime.ParseMediaType(value)
	return len(params) == 0 || len(params) == 1 && strings.EqualFold(params["charset"], "utf-8")
}

// Only forward approved JSON ranges. Check the final representation too,
// including explicit q=0 exclusions when a wildcard was offered.
func (a acceptHeader) negotiateJSON() responseMedia {
	var approved []string
	for _, r := range a.ranges {
		if !(r.kind == "application/*" || r.kind == "*/*" || jsonContentType(r.kind)) || !r.matchesParameters(map[string]string{"charset": "utf-8"}) {
			continue
		}
		value := mime.FormatMediaType(r.kind, r.params)
		if r.quality != 1 {
			value += ";q=" + strconv.FormatFloat(r.quality, 'f', -1, 64)
		}
		approved = append(approved, value)
	}
	for _, r := range a.ranges {
		kind := r.kind
		if kind == "*/*" || kind == "application/*" {
			kind = "application/json"
		}
		if jsonContentType(kind) && a.preference(kind, map[string]string{"charset": "utf-8"}).quality > 0 {
			value := strings.Join(approved, ", ")
			return responseMedia{outbound: value, client: a, limited: len(value) > maxAcceptBytes}
		}
	}
	return responseMedia{}
}

// Direct JSON is bounded and verified before commitment. Never copy upstream
// framing, cookies, authentication challenges, redirects or diagnostic headers.
func (item *route) directJSONResult(ctx context.Context, response *http.Response, diagnostic *upstreamDiagnostic, record *callRecord, token string) contract.Result {
	status := response.StatusCode
	var data []byte
	noBody := status == http.StatusNoContent || status == http.StatusResetContent
	if item.plan.NeedsResponseBody(status) || noBody {
		if response.ContentLength > maxPayload || noBody && response.ContentLength > 0 {
			return item.unconfirmed(record, true, invalidResponseFailure)
		}
		var err error
		data, err = io.ReadAll(io.LimitReader(response.Body, maxPayload+1))
		if err != nil {
			return item.outboundFailure(record, ctx, true, err)
		}
		if len(data) > maxPayload || response.ContentLength >= 0 && int64(len(data)) != response.ContentLength || noBody && len(data) > 0 {
			return item.unconfirmed(record, true, invalidResponseFailure)
		}
		if !noBody {
			kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
			if !directJSONMedia(response.Header) || item.media.client.ranges != nil && item.media.client.preference(kind, map[string]string{"charset": "utf-8"}).quality == 0 {
				return item.unconfirmed(record, true, invalidResponseFailure)
			}
		}
	}
	if ctx.Err() != nil {
		return item.outboundFailure(record, ctx, true, ctx.Err())
	}
	record.clock.phase(phaseResponseMapping)
	defer record.clock.phase(phaseIdle)
	output := item.plan.RespondJSON(status, data)
	if output.Direct && !noBody {
		if item.exposesCredential(data, token) {
			return item.unconfirmed(record, true, invalidResponseFailure)
		}
		output.JSONContentType = response.Header.Get("Content-Type")
		if diagnostic != nil {
			value, err := contract.DecodeJSON(data)
			if err != nil {
				return item.unconfirmed(record, true, invalidResponseFailure)
			}
			diagnostic.observe(value, true)
			output.Data = value
		}
	}
	if ctx.Err() != nil {
		return item.outboundFailure(record, ctx, true, ctx.Err())
	}
	return item.mappedResult(record, status, output)
}

// Direct mode cannot redact by rewriting the client's bytes. Reject echoes,
// including escaped JSON strings and keys, without building a field tree.
func (item *route) exposesCredential(data []byte, token string) bool {
	contains := func(value string) bool {
		if token != "" && strings.Contains(value, token) {
			return true
		}
		if item.auth != nil {
			for _, secret := range item.auth.secrets {
				if secret != "" && strings.Contains(value, secret) {
					return true
				}
			}
		}
		return false
	}
	if token == "" && (item.auth == nil || len(item.auth.secrets) == 0) {
		return false
	}
	if contains(string(data)) {
		return true
	}
	if !bytes.ContainsRune(data, '\\') {
		return false
	}
	for len(data) > 0 {
		start := bytes.IndexByte(data, '"')
		if start < 0 {
			break
		}
		data = data[start:]
		escaped := false
		end := 1
		for ; end < len(data) && data[end] != '"'; end++ {
			if data[end] == '\\' {
				escaped = true
				end++
			}
		}
		if end >= len(data) {
			return true
		}
		if escaped {
			var value string
			if json.Unmarshal(data[:end+1], &value) != nil || contains(value) {
				return true
			}
		}
		data = data[end+1:]
	}
	return false
}
