package server

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type routeChange struct {
	Compatibility        *contract.PublicComparison `json:"compatibility,omitempty"`
	AffectedDevelopers   int                        `json:"affected_developers,omitempty"`
	AffectedApplications int                        `json:"affected_applications,omitempty"`
	Warnings             []string                   `json:"warnings,omitempty"`
	ID                   string                     `json:"id"`
	Name                 string                     `json:"name"`
	Method               string                     `json:"method"`
	Path                 string                     `json:"path"`
	Fields               []string                   `json:"fields,omitempty"`
	ExposedFields        []string                   `json:"exposed_fields,omitempty"`
}

type releaseComparison struct {
	ActiveVersion             int64         `json:"active_version"`
	VersionID                 int64         `json:"version_id,omitempty"`
	Added                     []routeChange `json:"added"`
	Changed                   []routeChange `json:"changed"`
	Removed                   []routeChange `json:"removed"`
	ValidationError           string        `json:"validation_error,omitempty"`
	CompatibilityRulesVersion int           `json:"compatibility_rules_version"`
}

func (s *service) versionDiff(w http.ResponseWriter, r *http.Request) {
	versionID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || versionID < 1 {
		platform.Problem(w, 404, "Release not found")
		return
	}
	s.releaseDiff(w, r, versionID)
}

func (s *service) releaseDiff(w http.ResponseWriter, r *http.Request, candidate int64) {
	result, err := s.compareReleases(r.Context(), candidate)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, result)
}

func (s *service) compareReleases(ctx context.Context, candidate int64) (releaseComparison, error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return releaseComparison{}, err
	}
	defer tx.Rollback(ctx)
	var currentID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&currentID); err != nil {
		return releaseComparison{}, err
	}
	current, err := loadRelease(ctx, tx, currentID)
	if err != nil {
		return releaseComparison{}, err
	}
	desired, err := loadHistoricalAPIState(ctx, tx, candidate, current)
	if err != nil {
		return releaseComparison{}, err
	}
	result, err := diffRoutes(current.Routes, desired.Routes)
	if err != nil {
		return releaseComparison{}, err
	}

	result.ActiveVersion, result.VersionID = currentID, candidate
	if err := s.validateHistoricalAPIState(ctx, tx, current, desired, result); err != nil {
		result.ValidationError = err.Error()
	}
	result.Added, err = filterResourceRows(ctx, s, "releases:read", "api", result.Added, func(item routeChange) string { return item.ID })
	if err != nil {
		return result, err
	}
	result.Changed, err = filterResourceRows(ctx, s, "releases:read", "api", result.Changed, func(item routeChange) string { return item.ID })
	if err != nil {
		return result, err
	}
	result.Removed, err = filterResourceRows(ctx, s, "releases:read", "api", result.Removed, func(item routeChange) string { return item.ID })
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

func diffRoutes(current, desired []contract.Route) (releaseComparison, error) {
	rawFields := map[string][]string{}
	before := map[string]contract.Route{}
	for _, r := range current {
		before[r.ID] = r
	}
	for _, r := range desired {
		if prior, ok := before[r.ID]; ok {
			fields, e := changedRouteFields(prior, r)
			if e != nil {
				return releaseComparison{}, e
			}
			rawFields[r.ID] = fields
		}
	}
	var err error
	current, err = expandedSchemaRoutes(current)
	if err != nil {
		return releaseComparison{}, err
	}
	desired, err = expandedSchemaRoutes(desired)
	if err != nil {
		return releaseComparison{}, err
	}
	out := releaseComparison{Added: []routeChange{}, Changed: []routeChange{}, Removed: []routeChange{}, CompatibilityRulesVersion: contract.PublicCompatibilityRulesVersion}
	remaining := make(map[string]contract.Route, len(current))
	for _, route := range current {
		remaining[route.ID] = route
	}
	for _, route := range desired {
		summary := routeChange{ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path, Warnings: rawExposureWarnings(route)}
		previous, ok := remaining[route.ID]
		if !ok {
			summary.ExposedFields = newlyExposedFields(nil, route.PublicResponse.Schema)
			out.Added = append(out.Added, summary)
			continue
		}
		delete(remaining, route.ID)
		fields, err := changedRouteFields(previous, route)
		if err != nil {
			return releaseComparison{}, err
		}
		for _, f := range rawFields[route.ID] {
			if !slices.Contains(fields, f) {
				fields = append(fields, f)
			}
		}
		if len(fields) != 0 {
			summary.Fields = fields
			oldPublic, err := previous.PublicAPI()
			if err != nil {
				return releaseComparison{}, err
			}
			newPublic, err := route.PublicAPI()
			if err != nil {
				return releaseComparison{}, err
			}
			compatibility := contract.ComparePublic(oldPublic, newPublic)
			summary.Compatibility = &compatibility
			summary.ExposedFields = newlyExposedFields(previous.PublicResponse.Schema, route.PublicResponse.Schema)
			out.Changed = append(out.Changed, summary)
		}
	}
	for _, route := range remaining {
		out.Removed = append(out.Removed, routeChange{ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path})
	}
	sortChanges := func(items []routeChange) {
		slices.SortFunc(items, func(a, b routeChange) int {
			return strings.Compare(a.Path+"\x00"+a.Method+"\x00"+a.ID, b.Path+"\x00"+b.Method+"\x00"+b.ID)
		})
	}
	sortChanges(out.Added)
	sortChanges(out.Changed)
	sortChanges(out.Removed)
	return out, nil
}

func checkPublicChanges(comparison releaseComparison) error {
	for _, change := range comparison.Changed {
		for _, finding := range change.Compatibility.Changes {
			switch finding.Classification {
			case contract.PublicBreaking, contract.PublicUnknown:
				return releaseFault{change.Method + " " + change.Path + " " + finding.Path + ": " + finding.Reason + ". Publish under an independent consumer API version."}
			}
		}
	}
	return nil
}

func changedRouteFields(previous, desired contract.Route) ([]string, error) {
	asFields := func(route contract.Route) (map[string]json.RawMessage, error) {
		payload, err := contract.CanonicalConfigJSON(route)
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		err = json.Unmarshal(payload, &fields)
		return fields, err
	}
	before, err := asFields(previous)
	if err != nil {
		return nil, err
	}
	after, err := asFields(desired)
	if err != nil {
		return nil, err
	}
	changes := map[string]bool{}
	for key, value := range before {
		if !bytes.Equal(value, after[key]) {
			changes[key] = true
		}
	}
	for key, value := range after {
		if !bytes.Equal(value, before[key]) {
			changes[key] = true
		}
	}
	return slices.Sorted(maps.Keys(changes)), nil
}

func newlyExposedFields(previous, desired *contract.Schema) []string {
	before := map[string]struct{}{}
	after := map[string]struct{}{}
	collectResponseFields(previous, "data", before)
	collectResponseFields(desired, "data", after)
	for path := range before {
		delete(after, path)
	}
	return slices.Sorted(maps.Keys(after))
}

func collectResponseFields(schema *contract.Schema, path string, names map[string]struct{}) {
	if schema == nil {
		return
	}
	switch {
	case schema.Type == "object" && len(schema.Properties) != 0:
		for name, property := range schema.Properties {
			collectResponseFields(&property, path+"."+name, names)
		}
	case schema.Type == "array" && schema.Items != nil:
		collectResponseFields(schema.Items, path+"[]", names)
	default:
		names[path] = struct{}{}
	}
}

func rawExposureWarnings(route contract.Route) []string {
	warnings := []string{}
	if route.ResponseMode != "transform" && route.PublicResponse.Format == "json" {
		warnings = append(warnings, "The complete service JSON body is public for every allowed success and error status. No fields are removed.")
	}
	if route.PublicRequest.Raw != nil {
		warnings = append(warnings, "Raw request bytes bypass field filtering; verify service parsing and business validation.")
	}
	if route.PublicResponse.Raw != nil {
		warnings = append(warnings, "Raw response bytes bypass the public field whitelist; approve the entire service response boundary.")
	}
	return warnings
}
