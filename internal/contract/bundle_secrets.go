package contract

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

func validatePortableLiterals(def APIDefinition) error {
	for _, binding := range def.Bindings {
		if sourceHasCredentialLiteral(binding.Source, credentialField(binding.Target)) {
			return fmt.Errorf("credential literal in binding %q", binding.Target)
		}
	}
	if requestHasCredentialLiteral(def.PublicRequest) || requestHasCredentialLiteral(def.UpstreamRequest) {
		return fmt.Errorf("credential literal in request schema")
	}
	if def.PublicResponse.Schema != nil && schemaHasCredentialLiteral(*def.PublicResponse.Schema, false) {
		return fmt.Errorf("credential literal in response schema")
	}
	for _, event := range def.PublicResponse.Events {
		if schemaHasCredentialLiteral(event.Schema, false) {
			return fmt.Errorf("credential literal in event schema")
		}
	}
	return nil
}

func requestHasCredentialLiteral(spec RequestSpec) bool {
	for _, fields := range []map[string]Parameter{spec.Path, spec.Query, spec.Headers} {
		for name, field := range fields {
			sensitive := credentialField(name)
			if credentialLiteral(field.Default, sensitive) || schemaHasCredentialLiteral(field.Schema, sensitive) {
				return true
			}
		}
	}
	return spec.Body != nil && schemaHasCredentialLiteral(*spec.Body, false)
}

func schemaHasCredentialLiteral(schema Schema, sensitive bool) bool {
	if credentialLiteral(schema.Default, sensitive) {
		return true
	}
	for _, value := range schema.Enum {
		if credentialLiteral(value, sensitive) {
			return true
		}
	}
	for name, property := range schema.Properties {
		if schemaHasCredentialLiteral(property, sensitive || credentialField(name)) {
			return true
		}
	}
	return schema.Items != nil && schemaHasCredentialLiteral(*schema.Items, sensitive)
}

func sourceHasCredentialLiteral(source Source, sensitive bool) bool {
	if credentialLiteral(source.Value, sensitive) {
		return true
	}
	if source.Conversion != nil {
		for _, value := range source.Conversion.Values {
			if credentialLiteral(value, sensitive) {
				return true
			}
		}
	}
	for _, part := range source.Parts {
		if sourceHasCredentialLiteral(part, sensitive) {
			return true
		}
	}
	return false
}

// Credential names and a small set of self-identifying values detect literal
// credentials in typed settings, while keeping ordinary literal API values.
func credentialField(path string) bool {
	for _, part := range strings.Split(path, ".") {
		name := strings.TrimPrefix(strings.ToLower(part), "x-api-param-")
		name = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, name)
		switch name {
		case "apikey", "authorization", "proxyauthorization", "clientsecret", "credential", "credentials",
			"password", "passwd", "passphrase", "privatekey", "refreshtoken", "accesstoken", "idtoken", "token", "secret":
			return true
		}
	}
	return false
}

func credentialLiteral(raw json.RawMessage, sensitive bool) bool {
	if len(raw) == 0 {
		return false
	}
	value, err := DecodeJSON(raw)
	return err == nil && containsCredentialLiteral(value, sensitive)
}

func containsCredentialLiteral(value any, sensitive bool) bool {
	switch value := value.(type) {
	case string:
		trimmed := strings.TrimSpace(value)
		if sensitive && trimmed != "" {
			return true
		}
		return strings.HasPrefix(strings.ToLower(trimmed), "bearer ") ||
			(strings.HasPrefix(trimmed, "-----BEGIN ") && strings.Contains(trimmed, "PRIVATE KEY-----"))
	case map[string]any:
		for name, item := range value {
			if containsCredentialLiteral(item, sensitive || credentialField(name)) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if containsCredentialLiteral(item, sensitive) {
				return true
			}
		}
	case json.Number:
		return sensitive
	}
	return false
}

// SafeTestLiteral rejects credentials before a synthetic case is persisted.
func SafeTestLiteral(raw []byte) bool {
	value, err := DecodeJSON(raw)
	return err == nil && safeSampleValue(value, false)
}

func safeSampleValue(v any, sensitive bool) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if !safeSampleValue(child, sensitive || credentialField(k) || strings.EqualFold(k, "cookie") || strings.EqualFold(k, "set-cookie")) {
				return false
			}
		}
	case []any:
		for _, child := range x {
			if !safeSampleValue(child, sensitive) {
				return false
			}
		}
	case string:
		if x == "[credential]" {
			return true
		}
		trimmed := strings.TrimSpace(x)
		return !containsCredentialLiteral(x, sensitive) && !strings.HasPrefix(trimmed, "whsec_") && !strings.HasPrefix(strings.ToLower(trimmed), "basic ") && !(strings.HasPrefix(trimmed, "eyJ") && strings.Count(trimmed, ".") == 2)
	default:
		return !containsCredentialLiteral(x, sensitive)
	}
	return true
}
