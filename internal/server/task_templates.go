package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type taskTemplateInput struct {
	Name            string   `json:"name"`
	Key             string   `json:"key"`
	GroupID         string   `json:"group_id"`
	ServiceID       string   `json:"service_id"`
	PublicBasePath  string   `json:"public_base_path" jsonschema:"Business base path without a leading slash or API version"`
	ServiceBasePath string   `json:"service_base_path"`
	RecoverByKey    bool     `json:"recover_by_key"`
	IncludeCancel   bool     `json:"include_cancel"`
	IncludeEvents   bool     `json:"include_events"`
	ResultMode      string   `json:"result_mode"`
	ResultFormat    string   `json:"result_format,omitempty"`
	StatusRetention int      `json:"status_retention_seconds"`
	ResultRetention int      `json:"result_retention_seconds,omitempty"`
	KeyRetention    int      `json:"key_retention_seconds"`
	FileInput       string   `json:"file_input,omitempty"`
	RequestMedia    []string `json:"request_media_types,omitempty"`
	MaxUploadBytes  int64    `json:"max_upload_bytes,omitempty"`
}
type taskTemplatePlan struct {
	serviceConfigID string
	Input           taskTemplateInput `json:"input"`
	Revision        string            `json:"revision"`
	APIs            []apiDraftForm    `json:"apis"`
}
type taskTemplateApply struct {
	Input    taskTemplateInput `json:"input"`
	Revision string            `json:"revision"`
}

func taskRepresentation() contract.Schema {
	states := []json.RawMessage{}
	for _, state := range contract.TaskStates {
		states = append(states, json.RawMessage(`"`+state+`"`))
	}
	return contract.Schema{
		Type:     "object",
		Required: []string{"task_id", "state"},
		Properties: map[string]contract.Schema{
			"task_id":  {Type: "string"},
			"state":    {Type: "string", Enum: states},
			"progress": {Type: "integer", Minimum: taskNumber("0"), Maximum: taskNumber("100")},
		},
	}
}

func taskProjection(schema contract.Schema) *contract.Projection {
	p := &contract.Projection{From: "$", Properties: map[string]contract.Projection{}}
	for name := range schema.Properties {
		p.Properties[name] = contract.Projection{From: name}
	}
	return p
}

func buildTaskTemplate(in taskTemplateInput) ([]apiDraftForm, error) {
	if !contract.ResourceKey(in.Key) || len(in.Key) > 65 ||
		strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 ||
		!platform.IsUUID(in.GroupID) || !platform.IsUUID(in.ServiceID) ||
		(in.ResultMode != "none" && in.ResultMode != "inline" && in.ResultMode != "resource") ||
		(in.ResultMode == "resource" && in.ResultFormat != "json" && in.ResultFormat != "raw") ||
		(in.ResultMode != "resource" && in.ResultFormat != "") {
		return nil, errors.New("invalid task template settings")
	}
	publicBase, err := contract.BuildBusinessAPIPath(initialAPIMajor, in.PublicBasePath)
	if err != nil || strings.ContainsAny(publicBase, "{}") {
		return nil, errors.New("task public base must be a literal business path without a leading slash or version")
	}
	if !strings.HasPrefix(in.ServiceBasePath, "/") || strings.ContainsAny(in.ServiceBasePath, "{}?#%") || strings.HasSuffix(in.ServiceBasePath, "/") {
		return nil, errors.New("service task base must be a literal path without trailing slash")
	}
	rawInput := &contract.RawBodySpec{MediaTypes: in.RequestMedia, MaxBytes: in.MaxUploadBytes}
	if in.FileInput == contract.TaskFileRaw {
		if err := rawInput.Validate(true); err != nil {
			return nil, err
		}
	} else if len(in.RequestMedia) > 0 || in.MaxUploadBytes != 0 {
		return nil, errors.New("upload media and byte limit require an atomic Raw task")
	}
	representation := taskRepresentation()
	roles := []string{"submit", "status"}
	if in.RecoverByKey {
		roles = append(roles, "lookup")
	}
	if in.IncludeCancel {
		roles = append(roles, "cancel")
	}
	if in.ResultMode == "resource" {
		roles = append(roles, "result")
	}
	if in.IncludeEvents {
		roles = append(roles, "events")
	}
	out := []apiDraftForm{}
	for _, role := range roles {
		method, path := contract.TaskPath(publicBase, role)
		_, upPath := contract.TaskPath(in.ServiceBasePath, role)
		r := contract.Route{
			Name:          in.Name + " · " + role,
			GroupID:       in.GroupID,
			ServiceID:     in.ServiceID,
			Method:        method,
			Path:          path,
			ServiceMethod: method,
			ServicePath:   upPath,
			Task: &contract.TaskOperation{
				Family: in.Key, Version: initialAPIMajor, Role: role, BasePath: publicBase,
				RetryAfterSeconds: 2, ResultMode: in.ResultMode,
				FileInput:              in.FileInput,
				StatusRetentionSeconds: in.StatusRetention, ResultRetentionSeconds: in.ResultRetention,
			},
			Description: "Durable task owned by the service. Validate trusted developer/application ownership for every task, key and event. Disconnecting does not cancel the task.",
			RequestMode: "transform", ResponseMode: "transform",
			PublicRequest:  contract.RequestSpec{Format: "none"},
			ServiceRequest: contract.RequestSpec{Format: "none"},
			Bindings:       []contract.Binding{},
			PublicResponse: contract.ResponseSpec{Mode: "single", Format: "json", Status: 200, Schema: &representation, Mapping: taskProjection(representation)},
			Outcome: contract.Outcome{SuccessStatuses: []int{200}, Errors: []contract.ErrorRule{
				{ServiceStatus: 403, Status: 403, Code: "TASK_ACCESS_DENIED", Message: "Task access denied"},
				{ServiceStatus: 404, Status: 404, Code: "TASK_NOT_FOUND", Message: "Task not found"},
				{ServiceStatus: 409, Status: 409, Code: "TASK_CONFLICT", Message: "Task operation conflicts with its current state or idempotency key"},
				{ServiceStatus: 410, Status: 410, Code: "TASK_EXPIRED", Message: "Task or result expired"},
			}},
		}
		if role == "submit" {
			if in.FileInput == contract.TaskFileRaw {
				r.RequestMode = "passthrough"
				r.PublicRequest = contract.RequestSpec{Format: "raw", Raw: rawInput, BodyRequired: true}
				r.TransferPolicy = defaultTransferPolicy()
			} else {
				fields := []string{"input"}
				if in.FileInput == contract.TaskFileReference {
					fields = []string{"file_id", "content_sha256"}
				}
				body := contract.Schema{Type: "object", Required: fields, Properties: map[string]contract.Schema{}}
				for _, field := range fields {
					body.Properties[field] = contract.Schema{Type: "string"}
					r.Bindings = append(r.Bindings, contract.Binding{Target: "body." + field, Source: contract.Source{Kind: "public", Ref: "body." + field}})
				}
				r.PublicRequest = contract.RequestSpec{Format: "json", Body: &body, BodyRequired: true}
			}
			r.ServiceRequest = r.PublicRequest
			r.PublicResponse.Status = 202
			r.Outcome.SuccessStatuses = []int{202}
			r.CallPolicy = &contract.CallPolicy{
				PublicSemantics:  "idempotent",
				ServiceSemantics: "idempotent",
				Idempotency: &contract.IdempotencyPolicy{
					Required:         true,
					RetentionSeconds: in.KeyRetention,
				},
			}
			if in.RecoverByKey {
				_, r.CallPolicy.Idempotency.ResultPath = contract.TaskPath(publicBase, "lookup")
			}
		} else {
			name := "id"
			if role == "lookup" {
				name = "key"
			}
			parameters := map[string]contract.Parameter{name: {Schema: contract.Schema{Type: "string"}, Required: true}}
			r.PublicRequest.Path = parameters
			r.ServiceRequest.Path = parameters
			r.Bindings = append(r.Bindings, contract.Binding{Target: "path." + name, Source: contract.Source{Kind: "public", Ref: "path." + name}})
			semantics := "safe"
			if role == "cancel" {
				semantics = "idempotent"
			}
			r.CallPolicy = &contract.CallPolicy{PublicSemantics: semantics, ServiceSemantics: semantics}
		}
		if role == "status" && in.ResultMode == "inline" {
			schema := taskRepresentation()
			schema.Properties["result"] = contract.Schema{Type: "string"}
			r.PublicResponse.Schema = &schema
			r.PublicResponse.Mapping = taskProjection(schema)
		}
		if role == "result" {
			r.Outcome.Errors[2] = contract.ErrorRule{
				ServiceStatus: 409, Status: 409, Code: "TASK_NOT_READY", Message: "Task result is not ready",
			}
			r.Outcome.Errors = append(r.Outcome.Errors,
				contract.ErrorRule{ServiceStatus: 422, Status: 409, Code: "TASK_FAILED", Message: "Task failed"},
				contract.ErrorRule{ServiceStatus: 424, Status: 409, Code: "TASK_CANCELLED", Message: "Task was cancelled"},
			)
			if in.ResultFormat == "raw" {
				r.ResponseMode = "passthrough"
				r.PublicResponse = contract.ResponseSpec{
					Mode: "single", Format: "raw", Status: 200,
					Raw: &contract.RawBodySpec{
						MediaTypes: []string{"application/pdf"},
						MaxBytes:   16 << 20,
						Filename:   "result.pdf",
					},
				}
				r.TransferPolicy = &contract.TransferPolicy{MaxDurationMS: 300000, IdleTimeoutMS: 30000, WriteTimeoutMS: 10000}
			} else {
				schema := contract.Schema{Type: "object", Required: []string{"result"}, Properties: map[string]contract.Schema{"result": {Type: "string"}}}
				r.PublicResponse.Schema = &schema
				r.PublicResponse.Mapping = taskProjection(schema)
			}
		}
		if role == "events" {
			event := contract.EventSpec{Schema: representation, Mapping: *taskProjection(representation)}
			progress, done := event, event
			progress.From = "progress"
			done.From = "done"
			r.PublicResponse = contract.ResponseSpec{Mode: "events", Format: "sse", Status: 200, Events: map[string]contract.EventSpec{"progress": progress, "done": done}}
			r.StreamPolicy = &contract.StreamPolicy{
				Kind: "finite", CompletionEvent: "done", ErrorEvent: "error", Resume: "none",
				FirstEventTimeoutMS: 10000,
				IdleTimeoutMS:       30000,
				HeartbeatIntervalMS: 10000,
				MaxDurationMS:       300000,
				MaxEventBytes:       65536,
				MaxEvents:           10000,
				MaxBytes:            16 << 20,
			}
		}
		if err := contract.Validate(r); err != nil {
			return nil, err
		}
		out = append(out, apiDraftForm{Route: r, Key: in.Key + "." + initialAPIMajor + "." + role})
	}
	routes := make([]contract.Route, 0, len(out))
	for _, draft := range out {
		routes = append(routes, draft.Route)
	}
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *service) planTaskTemplate(ctx context.Context, in taskTemplateInput) (taskTemplatePlan, error) {
	out := taskTemplatePlan{Input: in}
	for kind, id := range map[string]string{"api_group": in.GroupID, "service": in.ServiceID} {
		if !platform.IsUUID(id) {
			return out, bundleInputError("Invalid group or service")
		}
		if err := s.requireResource(ctx, "apis:write", kind, id); err != nil {
			return out, err
		}
	}
	apis, err := buildTaskTemplate(in)
	if err != nil {
		return out, bundleInputError(err.Error())
	}
	if err := validateGroupService(ctx, s.DB, in.GroupID, in.ServiceID); err != nil {
		return out, err
	}
	var revision string
	var service contract.Service
	if err := s.DB.QueryRow(ctx, `SELECT u.published_revision_id::text,r.definition
FROM management.services u JOIN management.service_revisions r ON r.id=u.published_revision_id
WHERE u.id=$1 AND u.enabled`, in.ServiceID).Scan(&revision, &service); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, bundleInputError("Select a published, enabled service")
		}
		return out, err
	}
	for i := range apis {
		if err := contract.ValidateRouteService(apis[i].Route, service); err != nil {
			return out, bundleInputError(err.Error())
		}
	}
	out.APIs = apis
	out.serviceConfigID = revision
	out.Revision, err = configDigest(struct {
		APIs            []apiDraftForm
		Compiler        string
		ServiceConfigID string
	}{apis, contract.CompilerDigest(), revision})
	return out, err
}

func (s *service) createTaskTemplate(ctx context.Context, in taskTemplateApply) ([]api, error) {
	plan, err := s.planTaskTemplate(ctx, in.Input)
	if err != nil {
		return nil, err
	}
	if in.Revision != plan.Revision {
		return nil, releaseFault{"Task template changed; preview it again"}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := lockAPIPaths(ctx, tx); err != nil {
		return nil, err
	}
	// Hold the current service configuration until the entire draft family has been created.
	var revision string
	if err = tx.QueryRow(ctx, "SELECT published_revision_id::text FROM management.services WHERE id=$1 AND enabled FOR SHARE", in.Input.ServiceID).Scan(&revision); err != nil {
		return nil, err
	}
	if revision != plan.serviceConfigID {
		return nil, releaseFault{"The service configuration changed; preview again"}
	}
	out := []api{}
	for _, draft := range plan.APIs {
		item, e := s.persistAPIDraftTx(ctx, tx, draft.Route, "", draft.Key, "", 0)
		if e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	return out, tx.Commit(ctx)
}

func (s *service) taskTemplatePreview(w http.ResponseWriter, r *http.Request) {
	var in taskTemplateInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.planTaskTemplate(r.Context(), in)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) taskTemplateCreate(w http.ResponseWriter, r *http.Request) {
	var in taskTemplateApply
	if !decode(w, r, &in) {
		return
	}
	out, err := s.createTaskTemplate(r.Context(), in)
	s.writeBundleResult(w, r, out, 201, err)
}

func taskNumber(value string) *json.Number {
	n := json.Number(value)
	return &n
}
