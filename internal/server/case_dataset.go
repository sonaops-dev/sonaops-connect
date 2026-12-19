package server

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

type caseParameters struct {
	Key    string                     `json:"key"`
	Values map[string]json.RawMessage `json:"values"`
}

type caseRowResult struct {
	Key        string   `json:"key"`
	Passed     bool     `json:"passed"`
	Validation string   `json:"validation,omitempty"`
	Mismatches []string `json:"mismatches,omitempty"`
}

// Only whole JSON string values are replaceable. Keys and fragments are never
// interpreted, and inserted values are never evaluated a second time.
func (r caseParameters) expand(template []byte, budget *int) (caseDefinition, error) {
	var result caseDefinition
	invalid := bundleInputError("Each dataset row must bind exactly the template parameters with compatible values")
	if !contract.ResourceKey(r.Key) || len(r.Values) == 0 || len(r.Values) > 64 {
		return result, invalid
	}
	*budget -= len(template)
	if *budget < 0 {
		return result, bundleInputError("Expanded test case exceeds 3 MiB")
	}
	var tree any
	dec := json.NewDecoder(bytes.NewReader(template))
	dec.UseNumber()
	if err := dec.Decode(&tree); err != nil {
		return result, invalid
	}
	used := map[string]bool{}
	var visit func(any) (any, error)
	visit = func(item any) (any, error) {
		switch v := item.(type) {
		case string:
			if strings.HasPrefix(v, "{{") && strings.HasSuffix(v, "}}") {
				key := strings.TrimSuffix(strings.TrimPrefix(v, "{{"), "}}")
				val, ok := r.Values[key]
				if !ok || !contract.ResourceKey(key) {
					return nil, invalid
				}
				*budget -= len(val)
				if *budget < 0 {
					return nil, bundleInputError("Expanded test case exceeds 3 MiB")
				}
				used[key] = true
				return val, nil
			}
		case []any:
			for i, value := range v {
				expanded, err := visit(value)
				if err != nil {
					return nil, err
				}
				v[i] = expanded
			}
		case map[string]any:
			for key, value := range v {
				expanded, err := visit(value)
				if err != nil {
					return nil, err
				}
				v[key] = expanded
			}
		}
		return item, nil
	}
	if _, err := visit(tree); err != nil {
		return result, err
	}
	raw, err := json.Marshal(tree)
	if len(used) != len(r.Values) || err != nil || contract.DecodeDocument(raw, &result) != nil {
		return result, invalid
	}
	return result, nil
}

func (d caseDefinition) samples(api, key string) ([]candidateSample, error) {
	if d.Dataset == nil {
		item, err := d.sample(api, key)
		return []candidateSample{item}, err
	}
	rows := d.Dataset
	if len(rows) == 0 || len(rows) > 20 {
		return nil, bundleInputError("Use 1 to 20 dataset rows")
	}
	d.Dataset = nil
	template, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	budget := 3 << 20
	seen := map[string]bool{}
	out := make([]candidateSample, 0, len(rows))
	for _, row := range rows {
		if seen[row.Key] {
			return nil, bundleInputError("Duplicate dataset row key")
		}
		seen[row.Key] = true
		expanded, err := row.expand(template, &budget)
		if err != nil {
			return nil, err
		}
		in, err := expanded.sample(api, key)
		if err != nil {
			return nil, err
		}
		in.datasetKey = row.Key
		out = append(out, in)
	}
	return out, nil
}

func (d caseDefinition) candidate(api, key string) (candidateSample, error) {
	rows, err := d.samples(api, key)
	if err != nil {
		return candidateSample{}, err
	}
	first := rows[0]
	if d.Dataset != nil {
		first.dataset = rows
		first.datasetDigest, err = configDigest(d)
	}
	return first, err
}

func (in candidateSample) inputDigest() (string, error) {
	return configDigest(struct {
		Sample   candidateSample `json:"sample"`
		Dataset  string          `json:"dataset"`
		Revision string          `json:"revision"`
	}{in, in.datasetDigest, in.revision})
}

func assessSample(route contract.Route, in candidateSample) candidateTestResult {
	out := candidateTestResult{}
	result, runErr := executeCandidateSample(route, in)
	out.Actual = result
	out.Passed = runErr == nil
	if runErr != nil {
		out.Validation = runErr.Error()
		if result != nil && in.ExpectedUpstream != nil && result.Validation == nil {
			out.Mismatches = mismatchPaths("/upstream", in.ExpectedUpstream, result.Upstream)
			if len(out.Mismatches) == 0 && result.Response.Status != 0 {
				out.Mismatches = mismatchPaths("/response", in.Expected, result.Response)
			}
		}
	}
	return out
}

func assessCase(route contract.Route, in candidateSample) candidateTestResult {
	if in.dataset == nil {
		return assessSample(route, in)
	}
	out := candidateTestResult{Passed: true}
	for _, row := range in.dataset {
		r := assessSample(route, row)
		out.Rows = append(out.Rows, caseRowResult{row.datasetKey, r.Passed, r.Validation, r.Mismatches})
		if r.Passed {
			continue
		}
		if out.Passed {
			out.Validation = r.Validation
		}
		out.Passed = false
		prefix := "/dataset/" + row.datasetKey
		if len(r.Mismatches) == 0 {
			out.Mismatches = append(out.Mismatches, prefix)
		}
		for _, path := range r.Mismatches {
			out.Mismatches = append(out.Mismatches, prefix+path)
		}
	}
	return out
}
