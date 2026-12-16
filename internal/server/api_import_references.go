package server

import (
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

var importPointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func escapeImportPointer(segment string) string {
	return importPointerEscaper.Replace(segment)
}

func validateOpenAPIInput(document string) error {
	if len(document) > 512<<10 {
		return errors.New("Import file must be 512 KiB or smaller")
	}
	decoder := yaml.NewDecoder(strings.NewReader(document))
	var root, next yaml.Node
	if err := decoder.Decode(&root); err != nil || len(root.Content) != 1 || decoder.Decode(&next) != io.EOF {
		return errors.New("Supply one valid OpenAPI document")
	}
	pointers := map[string]*yaml.Node{}
	references := map[*yaml.Node]string{}
	var collect func(*yaml.Node, string, int) error
	collect = func(node *yaml.Node, pointer string, depth int) error {
		if depth > 48 || len(pointers) >= 25000 {
			return errors.New("OpenAPI document exceeds its structural limit")
		}
		if node.Kind == yaml.AliasNode {
			return errors.New("OpenAPI YAML aliases are unsupported")
		}
		pointers[pointer] = node
		switch node.Kind {
		case yaml.MappingNode:
			keys := map[string]bool{}
			for i := 0; i < len(node.Content); i += 2 {
				key, value := node.Content[i], node.Content[i+1]
				if key.Kind != yaml.ScalarNode || keys[key.Value] || key.Value == "<<" {
					return errors.New("OpenAPI requires scalar unique mapping keys")
				}
				keys[key.Value] = true
				if key.Value == "$dynamicRef" || key.Value == "$recursiveRef" {
					return errors.New("OpenAPI dynamic and recursive references are unsupported")
				}
				if key.Value == "$ref" {
					decoded, err := url.PathUnescape(value.Value)
					if err != nil || value.Kind != yaml.ScalarNode || !strings.HasPrefix(decoded, "#/") || !strings.HasPrefix(value.Value, "#/") {
						return errors.New("Use local OpenAPI references only")
					}
					references[node] = decoded
				}
				if err := collect(value, pointer+"/"+escapeImportPointer(key.Value), depth+1); err != nil {
					return err
				}
			}
		case yaml.SequenceNode:
			for i, child := range node.Content {
				if err := collect(child, pointer+"/"+strconv.Itoa(i), depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := collect(root.Content[0], "#", 0); err != nil {
		return err
	}
	active := map[*yaml.Node]bool{}
	remaining := 80000
	var expand func(*yaml.Node, int) error
	expand = func(node *yaml.Node, depth int) error {
		if node == nil || active[node] || depth > 64 || remaining == 0 {
			return errors.New("OpenAPI contains unresolved, recursive or excessively expanded references")
		}
		remaining--
		active[node] = true
		defer delete(active, node)
		if target, ok := references[node]; ok {
			if err := expand(pointers[target], depth+1); err != nil {
				return err
			}
		}
		for _, child := range node.Content {
			if err := expand(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return expand(root.Content[0], 0)
}
