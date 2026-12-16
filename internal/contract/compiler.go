package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"runtime/debug"
	"sort"
	"strings"
)

// CompilerDigest binds the declared wire types, checked evaluation limits and
// linked expression engine dependencies. Semantic changes also advance the
// contract interpreter identity.
func CompilerDigest() string {
	types := map[string][]string{}
	var describe func(reflect.Type)
	describe = func(t reflect.Type) {
		if t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			describe(t.Elem())
			return
		}
		if t.Kind() == reflect.Map {
			describe(t.Key())
			describe(t.Elem())
			return
		}
		if t.Kind() != reflect.Struct {
			return
		}
		name := t.PkgPath() + "." + t.Name()
		if _, seen := types[name]; seen {
			return
		}
		types[name] = []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			types[name] = append(types[name], f.Name+"|"+f.Type.String()+"|"+string(f.Tag))
			describe(f.Type)
		}
	}
	for _, t := range []reflect.Type{reflect.TypeFor[Route](), reflect.TypeFor[Upstream](), reflect.TypeFor[RuntimePolicy](), reflect.TypeFor[APIBundle](), reflect.TypeFor[SchemaRevision]()} {
		describe(t)
	}
	dependencies := []string{}
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range build.Deps {
			if dep.Path == "github.com/google/cel-go" || dep.Path == "cel.dev/expr" || dep.Path == "github.com/antlr4-go/antlr/v4" || strings.HasPrefix(dep.Path, "google.golang.org/protobuf") || strings.HasPrefix(dep.Path, "google.golang.org/genproto/") {
				version := dep.Path + "@" + dep.Version
				if dep.Replace != nil {
					version += "=>" + dep.Replace.Path + "@" + dep.Replace.Version
				}
				dependencies = append(dependencies, version)
			}
		}
	}
	sort.Strings(dependencies)
	manifest := struct {
		Interpreter  string
		Dependencies []string
		Types        map[string][]string
		Limits       map[string]uint64
	}{"sonaops-contract-v1-typed-cel-events-governance-idempotency-snapshot-identity-order-pinned-schema-raw-transfer-tasks-bound-identity-family-revision-required-raw-presence-typed-response-errors", dependencies, types, map[string]uint64{
		"request_evaluation_cost": RequestEvaluationCostLimit, "stream_evaluation_cost": StreamEvaluationCostLimit, "request_evaluation_time_ns": uint64(RequestEvaluationTimeLimit), "stream_evaluation_time_ns": uint64(StreamEvaluationTimeLimit),
		"expression_cost": ExpressionCostLimit, "expression_bytes": ExpressionMaxBytes, "expression_timeout_ms": 20, "expression_inputs": 32,
		"schema_depth": maxSchemaDepth, "schema_nodes": maxSchemaNodes, "array_items": maxArrayItems, "value_depth": maxValueDepth, "value_nodes": maxValueNodes,
		"bindings": maxBindings, "source_depth": 3, "concat_parts": 8, "response_error_rules": 64, "event_types": 32,
		"max_event_bytes": 1 << 20, "max_stream_bytes": 1 << 30, "max_stream_duration_ms": 3600000, "max_stream_events": 1000000,
		"max_stream_heartbeat_interval_ms": MaxStreamHeartbeatIntervalMS,
	}}
	data, _ := json.Marshal(manifest)
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
