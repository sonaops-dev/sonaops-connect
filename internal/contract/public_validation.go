package contract

import (
	"encoding/json"
	"errors"
)

// ValidatePublicData checks the final value after all output processing,
// including credential redaction. It never evaluates mappings a second time.
func (p *Plan) ValidatePublicData(value any) error {
	if p == nil || p.IsStream() {
		return errors.New("single public data requires a JSON response plan")
	}
	if p.DirectResponse() {
		if p.response.schema == nil {
			return nil
		}
		return validateValue(*p.response.schema, value)
	}
	if p.response.projection == nil {
		if value != nil {
			return errors.New("public response must have null data")
		}
		return nil
	}
	if !withinJSONSize(value) {
		return errors.New("public data exceeds JSON size budget")
	}
	return validateValue(p.response.projection.schema, value)
}

// ValidatePublicEvent checks a named public event after final processing. It
// uses the public schema, independently of the upstream event name or mapping.
func (p *Plan) ValidatePublicEvent(name string, value any) error {
	if p == nil || p.events == nil {
		return errors.New("public event requires an event response plan")
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > p.events.policy.MaxEventBytes {
		return errors.New("public event exceeds size budget")
	}
	if name == p.events.policy.ErrorEvent {
		return validateValue(StreamErrorSchema(), value)
	}
	for _, output := range p.events.outputs {
		if output.name == name {
			return validateValue(output.projection.schema, value)
		}
	}
	return errors.New("undeclared public event")
}
