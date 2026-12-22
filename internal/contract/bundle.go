package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	BundleVersion  = "sonaops.io/v11"
	BundleKind     = "ApiBundle"
	MaxBundleBytes = 4 << 20
	MaxBundleAPIs  = 200
)

var resourceKey = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,79}$`)

func ResourceKey(key string) bool { return resourceKey.MatchString(key) }

type APIVersionIdentity struct {
	FamilyID string `json:"family_id"`
	Version  string `json:"version"`
}

// APIDefinition contains portable route settings. Database IDs and lifecycle
// decisions belong to the target deployment.
type APIDefinition struct {
	WebSocketPolicy *WebSocketPolicy    `json:"websocket_policy,omitempty"`
	ConsumerVersion *APIVersionIdentity `json:"consumer_version"`
	Task            *TaskOperation      `json:"task,omitempty"`
	TransferPolicy  *TransferPolicy     `json:"transfer_policy,omitempty"`
	StreamPolicy    *StreamPolicy       `json:"stream_policy,omitempty"`
	Governance      *GovernanceLimits   `json:"governance,omitempty"`
	CallPolicy      *CallPolicy         `json:"call_policy,omitempty"`
	Name            string              `json:"name"`
	Description     string              `json:"description,omitempty"`
	Method          string              `json:"method"`
	Path            string              `json:"path"`
	ServiceMethod   string              `json:"service_method"`
	ServicePath     string              `json:"service_path"`
	TimeoutMS       int                 `json:"timeout_ms"`
	RatePerMinute   int                 `json:"rate_per_minute"`
	RequestMode     string              `json:"request_mode"`
	ResponseMode    string              `json:"response_mode"`
	PublicRequest   RequestSpec         `json:"public_request"`
	ServiceRequest  RequestSpec         `json:"service_request"`
	Bindings        []Binding           `json:"bindings"`
	PublicResponse  ResponseSpec        `json:"public_response"`
	Outcome         Outcome             `json:"outcome"`
}

func DefinitionOf(r Route) APIDefinition {
	var identity *APIVersionIdentity
	if v := r.ConsumerVersion; v != nil {
		identity = &APIVersionIdentity{FamilyID: v.FamilyID, Version: v.Version}
	}
	return APIDefinition{ConsumerVersion: identity, Task: r.Task, TransferPolicy: r.TransferPolicy, StreamPolicy: r.StreamPolicy, Governance: r.Governance, CallPolicy: r.CallPolicy, WebSocketPolicy: r.WebSocketPolicy,
		Name: r.Name, Description: r.Description, Method: r.Method, Path: r.Path,
		ServiceMethod: r.ServiceMethod, ServicePath: r.ServicePath,
		TimeoutMS: r.TimeoutMS, RatePerMinute: r.RatePerMinute,
		RequestMode: r.RequestMode, ResponseMode: r.ResponseMode, PublicRequest: r.PublicRequest, ServiceRequest: r.ServiceRequest,
		Bindings: r.Bindings, PublicResponse: r.PublicResponse, Outcome: r.Outcome,
	}
}

func (d APIDefinition) Route(groupID, serviceID string) Route {
	var version *ConsumerVersion
	if v := d.ConsumerVersion; v != nil {
		version = &ConsumerVersion{FamilyID: v.FamilyID, Version: v.Version, State: ConsumerActive}
	}
	return Route{ConsumerVersion: version, Task: d.Task, TransferPolicy: d.TransferPolicy, StreamPolicy: d.StreamPolicy, Governance: d.Governance, CallPolicy: d.CallPolicy, WebSocketPolicy: d.WebSocketPolicy,
		Name: d.Name, Description: d.Description, Method: d.Method, Path: d.Path,
		GroupID: groupID, ServiceID: serviceID,
		ServiceMethod: d.ServiceMethod, ServicePath: d.ServicePath,
		TimeoutMS: d.TimeoutMS, RatePerMinute: d.RatePerMinute,
		RequestMode: d.RequestMode, ResponseMode: d.ResponseMode, PublicRequest: d.PublicRequest, ServiceRequest: d.ServiceRequest,
		Bindings: d.Bindings, PublicResponse: d.PublicResponse, Outcome: d.Outcome,
	}
}

type BundleAPI struct {
	Key        string        `json:"key"`
	GroupKey   string        `json:"group_key"`
	ServiceKey string        `json:"service_key"`
	Definition APIDefinition `json:"definition"`
}

type BundleGroup struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ProductKey  string `json:"product_key"`
}

type BundleProduct struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type APIBundle struct {
	Schemas    []SchemaRevision `json:"schemas"`
	APIVersion string           `json:"api_version"`
	Kind       string           `json:"kind"`
	Name       string           `json:"name"`
	Products   []BundleProduct  `json:"products"`
	Groups     []BundleGroup    `json:"groups"`
	APIs       []BundleAPI      `json:"apis"`
}

func (b APIBundle) MarshalJSON() ([]byte, error) {
	type document APIBundle
	b.Schemas = append([]SchemaRevision{}, b.Schemas...)
	slices.SortFunc(b.Schemas, func(a, b SchemaRevision) int { return strings.Compare(a.Key+"@"+a.Revision, b.Key+"@"+b.Revision) })
	return json.Marshal(document(b))
}

func (b *APIBundle) UnmarshalJSON(raw []byte) error {
	if len(raw) > MaxBundleBytes+4096 {
		return errors.New("API bundle exceeds permitted size")
	}
	tree, err := parseSnapshotJSON(raw)
	if err != nil {
		return fmt.Errorf("invalid API bundle JSON: %w", err)
	}
	object, ok := tree.(map[string]any)
	if !ok {
		return errors.New("bundle must be an object")
	}
	if _, ok = object["schemas"].([]any); !ok {
		return errors.New("bundle schemas must be an explicit array")
	}
	if _, ok = object["products"].([]any); !ok {
		return errors.New("bundle products must be an explicit array")
	}
	type bundleDocument APIBundle
	return DecodeDocument(raw, (*bundleDocument)(b))
}

func (b APIBundle) Validate() error {
	if b.APIVersion != BundleVersion || b.Kind != BundleKind ||
		!ResourceKey(b.Name) || len(b.APIs) < 1 || len(b.APIs) > MaxBundleAPIs || len(b.Groups) > len(b.APIs) ||
		len(b.Products) == 0 || len(b.Products) > len(b.Groups) {
		return errors.New("invalid API bundle header or item limits")
	}
	routes := []Route{}
	for _, api := range b.APIs {
		route := api.Definition.Route("", api.ServiceKey)
		route.GroupID = api.GroupKey
		route.SchemaCatalog = b.Schemas
		routes = append(routes, route)
	}
	// Portable subsets may omit peers; the merged desired release must be complete.
	if err := validateTaskFamilies(routes, false); err != nil {
		return err
	}
	if err := ValidateConsumerVersions(routes, false); err != nil {
		return err
	}
	closure, err := SchemaClosure(routes, b.Schemas)
	if err != nil {
		return err
	}
	if len(closure) != len(b.Schemas) {
		return errors.New("bundle includes unused schema revisions")
	}
	for _, schema := range closure {
		if schemaHasCredentialLiteral(schema.Definition, false) {
			return fmt.Errorf("credential literal in reusable schema %q", schema.Key)
		}
	}
	products := make(map[string]bool, len(b.Products))
	productNames := make(map[string]bool, len(b.Products))
	for _, product := range b.Products {
		if !ResourceKey(product.Key) || products[product.Key] || productNames[product.Name] {
			return fmt.Errorf("invalid or duplicate product key %q", product.Key)
		}
		if err := ValidateDisplayMetadata(product.Name, product.Description, ResourceDescriptionLimit, true); err != nil {
			return fmt.Errorf("product %q: %w", product.Key, err)
		}
		products[product.Key] = true
		productNames[product.Name] = true
	}
	groups := make(map[string]bool, len(b.Groups))
	groupNames := make(map[[2]string]bool, len(b.Groups))
	usedProducts := make(map[string]bool, len(b.Products))
	for _, group := range b.Groups {
		name := [2]string{group.ProductKey, group.Name}
		if !ResourceKey(group.Key) || groups[group.Key] || groupNames[name] || !products[group.ProductKey] {
			return fmt.Errorf("invalid or duplicate group key %q", group.Key)
		}
		if err := ValidateDisplayMetadata(group.Name, group.Description, ResourceDescriptionLimit, true); err != nil {
			return fmt.Errorf("API group %q: %w", group.Key, err)
		}
		groups[group.Key] = true
		groupNames[name] = true
		usedProducts[group.ProductKey] = true
	}
	if len(usedProducts) != len(products) {
		return errors.New("bundle includes an unused product")
	}
	apis := make(map[string]BundleAPI, len(b.APIs))
	usedGroups := make(map[string]bool, len(b.Groups))
	paths := make(map[[2]string]bool, len(b.APIs))
	for _, api := range b.APIs {
		if !ResourceKey(api.Key) || apis[api.Key].Key != "" || !groups[api.GroupKey] || !ServiceIdentifier(api.ServiceKey) {
			return fmt.Errorf("invalid key or dependency for API %q", api.Key)
		}
		route := api.Definition.Route("", "")
		route.SchemaCatalog = b.Schemas
		if err := Validate(route); err != nil {
			return fmt.Errorf("invalid definition for API %q: %w", api.Key, err)
		}
		expanded, err := ResolveRouteSchemas(route, b.Schemas)
		if err != nil {
			return err
		}
		if err := validatePortableLiterals(DefinitionOf(expanded)); err != nil {
			return fmt.Errorf("invalid portable configuration for API %q: %w", api.Key, err)
		}
		identity := [2]string{api.Definition.Method, api.Definition.Path}
		if paths[identity] {
			return fmt.Errorf("duplicate API path for %q", api.Key)
		}
		paths[identity] = true
		usedGroups[api.GroupKey] = true
		apis[api.Key] = api
	}
	if len(usedGroups) != len(groups) {
		return errors.New("bundle includes an unused API group")
	}
	return nil
}

// ContentDigest sorts entries by stable identifier and preserves rule ordering.
func (b APIBundle) ContentDigest() (string, error) {
	b.APIs = slices.Clone(b.APIs)
	b.Groups = slices.Clone(b.Groups)
	b.Products = slices.Clone(b.Products)
	slices.SortFunc(b.APIs, func(a, b BundleAPI) int { return strings.Compare(a.Key, b.Key) })
	slices.SortFunc(b.Groups, func(a, b BundleGroup) int { return strings.Compare(a.Key, b.Key) })
	slices.SortFunc(b.Products, func(a, b BundleProduct) int { return strings.Compare(a.Key, b.Key) })
	return bundleDigest(b)
}

func bundleDigest(value any) (string, error) {
	canonical, err := CanonicalConfigJSON(value)
	if err != nil {
		return "", err
	}
	return "sha256:" + hashSnapshotPayload(canonical), nil
}

// CanonicalConfigJSON normalizes lexical JSON differences including object
// order and equal numeric forms when comparing stored API configurations.
func CanonicalConfigJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBundleBytes {
		return nil, errors.New("API configuration exceeds permitted size")
	}
	tree, err := parseSnapshotJSON(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(tree)
}
