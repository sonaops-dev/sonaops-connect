package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	SnapshotSchemaVersion = 3
	maxSnapshotSize       = 32 << 20
	maxSnapshotDepth      = 16
)

type Snapshot struct {
	Upstreams []Upstream    `json:"upstreams"`
	Routes    []Route       `json:"routes"`
	Policy    RuntimePolicy `json:"policy"`
}

type snapshotDocument struct {
	SchemaVersion int             `json:"schema_version"`
	PayloadHash   string          `json:"payload_hash"`
	PolicyHash    string          `json:"policy_hash"`
	Payload       json.RawMessage `json:"payload"`
}

func EncodeSnapshot(snapshot Snapshot) ([]byte, error) {
	if snapshot.Routes == nil {
		snapshot.Routes = []Route{}
	}
	if snapshot.Upstreams == nil {
		snapshot.Upstreams = []Upstream{}
	}
	if err := snapshot.validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	tree, err := parseSnapshotJSON(raw)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	policy, err := json.Marshal(tree.(map[string]any)["policy"])
	if err != nil {
		return nil, err
	}
	document, err := json.Marshal(snapshotDocument{
		SchemaVersion: SnapshotSchemaVersion, PayloadHash: hashSnapshotPayload(payload),
		PolicyHash: hashSnapshotPayload(policy), Payload: payload,
	})
	if err == nil && len(document) > maxSnapshotSize {
		return nil, errors.New("release exceeds snapshot size limit")
	}
	return document, err
}

func DecodeSnapshot(data []byte) (Snapshot, error) {
	tree, err := parseSnapshotJSON(data)
	if err != nil {
		return Snapshot{}, err
	}
	document, ok := tree.(map[string]any)
	if !ok || len(document) != 4 {
		return Snapshot{}, errors.New("release snapshot fields are missing or unknown")
	}
	if document["schema_version"] != json.Number(strconv.Itoa(SnapshotSchemaVersion)) {
		return Snapshot{}, errors.New("unsupported release snapshot schema version")
	}
	hash, hashOK := document["payload_hash"].(string)
	payloadObject, payloadOK := document["payload"].(map[string]any)
	if !hashOK || !payloadOK || len(payloadObject) != 3 {
		return Snapshot{}, errors.New("invalid release snapshot payload")
	}
	for _, key := range []string{"routes", "upstreams"} {
		entries, ok := payloadObject[key].([]any)
		if !ok {
			return Snapshot{}, errors.New("release snapshot collections must be arrays")
		}
		for _, entry := range entries {
			if _, ok := entry.(map[string]any); !ok {
				return Snapshot{}, errors.New("release snapshot entries must be objects")
			}
		}
	}
	payload, err := json.Marshal(payloadObject)
	if err != nil {
		return Snapshot{}, err
	}
	if hashSnapshotPayload(payload) != hash {
		return Snapshot{}, errors.New("release snapshot payload hash mismatch")
	}
	policy, err := json.Marshal(payloadObject["policy"])
	if err != nil {
		return Snapshot{}, err
	}
	policyHash, ok := document["policy_hash"].(string)
	if !ok {
		return Snapshot{}, errors.New("missing runtime policy digest")
	}
	if _, err := DecodeRuntimePolicy(policy, policyHash); err != nil {
		return Snapshot{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var snapshot Snapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return Snapshot{}, fmt.Errorf("decode release payload: %w", err)
	}
	return snapshot, snapshot.validate()
}

func (snapshot Snapshot) validate() error {
	if err := snapshot.Policy.Validate(); err != nil {
		return err
	}
	upstreams := make(map[string]bool, len(snapshot.Upstreams))
	audiences := make(map[string]bool, len(snapshot.Upstreams))
	for _, upstream := range snapshot.Upstreams {
		if upstream.ID == "" || upstreams[upstream.ID] || audiences[upstream.Identifier] {
			return errors.New("missing or duplicate upstream identity")
		}
		if err := upstream.Validate(); err != nil {
			return err
		}
		upstreams[upstream.ID] = true
		audiences[upstream.Identifier] = true
	}
	routes := make(map[string]bool, len(snapshot.Routes))
	shapes := make(map[string]bool, len(snapshot.Routes))
	for _, route := range snapshot.Routes {
		if !uuidPattern.MatchString(route.ID) || !uuidPattern.MatchString(route.GroupID) ||
			routes[route.ID] || !upstreams[route.UpstreamID] {
			return errors.New("invalid route identity or upstream reference")
		}
		if err := Validate(route); err != nil {
			return err
		}
		shape := Shape(route)
		if shapes[shape] {
			return errors.New("duplicate public route")
		}
		routes[route.ID] = true
		shapes[shape] = true
	}
	return nil
}

func hashSnapshotPayload(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func parseSnapshotJSON(data []byte) (any, error) {
	if len(data) > maxSnapshotSize {
		return nil, errors.New("release exceeds snapshot size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := snapshotValue(decoder, 0)
	if err != nil {
		return nil, fmt.Errorf("invalid release snapshot JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("release snapshot must contain one JSON value")
	}
	return value, nil
}

// Reading object members before decoding into structs prevents duplicate keys
// and case aliases from being silently collapsed.
func snapshotValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > maxSnapshotDepth {
		return nil, errors.New("snapshot nesting limit exceeded")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := token.(string)
			if !ok || key == "" || strings.ContainsFunc(key, func(r rune) bool {
				return r != '_' && (r < 'a' || r > 'z')
			}) {
				return nil, errors.New("invalid snapshot field name")
			}
			if _, exists := object[key]; exists {
				return nil, errors.New("duplicate snapshot field")
			}
			value, err := snapshotValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case json.Delim('['):
		array := []any{}
		for decoder.More() {
			value, err := snapshotValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return array, nil
	default:
		return token, nil
	}
}
