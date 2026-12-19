package server

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type manifestAPI struct {
	Key      string            `json:"key"`
	Group    string            `json:"group"`
	Upstream string            `json:"upstream"`
	Schemas  []string          `json:"schemas"`
	Sections map[string]string `json:"sections"`
}
type portableManifest struct {
	Digest  string            `json:"digest"`
	Name    string            `json:"name"`
	APIs    []manifestAPI     `json:"apis"`
	Groups  map[string]string `json:"groups"`
	Schemas map[string]string `json:"schemas"`
}

// Each environment may compute its own manifest. No live deployment metadata
// or configuration values are included apart from portable resource keys.
func inspectBundle(b contract.APIBundle) (portableManifest, error) {
	var out portableManifest
	invalid := bundleInputError("Invalid or unsafe portable bundle")
	if err := b.Validate(); err != nil {
		return out, invalid
	}
	digest, err := b.ContentDigest()
	if err != nil {
		return out, invalid
	}
	out = portableManifest{Digest: digest, Name: b.Name, Groups: map[string]string{}, Schemas: map[string]string{}}
	for _, g := range b.Groups {
		value, err := configDigest(g)
		if err != nil {
			return out, invalid
		}
		out.Groups[g.Key] = value
	}
	for _, schema := range b.Schemas {
		value, err := configDigest(schema)
		if err != nil {
			return out, invalid
		}
		out.Schemas[schema.Key+"@"+schema.Revision] = value
	}
	for _, a := range b.APIs {
		item := manifestAPI{Key: a.Key, Group: a.GroupKey, Upstream: a.UpstreamKey, Schemas: []string{}, Sections: map[string]string{}}
		closure, err := contract.SchemaClosure([]contract.Route{a.Definition.Route(a.GroupKey, a.UpstreamKey)}, b.Schemas)
		if err != nil {
			return out, invalid
		}
		for _, schema := range closure {
			item.Schemas = append(item.Schemas, schema.Key+"@"+schema.Revision)
		}
		slices.Sort(item.Schemas)
		raw, err := contract.CanonicalConfigJSON(a.Definition)
		if err != nil {
			return out, invalid
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return out, invalid
		}
		for field, value := range fields {
			hash, err := configDigest(value)
			if err != nil {
				return out, invalid
			}
			item.Sections[field] = hash
		}
		out.APIs = append(out.APIs, item)
	}
	return out, nil
}

func (s *service) inspectBundleHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var b contract.APIBundle
	if !decode(w, r, &b, contract.MaxBundleBytes) {
		return
	}
	out, err := inspectBundle(b)
	s.writeBundleResult(w, r, out, 200, err)
}
