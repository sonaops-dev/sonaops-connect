package contract

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	WebhookIDHeader        = "Webhook-Id"
	WebhookTimestampHeader = "Webhook-Timestamp"
	WebhookSignatureHeader = "Webhook-Signature"
)

var errInvalidWebhookSignature = errors.New("invalid webhook signature")

type StandardWebhookProof struct {
	ID         string
	timestamp  string
	sent       time.Time
	signatures [][]byte
}

func ParseStandardWebhookSecret(text string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(text, "whsec_")
	if !ok || len(encoded) > 88 {
		return nil, errors.New("invalid Standard Webhooks signing secret")
	}
	secret, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(secret) < 24 || len(secret) > 64 || base64.StdEncoding.EncodeToString(secret) != encoded {
		clear(secret)
		return nil, errors.New("invalid Standard Webhooks signing secret")
	}
	return secret, nil
}

func validWebhookID(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func ParseStandardWebhookProof(header http.Header, now time.Time, tolerance time.Duration) (StandardWebhookProof, error) {
	ids := header.Values(WebhookIDHeader)
	timestamps := header.Values(WebhookTimestampHeader)
	headers := header.Values(WebhookSignatureHeader)
	if len(ids) != 1 || !validWebhookID(ids[0]) || len(timestamps) != 1 || len(headers) != 1 || len(headers[0]) > 384 {
		return StandardWebhookProof{}, errInvalidWebhookSignature
	}
	rawTimestamp := timestamps[0]
	stamp, err := strconv.ParseInt(rawTimestamp, 10, 64)
	if err != nil || stamp <= 0 || strconv.FormatInt(stamp, 10) != rawTimestamp {
		return StandardWebhookProof{}, errInvalidWebhookSignature
	}
	proof := StandardWebhookProof{ID: ids[0], timestamp: rawTimestamp, sent: time.Unix(stamp, 0)}
	if !proof.Fresh(now, tolerance) {
		return StandardWebhookProof{}, errInvalidWebhookSignature
	}
	for candidate := range strings.SplitSeq(headers[0], " ") {
		encoded, ok := strings.CutPrefix(candidate, "v1,")
		if !ok || len(encoded) != base64.StdEncoding.EncodedLen(sha256.Size) || len(proof.signatures) >= 4 {
			return StandardWebhookProof{}, errInvalidWebhookSignature
		}
		signature, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil || len(signature) != sha256.Size || base64.StdEncoding.EncodeToString(signature) != encoded {
			return StandardWebhookProof{}, errInvalidWebhookSignature
		}
		proof.signatures = append(proof.signatures, signature)
	}
	return proof, nil
}

func (p StandardWebhookProof) Fresh(now time.Time, tolerance time.Duration) bool {
	now = now.Truncate(time.Second)
	return !p.sent.Before(now.Add(-tolerance)) && !p.sent.After(now.Add(tolerance))
}

func webhookMAC(secret []byte, id, timestamp string, payload []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = io.WriteString(mac, id+"."+timestamp+".")
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}

func SignStandardWebhook(secret []byte, id string, timestamp time.Time, payload []byte) string {
	return "v1," + base64.StdEncoding.EncodeToString(webhookMAC(secret, id, strconv.FormatInt(timestamp.Unix(), 10), payload))
}

func (p StandardWebhookProof) Verify(secret, payload []byte) bool {
	digest := webhookMAC(secret, p.ID, p.timestamp, payload)
	valid := 0
	for _, signature := range p.signatures {
		valid |= subtle.ConstantTimeCompare(digest, signature)
	}
	return valid == 1
}
