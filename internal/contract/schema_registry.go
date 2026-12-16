package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

type SchemaReference struct {
	Key      string `json:"key"`
	Revision string `json:"revision"`
}

type SchemaRevision struct {
	Key        string `json:"key"`
	Revision   string `json:"revision"`
	Definition Schema `json:"definition"`
}

func SchemaRevisionDigest(s Schema) (string, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func (r SchemaReference) Validate() error {
	if !ResourceKey(r.Key) || len(r.Revision) != 71 || !strings.HasPrefix(r.Revision, "sha256:") || r.Revision != strings.ToLower(r.Revision) {
		return errors.New("schema reference requires a stable key and immutable SHA-256 revision")
	}
	if _, e := hex.DecodeString(r.Revision[7:]); e != nil {
		return errors.New("invalid schema revision")
	}
	return nil
}

func schemaIdentity(r SchemaReference) string { return r.Key + "@" + r.Revision }

// ResolveSchemas expands only the supplied immutable local catalog. A single
// expansion budget covers references and inline nodes, including repeated uses.
func ResolveSchemas(s Schema, catalog []SchemaRevision) (Schema, error) {
	index := map[string]Schema{}
	for _, r := range catalog {
		id := schemaIdentity(SchemaReference{r.Key, r.Revision})
		if _, ok := index[id]; ok {
			return Schema{}, errors.New("duplicate schema revision")
		}
		digest, e := SchemaRevisionDigest(r.Definition)
		if e != nil || digest != r.Revision {
			return Schema{}, errors.New("schema revision digest mismatch")
		}
		index[id] = r.Definition
	}
	budget := maxSchemaNodes
	path := map[string]bool{}
	var expand func(Schema, int) (Schema, error)
	expand = func(v Schema, depth int) (Schema, error) {
		budget--
		if depth > maxSchemaDepth || budget < 0 {
			return Schema{}, errors.New("expanded schema exceeds shape limits")
		}
		if v.Reference != nil {
			if e := v.Reference.Validate(); e != nil {
				return Schema{}, e
			}
			id := schemaIdentity(*v.Reference)
			if path[id] {
				return Schema{}, errors.New("cyclic schema reference")
			}
			target, ok := index[id]
			if !ok {
				return Schema{}, fmt.Errorf("missing schema revision %s", id)
			}
			path[id] = true
			out, e := expand(target, depth+1)
			delete(path, id)
			return out, e
		}
		out := v
		out.Properties = map[string]Schema{}
		for k, child := range v.Properties {
			x, e := expand(child, depth+1)
			if e != nil {
				return Schema{}, e
			}
			out.Properties[k] = x
		}
		if v.Properties == nil {
			out.Properties = nil
		}
		if v.Items != nil {
			x, e := expand(*v.Items, depth+1)
			if e != nil {
				return Schema{}, e
			}
			out.Items = &x
		}
		return out, nil
	}
	out, err := expand(s, 0)
	if err != nil {
		return Schema{}, err
	}
	b := maxSchemaNodes
	if err = checkSchema(out, 0, &b); err != nil {
		return Schema{}, err
	}
	return out, nil
}

// TransformRouteSchemas walks every schema position, including typed CEL inputs.
func TransformRouteSchemas(route Route, fn func(Schema) (Schema, error)) (Route, error) {
	raw, e := json.Marshal(route)
	if e != nil {
		return Route{}, e
	}
	var out Route
	if e = DecodeDocument(raw, &out); e != nil {
		return Route{}, e
	}
	var visit func(reflect.Value) error
	schemaType := reflect.TypeFor[Schema]()
	visit = func(v reflect.Value) error {
		if !v.IsValid() {
			return nil
		}
		if v.Type() == schemaType {
			s, e := fn(v.Interface().(Schema))
			if e != nil {
				return e
			}
			v.Set(reflect.ValueOf(s))
			return nil
		}
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				return visit(v.Elem())
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Field(i).CanSet() {
					if e := visit(v.Field(i)); e != nil {
						return e
					}
				}
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				c := reflect.New(iter.Value().Type()).Elem()
				c.Set(iter.Value())
				if e := visit(c); e != nil {
					return e
				}
				v.SetMapIndex(iter.Key(), c)
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				if e := visit(v.Index(i)); e != nil {
					return e
				}
			}
		}
		return nil
	}
	if e = visit(reflect.ValueOf(&out).Elem()); e != nil {
		return Route{}, e
	}
	return out, nil
}

func ResolveRouteSchemas(route Route, catalog []SchemaRevision) (Route, error) {
	return TransformRouteSchemas(route, func(s Schema) (Schema, error) { return ResolveSchemas(s, catalog) })
}

func SchemaClosure(routes []Route, catalog []SchemaRevision) ([]SchemaRevision, error) {
	index := map[string]SchemaRevision{}
	for _, r := range catalog {
		index[schemaIdentity(SchemaReference{r.Key, r.Revision})] = r
	}
	used := map[string]bool{}
	var collect func(Schema) error
	collect = func(s Schema) error {
		if s.Reference != nil {
			id := schemaIdentity(*s.Reference)
			if used[id] {
				return nil
			}
			r, ok := index[id]
			if !ok {
				return fmt.Errorf("missing schema revision %s", id)
			}
			used[id] = true
			return collect(r.Definition)
		}
		for _, v := range s.Properties {
			if e := collect(v); e != nil {
				return e
			}
		}
		if s.Items != nil {
			return collect(*s.Items)
		}
		return nil
	}
	for _, route := range routes {
		if _, e := TransformRouteSchemas(route, func(s Schema) (Schema, error) { return s, collect(s) }); e != nil {
			return nil, e
		}
		if _, e := ResolveRouteSchemas(route, catalog); e != nil {
			return nil, e
		}
	}
	out := []SchemaRevision{}
	for id := range used {
		out = append(out, index[id])
	}
	slices.SortFunc(out, func(a, b SchemaRevision) int {
		return strings.Compare(schemaIdentity(SchemaReference{a.Key, a.Revision}), schemaIdentity(SchemaReference{b.Key, b.Revision}))
	})
	return out, nil
}

func RouteSchemaReferences(routes []Route) ([]SchemaReference, error) {
	seen := map[string]SchemaReference{}
	var collect func(Schema)
	collect = func(s Schema) {
		if s.Reference != nil {
			seen[schemaIdentity(*s.Reference)] = *s.Reference
		}
		for _, v := range s.Properties {
			collect(v)
		}
		if s.Items != nil {
			collect(*s.Items)
		}
	}
	for _, r := range routes {
		if _, e := TransformRouteSchemas(r, func(s Schema) (Schema, error) { collect(s); return s, nil }); e != nil {
			return nil, e
		}
	}
	out := []SchemaReference{}
	for _, r := range seen {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b SchemaReference) int { return strings.Compare(schemaIdentity(a), schemaIdentity(b)) })
	return out, nil
}
