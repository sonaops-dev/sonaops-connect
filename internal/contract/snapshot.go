package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	SnapshotSchemaVersion = 1
	maxSnapshotSize       = 32 << 20
	maxSnapshotDepth      = 16
)

type snapshotDocument struct {
	SchemaVersion int             `json:"schema_version"`
	PayloadHash   string          `json:"payload_hash"`
	Routes        json.RawMessage `json:"routes"`
}

// EncodeSnapshot writes the current release format. Its digest covers the entire
// routes value, including array order and explicitly present fields.
func EncodeSnapshot(routes []Route) ([]byte, error) {
	if routes == nil {
		routes = []Route{}
	}
	raw, err := json.Marshal(routes)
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
	document, err := json.Marshal(snapshotDocument{
		SchemaVersion: SnapshotSchemaVersion, PayloadHash: hashSnapshotPayload(payload), Routes: payload,
	})
	if err == nil && len(document) > maxSnapshotSize {
		return nil, errors.New("release exceeds snapshot size limit")
	}
	return document, err
}

// DecodeSnapshot accepts historical route arrays and verifies current documents.
func DecodeSnapshot(data []byte) ([]Route, error) {
	tree, err := parseSnapshotJSON(data)
	if err != nil {
		return nil, err
	}
	var (
		routes []any
		hash   string
		verify bool
	)
	switch document := tree.(type) {
	case []any:
		routes = document
	case map[string]any:
		if len(document) != 3 {
			return nil, errors.New("release snapshot fields are missing or unknown")
		}
		version, ok := document["schema_version"].(json.Number)
		if !ok || version != json.Number("1") {
			return nil, errors.New("unsupported release snapshot schema version")
		}
		var hashOK, routesOK bool
		hash, hashOK = document["payload_hash"].(string)
		routes, routesOK = document["routes"].([]any)
		if !hashOK || !routesOK {
			return nil, errors.New("invalid release snapshot payload")
		}
		verify = true
	default:
		return nil, errors.New("release snapshot must contain a route array or versioned document")
	}
	for _, route := range routes {
		if _, ok := route.(map[string]any); !ok {
			return nil, errors.New("release route must be an object")
		}
	}

	payload, err := json.Marshal(routes)
	if err != nil {
		return nil, err
	}
	if verify && hashSnapshotPayload(payload) != hash {
		return nil, errors.New("release snapshot payload hash mismatch")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var result []Route
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode release routes: %w", err)
	}
	return result, nil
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
