package server

import "github.com/sonaops/sonaops-connect/internal/contract"

// Only portable route configuration is projected. The input is a detached
// route decoded from storage for this preview.
func reusableAPIDefinition(source contract.Route) (contract.Route, bool) {
	draft := contract.Route{
		GroupID:         source.GroupID,
		ServiceID:       source.ServiceID,
		Path:            "/api/" + initialAPIMajor + "/",
		Method:          source.Method,
		ServiceMethod:   source.ServiceMethod,
		ServicePath:     source.ServicePath,
		RequestMode:     source.RequestMode,
		ResponseMode:    source.ResponseMode,
		PublicRequest:   source.PublicRequest,
		ServiceRequest:  source.ServiceRequest,
		PublicResponse:  source.PublicResponse,
		Outcome:         source.Outcome,
		TimeoutMS:       source.TimeoutMS,
		RatePerMinute:   source.RatePerMinute,
		Governance:      source.Governance,
		TransferPolicy:  source.TransferPolicy,
		StreamPolicy:    source.StreamPolicy,
		WebSocketPolicy: source.WebSocketPolicy,
		CallPolicy:      source.CallPolicy,
	}
	filter := copyDefinitionFilter{omitted: source.Task != nil}
	draft.Bindings = make([]contract.Binding, 0, len(source.Bindings))
	for _, binding := range source.Bindings {
		if portableCopySource(binding.Source) {
			draft.Bindings = append(draft.Bindings, binding)
		} else {
			filter.omitted = true
		}
	}
	filter.request(&draft.PublicRequest)
	filter.request(&draft.ServiceRequest)
	filter.schema(draft.PublicResponse.Schema)
	if mapping := draft.PublicResponse.Mapping; mapping != nil && !filter.projection(mapping) {
		draft.PublicResponse.Mapping = nil
	}
	for name, event := range draft.PublicResponse.Events {
		filter.schema(&event.Schema)
		if !filter.projection(&event.Mapping) {
			event.Mapping = contract.Projection{}
		}
		draft.PublicResponse.Events[name] = event
	}
	if source.Outcome.Success != nil {
		draft.Outcome.Success = &contract.Predicate{}
		filter.omitted = true
	}
	draft.Outcome.Errors = make([]contract.ErrorRule, 0, len(source.Outcome.Errors))
	for _, original := range source.Outcome.Errors {
		draft.Outcome.Errors = append(draft.Outcome.Errors, copyErrorPlaceholder(original))
		filter.omitted = true
	}
	if draft.PublicResponse.Raw != nil && draft.PublicResponse.Raw.Filename != "" {
		draft.PublicResponse.Raw.Filename = ""
		filter.omitted = true
	}
	if policy := draft.WebSocketPolicy; policy != nil {
		filter.message(&policy.ClientToService)
		filter.message(&policy.ServiceToClient)
	}
	if policy := draft.StreamPolicy; policy != nil && policy.TerminalValue != "" {
		policy.TerminalValue = ""
		filter.omitted = true
	}
	if policy := draft.CallPolicy; policy != nil && policy.Idempotency != nil && policy.Idempotency.ResultPath != "" {
		policy.Idempotency.ResultPath = ""
		filter.omitted = true
	}
	return draft, filter.omitted
}

func copyErrorPlaceholder(original contract.ErrorRule) contract.ErrorRule {
	rule := contract.ErrorRule{ServiceStatus: original.ServiceStatus, Status: original.Status}
	if original.Business != nil {
		rule.Business = &contract.Predicate{}
	}
	return rule
}

func portableCopySource(source contract.Source) bool {
	if source.Expression != nil || len(source.Value) > 0 ||
		(source.Conversion != nil && len(source.Conversion.Values) > 0) {
		return false
	}
	switch source.Kind {
	case "public", "context":
		return len(source.Parts) == 0
	case "concat":
		for _, part := range source.Parts {
			if !portableCopySource(part) {
				return false
			}
		}
		return true
	default:
		// Fixed values, credentials and executable expressions require review.
		return false
	}
}

type copyDefinitionFilter struct{ omitted bool }

func (f *copyDefinitionFilter) request(spec *contract.RequestSpec) {
	for _, fields := range []map[string]contract.Parameter{spec.Path, spec.Query, spec.Headers} {
		for name, parameter := range fields {
			f.schema(&parameter.Schema)
			if len(parameter.Default) > 0 {
				parameter.Default = nil
				f.omitted = true
			}
			fields[name] = parameter
		}
	}
	f.schema(spec.Body)
}

func (f *copyDefinitionFilter) schema(schema *contract.Schema) {
	if schema == nil {
		return
	}
	if schema.Reference != nil {
		// A reference may transitively supply values from a Schema that the
		// operator cannot read. Leave this slot incomplete for replacement.
		*schema = contract.Schema{}
		f.omitted = true
		return
	}
	if len(schema.Default) > 0 || len(schema.Enum) > 0 || schema.Description != "" {
		schema.Default, schema.Enum, schema.Description = nil, nil, ""
		f.omitted = true
	}
	for name, property := range schema.Properties {
		f.schema(&property)
		schema.Properties[name] = property
	}
	f.schema(schema.Items)
}

// The loaded catalog contains every transitive dependency. Inspect each
// definition once to identify references whose definitions carry values.
func copySchemaHasValues(schema contract.Schema) bool {
	if len(schema.Default) > 0 || len(schema.Enum) > 0 || schema.Description != "" {
		return true
	}
	for _, child := range schema.Properties {
		if copySchemaHasValues(child) {
			return true
		}
	}
	return schema.Items != nil && copySchemaHasValues(*schema.Items)
}

func (f *copyDefinitionFilter) projection(mapping *contract.Projection) bool {
	if mapping.Expression != nil || mapping.When != nil ||
		(mapping.Conversion != nil && len(mapping.Conversion.Values) > 0) {
		f.omitted = true
		return false
	}
	for name, property := range mapping.Properties {
		if f.projection(&property) {
			mapping.Properties[name] = property
		} else {
			delete(mapping.Properties, name)
		}
	}
	if mapping.Items != nil && !f.projection(mapping.Items) {
		return false
	}
	return true
}

func (f *copyDefinitionFilter) message(message *contract.WebSocketMessage) {
	f.schema(&message.Input)
	f.schema(&message.Output)
	if !f.projection(&message.Mapping) {
		message.Mapping = contract.Projection{}
	}
}
