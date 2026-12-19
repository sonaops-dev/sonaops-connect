package server

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// mismatchPaths returns bounded JSON pointers, never the differing values.
func mismatchPaths(root string, expected, actual any) []string {
	decode := func(value any) (any, error) {
		data, err := contract.CanonicalConfigJSON(value)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var v any
		err = dec.Decode(&v)
		return v, err
	}
	want, err := decode(expected)
	if err != nil {
		return []string{root}
	}
	got, err := decode(actual)
	if err != nil {
		return []string{root}
	}
	paths := []string{}
	var visit func(string, any, any)
	visit = func(path string, a, b any) {
		if len(paths) >= 32 {
			return
		}
		switch x := a.(type) {
		case map[string]any:
			if y, ok := b.(map[string]any); ok {
				keys := maps.Clone(x)
				maps.Copy(keys, y)
				for _, k := range slices.Sorted(maps.Keys(keys)) {
					if len(paths) >= 32 {
						break
					}
					part := strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
					child := path + "/" + part
					if len(child) > 512 {
						paths = append(paths, path)
						return
					}
					left, l := x[k]
					right, r := y[k]
					if !l || !r {
						paths = append(paths, child)
						continue
					}
					visit(child, left, right)
				}
				return
			}
		case []any:
			if y, ok := b.([]any); ok {
				for i := range min(len(x), len(y)) {
					if len(paths) >= 32 {
						return
					}
					visit(path+"/"+strconv.Itoa(i), x[i], y[i])
				}
				if len(x) == len(y) || len(paths) >= 32 {
					return
				}
			}
		default:
			if x == b {
				return
			}
		}
		paths = append(paths, path)
	}
	visit(root, want, got)
	return paths
}
