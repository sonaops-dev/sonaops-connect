package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const (
	SnapshotSchemaVersion = 14
	maxSnapshotSize       = 32 << 20
	maxSnapshotValues     = 2_000_000
)

type Snapshot struct {
	Inbound  []InboundRevision `json:"inbound"`
	Schemas  []SchemaRevision  `json:"schemas"`
	Services []Service         `json:"services"`
	Routes   []Route           `json:"routes"`
	Policy   RuntimePolicy     `json:"policy"`
}

type snapshotDocument struct {
	CompilerDigest string          `json:"compiler_digest"`
	SchemaVersion  int             `json:"schema_version"`
	PayloadHash    string          `json:"payload_hash"`
	PolicyHash     string          `json:"policy_hash"`
	Payload        json.RawMessage `json:"payload"`
}

// NormalizeSnapshot gives snapshot collections one representation before hashing
// or persistence. Collection order has no routing meaning; each route and
// service keeps its stable identity. Clone both slices before sorting so
// normalization never changes a caller's working snapshot.
func NormalizeSnapshot(snapshot Snapshot) Snapshot {
	snapshot.Inbound = append([]InboundRevision{}, snapshot.Inbound...)
	slices.SortFunc(snapshot.Inbound, func(a, b InboundRevision) int { return strings.Compare(a.ID, b.ID) })
	snapshot.Schemas = slices.Clone(snapshot.Schemas)
	if snapshot.Schemas == nil {
		snapshot.Schemas = []SchemaRevision{}
	}
	slices.SortFunc(snapshot.Schemas, func(a, b SchemaRevision) int { return strings.Compare(a.Key+"@"+a.Revision, b.Key+"@"+b.Revision) })
	snapshot.Routes = append([]Route{}, snapshot.Routes...)
	snapshot.Services = append([]Service{}, snapshot.Services...)
	for i := range snapshot.Services {
		snapshot.Services[i].Nodes = slices.Clone(snapshot.Services[i].Nodes)
	}
	slices.SortFunc(snapshot.Routes, func(a, b Route) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(snapshot.Services, func(a, b Service) int { return strings.Compare(a.ID, b.ID) })
	for i := range snapshot.Routes {
		snapshot.Routes[i].SchemaCatalog = snapshot.Schemas
	}
	return snapshot
}

func EncodeSnapshot(snapshot Snapshot) ([]byte, error) {
	snapshot = NormalizeSnapshot(snapshot)
	if err := snapshot.validate(nil); err != nil {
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
		CompilerDigest: CompilerDigest(), SchemaVersion: SnapshotSchemaVersion, PayloadHash: hashSnapshotPayload(payload),
		PolicyHash: hashSnapshotPayload(policy), Payload: payload,
	})
	if err == nil && len(document) > maxSnapshotSize {
		return nil, errors.New("release exceeds snapshot size limit")
	}
	return document, err
}

func DecodeSnapshot(data []byte) (Snapshot, error) {
	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return Snapshot{}, err
	}
	return snapshot, snapshot.validate(nil)
}

// SnapshotRoute carries the fully resolved declaration and the plan produced
// during snapshot validation. They share the same sorted order as the payload.
type SnapshotRoute struct {
	Inbound *InboundRevision
	Route   Route
	Plan    *Plan
}

// DecodeCompiledSnapshot verifies the release and returns the plans created
// during validation for the Gateway to install atomically.
func DecodeCompiledSnapshot(data []byte) (Snapshot, []SnapshotRoute, error) {
	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return Snapshot{}, nil, err
	}
	routes := make([]SnapshotRoute, 0, len(snapshot.Routes))
	if err := snapshot.validate(func(route Route, plan *Plan, inbound *InboundRevision) {
		routes = append(routes, SnapshotRoute{inbound, route, plan})
	}); err != nil {
		return Snapshot{}, nil, err
	}
	return snapshot, routes, nil
}

func decodeSnapshot(data []byte) (Snapshot, error) {
	tree, err := parseSnapshotJSON(data)
	if err != nil {
		return Snapshot{}, err
	}
	document, ok := tree.(map[string]any)
	if !ok || len(document) != 5 {
		return Snapshot{}, errors.New("release snapshot fields are missing or unknown")
	}
	if document["compiler_digest"] != CompilerDigest() {
		return Snapshot{}, errors.New("release snapshot compiler environment mismatch")
	}
	if document["schema_version"] != json.Number(strconv.Itoa(SnapshotSchemaVersion)) {
		return Snapshot{}, errors.New("unsupported release snapshot schema version")
	}
	hash, hashOK := document["payload_hash"].(string)
	payloadObject, payloadOK := document["payload"].(map[string]any)
	if !hashOK || !payloadOK || len(payloadObject) != 5 {
		return Snapshot{}, errors.New("invalid release snapshot payload")
	}
	for _, key := range []string{"routes", "services", "schemas", "inbound"} {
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
	typed, err := json.Marshal(snapshot)
	if err != nil {
		return Snapshot{}, err
	}
	typedTree, err := parseSnapshotJSON(typed)
	if err != nil {
		return Snapshot{}, err
	}
	canonical, err := json.Marshal(typedTree)
	if err != nil || !bytes.Equal(canonical, payload) {
		return Snapshot{}, errors.New("release payload differs from the current format")
	}
	return NormalizeSnapshot(snapshot), nil
}

func (snapshot Snapshot) validate(onCompile func(Route, *Plan, *InboundRevision)) error {
	if err := ValidateTaskFamilies(snapshot.Routes); err != nil {
		return err
	}
	if err := ValidateConsumerVersions(snapshot.Routes, true); err != nil {
		return err
	}
	closure, err := SchemaClosure(snapshot.Routes, snapshot.Schemas)
	if err != nil {
		return err
	}
	if len(closure) != len(snapshot.Schemas) {
		return errors.New("snapshot contains unused or duplicate schema revisions")
	}
	if err := snapshot.Policy.Validate(); err != nil {
		return err
	}
	services := make(map[string]bool, len(snapshot.Services))
	audiences := make(map[string]string, len(snapshot.Services))
	for _, service := range snapshot.Services {
		if service.ID == "" || service.Revision == "" || services[service.ID] || (audiences[service.Identifier] != "" && audiences[service.Identifier] != service.ID) {
			return errors.New("missing or duplicate service identity")
		}
		if err := service.Validate(); err != nil {
			return err
		}
		services[service.ID] = true
		audiences[service.Identifier] = service.ID
	}
	routes := make(map[string]bool, len(snapshot.Routes))
	paths := map[string]bool{}
	for i := range snapshot.Inbound {
		v := &snapshot.Inbound[i]
		if !uuidPattern.MatchString(v.ID) || !uuidPattern.MatchString(v.Revision) || routes[v.ID] || paths[v.Definition.Path] {
			return errors.New("invalid or duplicate inbound revision")
		}
		route, plan, err := v.Definition.Compile(v.ID)
		if err != nil {
			return err
		}
		service, ok := snapshot.ServiceByID(route.ServiceID)
		if !ok || service.CallerIdentity.Type != "signed_jwt" {
			return errors.New("inbound endpoints require a signed_jwt service")
		}
		if err = ValidateRouteService(route, service); err != nil {
			return err
		}
		if _, err = ResolveGovernance(snapshot.Policy, service, route, nil); err != nil {
			return err
		}
		routes[v.ID] = true
		paths[route.Path] = true
		if onCompile != nil {
			onCompile(route, plan, v)
		}
	}
	buckets := make(map[routeBucket][]Route)
	groupProducts := make(map[string]string)
	for _, route := range snapshot.Routes {
		if !uuidPattern.MatchString(route.ID) || !uuidPattern.MatchString(route.GroupID) ||
			!uuidPattern.MatchString(route.ProductID) || strings.TrimSpace(route.Product) == "" ||
			routes[route.ID] || !services[route.ServiceID] {
			return errors.New("invalid route identity, product or service reference")
		}
		if product, ok := groupProducts[route.GroupID]; ok && product != route.ProductID {
			return errors.New("API group belongs to multiple products")
		}
		groupProducts[route.GroupID] = route.ProductID
		expanded, err := ResolveRouteSchemas(route, snapshot.Schemas)
		if err != nil {
			return err
		}
		plan, err := compileResolvedRoute(expanded, false)
		if err != nil {
			return err
		}
		if onCompile != nil {
			onCompile(expanded, plan, nil)
		}
		key := routeBucket{route.Method, countSegments(route.Path)}
		for _, prior := range buckets[key] {
			if Overlaps(prior, route) {
				return errors.New("overlapping public routes")
			}
		}
		routes[route.ID] = true
		buckets[key] = append(buckets[key], route)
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
	budget := maxSnapshotValues
	value, err := readJSON(decoder, 0, &budget, true)
	if err != nil {
		return nil, fmt.Errorf("invalid release snapshot JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("release snapshot must contain one JSON value")
	}
	return value, nil
}

type routeBucket struct {
	method   string
	segments int
}

func countSegments(path string) int { return strings.Count(path, "/") }

// ServiceByID resolves the current connection configuration within a snapshot.
func (snapshot Snapshot) ServiceByID(id string) (Service, bool) {
	for _, service := range snapshot.Services {
		if service.ID == id {
			return service, true
		}
	}
	return Service{}, false
}
