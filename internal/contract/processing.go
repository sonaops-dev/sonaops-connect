package contract

import (
	"encoding/json"
	"errors"
	"maps"
	"unicode/utf8"
)

func (r Route) directResponse() bool {
	return r.PublicResponse.Format == "json" && (r.ResponseMode == "passthrough" || r.ResponseMode == "validate")
}

func ValidProcessingMode(mode string) bool {
	return mode == "transform" || mode == "passthrough" || mode == "validate"
}

func (r Route) checkModes() error {
	req, resp := r.PublicRequest, r.PublicResponse
	switch r.RequestMode {
	case "passthrough":
		if req.Body != nil {
			return errors.New("passthrough request cannot declare a body schema")
		}
	case "validate":
		if req.Format != "json" || req.Body == nil {
			return errors.New("validate request needs a JSON body schema")
		}
	case "transform":
		if req.Format == "raw" {
			return errors.New("raw requests require passthrough")
		}
	default:
		return errors.New("request_mode must be passthrough, validate or transform")
	}
	switch r.ResponseMode {
	case "passthrough":
		if !r.directResponse() && resp.Format != "raw" {
			return errors.New("passthrough response requires JSON or raw format")
		}
	case "validate":
		if !r.directResponse() || resp.Schema == nil {
			return errors.New("validate response needs a JSON schema")
		}
	case "transform":
		if resp.Format == "raw" {
			return errors.New("raw responses require passthrough")
		}
	default:
		return errors.New("response_mode must be passthrough, validate or transform")
	}
	if !r.directResponse() && len(r.Outcome.ErrorStatuses) != 0 {
		return errors.New("error_statuses require a direct JSON response")
	}
	if r.directResponse() && (req.Format == "raw" || r.Task != nil || r.InboundWebhook != nil || r.WebSocketPolicy != nil || r.StreamPolicy != nil) {
		return errors.New("direct JSON responses require an ordinary HTTP operation")
	}
	if req.Format == "json" && r.RequestMode != "transform" && (r.Task != nil || r.InboundWebhook != nil || resp.Format != "json" || r.CallPolicy != nil && r.CallPolicy.Idempotency != nil) {
		return errors.New("direct JSON requests require a single JSON operation without task, webhook or body digest")
	}
	return nil
}

// Direct requests share one parameter contract. Generate the internal bindings
// on a local copy so snapshot contents and evidence remain unchanged.
func (r *Route) inheritParameters() error {
	up := r.UpstreamRequest
	if up.Format != r.PublicRequest.Format || up.Body != nil || up.BodyRequired || len(up.Path)+len(up.Query)+len(up.Headers)+len(r.Bindings) != 0 {
		return errors.New("direct requests require only the same upstream request format and no bindings")
	}
	r.Bindings = nil
	r.UpstreamRequest.Path = maps.Clone(r.PublicRequest.Path)
	r.UpstreamRequest.Query = maps.Clone(r.PublicRequest.Query)
	r.UpstreamRequest.Headers = maps.Clone(r.PublicRequest.Headers)
	for location, params := range wireParameters(r.UpstreamRequest) {
		for key, param := range params {
			param.Default = nil
			params[key] = param
			ref := location + "." + key
			r.Bindings = append(r.Bindings, Binding{Target: ref, Source: Source{Kind: "public", Ref: ref}})
		}
	}
	return nil
}

func (p *Plan) DirectRequest() bool  { return p.request.direct }
func (p *Plan) DirectResponse() bool { return p.response.direct }

func (p requestPlan) checkDirectInput(in RequestValues) error {
	if !in.HasBody {
		if p.public.BodyRequired || len(in.JSONBytes) > 0 {
			return &ValidationError{"body", "required request body is missing"}
		}
		return nil
	}
	if err := checkDirectJSON(p.public.Body, in.JSONBytes, in.Body); err != nil {
		return &ValidationError{"body", err.Error()}
	}
	return nil
}

func checkDirectJSON(schema *Schema, raw []byte, value any) error {
	if raw != nil {
		if len(raw) > 1<<20 || !utf8.Valid(raw) || !json.Valid(raw) {
			return errors.New("invalid JSON body")
		}
		if schema != nil {
			decoded, err := DecodeJSON(raw)
			if err != nil {
				return err
			}
			value = decoded
		}
	}
	if schema != nil {
		return validateValue(*schema, value)
	}
	return nil
}

func (r Route) compileDirectResponse() (responsePlan, error) {
	spec, outcome := r.PublicResponse, r.Outcome
	p := responsePlan{direct: true, schema: spec.Schema, success: map[int]bool{}, business: map[int]bool{}}
	if spec.Mode != "single" || spec.Mapping != nil || len(spec.Events) > 0 || (r.ResponseMode == "passthrough" && spec.Schema != nil) || len(outcome.Errors) > 0 || outcome.Success != nil {
		return p, errors.New("direct JSON responses cannot map or filter the upstream body")
	}
	if len(outcome.SuccessStatuses) == 0 || len(outcome.SuccessStatuses) > 16 || len(outcome.ErrorStatuses) > 64 || spec.Status != outcome.SuccessStatuses[0] {
		return p, errors.New("declare 1 to 16 success statuses starting with public_response.status and up to 64 error statuses")
	}
	for _, status := range outcome.SuccessStatuses {
		if status < 200 || status > 299 || status == 206 || p.success[status] {
			return p, errors.New("invalid or repeated direct success status")
		}
		p.success[status] = true
	}
	for _, status := range outcome.ErrorStatuses {
		if status < 400 || status > 599 || p.business[status] {
			return p, errors.New("invalid or repeated direct error status")
		}
		p.business[status] = true
	}
	if spec.Schema != nil {
		budget := maxSchemaNodes
		if err := checkSchema(*spec.Schema, 0, &budget); err != nil {
			return p, err
		}
		if err := checkBodyDefaults(*spec.Schema, false, true); err != nil {
			return p, err
		}
	}
	return p, nil
}

func (p *Plan) directResult(status int, body any, present bool) Result {
	if status >= 400 && !p.response.business[status] {
		return responseFailure(nil)
	}
	if !p.DirectResponse() || !(p.response.success[status] || p.response.business[status]) || present != p.NeedsResponseBody(status) {
		return responseFailure(ErrInvalidUpstreamResponse)
	}
	if present && p.ValidatePublicData(body) != nil {
		return responseFailure(ErrInvalidUpstreamResponse)
	}
	return p.directSuccess(status, body, nil)
}

func (p *Plan) directSuccess(status int, body any, raw []byte) Result {
	code := "OK"
	if p.response.business[status] {
		code = "UPSTREAM_BUSINESS_ERROR"
	}
	return Result{Status: status, Code: code, Data: body, JSONBytes: raw, Direct: true}
}

// RespondJSON retains the exact input bytes for a declared business response.
func (p *Plan) RespondJSON(status int, raw []byte) Result {
	if status >= 400 && !p.response.business[status] {
		return responseFailure(nil)
	}
	if !p.DirectResponse() || !(p.response.success[status] || p.response.business[status]) || (len(raw) > 0) != p.NeedsResponseBody(status) {
		return responseFailure(ErrInvalidUpstreamResponse)
	}
	if len(raw) > 0 && checkDirectJSON(p.response.schema, raw, nil) != nil {
		return responseFailure(ErrInvalidUpstreamResponse)
	}
	return p.directSuccess(status, nil, raw)
}
