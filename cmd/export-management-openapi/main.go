package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/sonaops/sonaops-connect/internal/server"
)

// Standard JSON operations consumed by the typed Console transport. The
// browser session uses the same management handlers under /manage/admin.
var consoleOperations = map[string][]string{
	"/apis":                      {"get"},
	"/apis/{id}/copy-preview":    {"get"},
	"/apis/{id}/lifecycle":       {"get", "patch"},
	"/services":                  {"post"},
	"/services/{id}":             {"put"},
	"/services/{id}/test":        {"post"},
	"/versions":                  {"get"},
	"/versions/{id}/performance": {"get"},
	"/change-sets/{id}/publish":  {"post"},
}

func main() {
	payload, err := server.ManagementOpenAPISpec("https://management.example.invalid")
	if err != nil {
		log.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(payload, &document); err != nil {
		log.Fatal(err)
	}
	var paths map[string]map[string]json.RawMessage
	if err := json.Unmarshal(document["paths"], &paths); err != nil {
		log.Fatal(err)
	}
	selected := map[string]map[string]json.RawMessage{}
	for path, methods := range consoleOperations {
		selected[path] = map[string]json.RawMessage{}
		for _, method := range methods {
			operation := paths[path][method]
			if operation == nil {
				log.Fatalf("management OpenAPI lacks %s %s", method, path)
			}
			if err := checkQueryEncoding(operation); err != nil {
				log.Fatalf("%s %s: %v", method, path, err)
			}
			selected[path][method] = operation
		}
	}
	document["paths"], err = json.Marshal(selected)
	if err != nil {
		log.Fatal(err)
	}
	if err := keepReferencedSchemas(document); err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(document); err != nil {
		log.Fatal(err)
	}
}

func checkQueryEncoding(operation json.RawMessage) error {
	var decoded struct {
		Parameters []struct {
			Name    string
			In      string
			Style   string
			Explode *bool
			Schema  struct{ Type string }
		}
	}
	if err := json.Unmarshal(operation, &decoded); err != nil {
		return err
	}
	for _, param := range decoded.Parameters {
		if param.In == "query" && param.Schema.Type == "array" &&
			(param.Style != "form" || param.Explode == nil || *param.Explode) {
			return fmt.Errorf("query array %s requires form encoding with explode=false", param.Name)
		}
	}
	return nil
}

func keepReferencedSchemas(document map[string]json.RawMessage) error {
	var components map[string]json.RawMessage
	if err := json.Unmarshal(document["components"], &components); err != nil {
		return err
	}
	var schemas map[string]json.RawMessage
	if err := json.Unmarshal(components["schemas"], &schemas); err != nil {
		return err
	}
	var paths any
	if err := json.Unmarshal(document["paths"], &paths); err != nil {
		return err
	}
	used := make(map[string]json.RawMessage)
	if err := collectSchemas(paths, schemas, used); err != nil {
		return err
	}
	var err error
	components["schemas"], err = json.Marshal(used)
	if err != nil {
		return err
	}
	document["components"], err = json.Marshal(components)
	return err
}

func collectSchemas(value any, schemas, used map[string]json.RawMessage) error {
	switch value := value.(type) {
	case map[string]any:
		ref, _ := value["$ref"].(string)
		if name, ok := strings.CutPrefix(ref, "#/components/schemas/"); ok {
			if _, seen := used[name]; !seen {
				definition, exists := schemas[name]
				if !exists {
					return fmt.Errorf("unknown OpenAPI schema %q", name)
				}
				used[name] = definition
				var nested any
				if err := json.Unmarshal(definition, &nested); err != nil {
					return err
				}
				if err := collectSchemas(nested, schemas, used); err != nil {
					return err
				}
			}
		}
		for _, field := range value {
			if err := collectSchemas(field, schemas, used); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range value {
			if err := collectSchemas(item, schemas, used); err != nil {
				return err
			}
		}
	}
	return nil
}
