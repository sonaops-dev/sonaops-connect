package server

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiVersionDecision struct {
	Compatibility *contract.PublicComparison `json:"compatibility,omitempty"`
	APIID         string                     `json:"api_id"`
	Name          string                     `json:"name"`
	Version       string                     `json:"version"`
	Method        string                     `json:"method"`
	Path          string                     `json:"path"`
	Previous      string                     `json:"previous_version,omitempty"`
}

type apiVersionPlanner struct {
	published map[string]contract.Route
	latest    map[string]uint64
}

func newAPIVersionPlanner(routes []contract.Route) apiVersionPlanner {
	p := apiVersionPlanner{make(map[string]contract.Route, len(routes)), make(map[string]uint64)}
	for _, route := range routes {
		p.published[route.ID] = route
		v := route.ConsumerVersion
		number, _ := strconv.ParseUint(strings.TrimPrefix(v.Version, "v"), 10, 64)
		p.latest[v.FamilyID] = max(p.latest[v.FamilyID], number)
	}
	return p
}

func (p apiVersionPlanner) selectDraft(draft api, route contract.Route) (apiSelection, apiVersionDecision, error) {
	selection := apiSelection{APIID: draft.ID}
	decision := apiVersionDecision{Name: route.Name}
	prior, published := p.published[draft.ID]
	if !published && p.latest[draft.Key] != 0 {
		return selection, decision, releaseFault{"The draft key already belongs to a published API version family"}
	}
	route.ConsumerVersion = initialAPIVersion(draft.Key)
	if published {
		route.ConsumerVersion = prior.ConsumerVersion
		if route.ConsumerVersion.State == contract.ConsumerRetired {
			return selection, decision, releaseFault{"A retired API cannot be published"}
		}
		decision.Previous = route.ConsumerVersion.Version
	}
	major, _, err := contract.ParseBusinessAPIPath(route.Path)
	if err != nil || major != route.ConsumerVersion.Version {
		return selection, decision, releaseFault{"The draft path must match its assigned public version"}
	}
	if published {
		comparison, err := diffRoutes([]contract.Route{prior}, []contract.Route{route})
		if err != nil {
			return selection, decision, err
		}
		if len(comparison.Changed) != 0 {
			decision.Compatibility = comparison.Changed[0].Compatibility
		}
		if c := decision.Compatibility; c != nil && (c.Classification == contract.PublicBreaking || c.Classification == contract.PublicUnknown) {
			selection.Route = route
			if err := p.fork(&selection, draft); err != nil {
				return selection, decision, err
			}
			route = selection.Route
		}
	}
	selection.Route = route
	decision.APIID, decision.Version, decision.Method, decision.Path = route.ID, route.ConsumerVersion.Version, route.Method, route.Path
	return selection, decision, nil
}

func (p apiVersionPlanner) fork(selection *apiSelection, draft api) error {
	family := selection.Route.ConsumerVersion.FamilyID
	number := max(p.latest[family], 1) + 1
	if number == 0 {
		return releaseFault{"API version sequence is exhausted"}
	}
	p.latest[family] = number
	selection.SourceID, selection.SourceGeneration = draft.ID, draft.Generation
	selection.APIID = platform.UUID()
	selection.Route.ID = selection.APIID
	selection.Route.ConsumerVersion = &contract.ConsumerVersion{
		FamilyID: family, Version: "v" + strconv.FormatUint(number, 10), State: contract.ConsumerActive,
	}
	_, business, err := contract.ParseBusinessAPIPath(selection.Route.Path)
	if err != nil {
		return err
	}
	selection.Route.Path, err = contract.BuildBusinessAPIPath(selection.Route.ConsumerVersion.Version, business)
	return err
}

func (p apiVersionPlanner) versionTaskFamilies(selections []apiSelection, decisions []apiVersionDecision, drafts []api) ([]apiSelection, []apiVersionDecision, error) {
	type taskFamily struct{ name, version string }
	type taskDeclaration struct{ name, version, base string }
	members := map[taskFamily][]string{}
	for id, route := range p.published {
		if task := route.Task; task != nil {
			if route.ConsumerVersion.State != contract.ConsumerRetired {
				family := taskFamily{task.Family, task.Version}
				members[family] = append(members[family], id)
			}
		}
	}
	selected := make(map[string]int, len(drafts))
	unpublished := map[taskDeclaration]bool{}
	for i, draft := range drafts {
		selected[draft.ID] = i
		if _, published := p.published[draft.ID]; !published && draft.Task != nil {
			task := draft.Task
			declaration := taskDeclaration{task.Family, task.Version, task.BasePath}
			unpublished[declaration] = true
		}
	}
	processed := map[taskFamily]bool{}
	for i, selection := range selections {
		priorTask, candidate := p.published[drafts[i].ID].Task, selection.Route.Task
		if selection.SourceID == "" || priorTask == nil || candidate == nil {
			continue
		}
		family := taskFamily{priorTask.Family, priorTask.Version}
		if processed[family] {
			continue
		}
		processed[family] = true
		if unpublished[taskDeclaration{candidate.Family, candidate.Version, candidate.BasePath}] {
			return nil, nil, releaseFault{"A new task operation must start at v1 and cannot join a successor task family"}
		}
		version := selection.Route.ConsumerVersion.Version
		_, business, err := contract.ParseBusinessAPIPath(candidate.BasePath)
		if err != nil {
			return nil, nil, err
		}
		base, err := contract.BuildBusinessAPIPath(version, business)
		if err != nil {
			return nil, nil, err
		}
		slices.Sort(members[family])
		for _, id := range members[family] {
			j, exists := selected[id]
			if !exists {
				peer := p.published[id]
				item := apiSelection{APIID: id, Route: peer}
				if err := p.fork(&item, api{Route: peer}); err != nil {
					return nil, nil, err
				}
				if item.Route.ConsumerVersion.Version != version {
					return nil, nil, releaseFault{"All operations in a task family must advance to the same public version"}
				}
				setTaskVersion(&item.Route, *candidate, base, version)
				selections = append(selections, item)
				decisions = append(decisions, apiVersionDecision{
					APIID: item.APIID, Name: peer.Name, Version: item.Route.ConsumerVersion.Version,
					Previous: peer.ConsumerVersion.Version, Method: item.Route.Method, Path: item.Route.Path,
				})
				continue
			}
			item := &selections[j]
			task := item.Route.Task
			if task == nil || task.Family != candidate.Family || task.BasePath != candidate.BasePath {
				return nil, nil, releaseFault{"Select consistent task definitions for every operation in the new version"}
			}
			if item.SourceID == "" {
				if err := p.fork(item, drafts[j]); err != nil {
					return nil, nil, err
				}
			}
			if item.Route.ConsumerVersion.Version != version {
				return nil, nil, releaseFault{"All operations in a task family must advance to the same public version"}
			}
			setTaskVersion(&item.Route, *task, base, version)
			decisions[j].APIID = item.APIID
			decisions[j].Version = item.Route.ConsumerVersion.Version
			decisions[j].Method, decisions[j].Path = item.Route.Method, item.Route.Path
		}
	}
	return selections, decisions, nil
}

func setTaskVersion(route *contract.Route, task contract.TaskOperation, base, version string) {
	task.Role, task.BasePath, task.Version = route.Task.Role, base, version
	route.Task = &task
	route.Method, route.Path = contract.TaskPath(base, task.Role)
	if policy := route.CallPolicy; task.Role == "submit" && policy != nil && policy.Idempotency != nil && policy.Idempotency.ResultPath != "" {
		call, recovery := *policy, *policy.Idempotency
		_, recovery.ResultPath = contract.TaskPath(base, "lookup")
		call.Idempotency, route.CallPolicy = &recovery, &call
	}
}

func initialAPIVersion(key string) *contract.ConsumerVersion {
	return &contract.ConsumerVersion{FamilyID: key, Version: initialAPIMajor, State: contract.ConsumerActive}
}

func authorizeVersionDraftParents(ctx context.Context, tx pgx.Tx, route contract.Route) error {
	if err := requireLockedResource(ctx, tx, "apis:write", "api_group", route.GroupID); err != nil {
		return err
	}
	return requireLockedResource(ctx, tx, "apis:write", "service", route.ServiceID)
}

func authorizeVersionCreation(ctx context.Context, tx pgx.Tx, scope string, selection apiSelection) error {
	route := selection.Route
	if err := requireLockedResource(ctx, tx, scope, "api", selection.SourceID); err != nil {
		return err
	}
	if err := requireLockedResource(ctx, tx, scope, "api_group", route.GroupID); err != nil {
		return err
	}
	if err := requireLockedResource(ctx, tx, scope, "service", route.ServiceID); err != nil {
		return err
	}
	if scope != "releases:publish" {
		return nil
	}
	if selection.SourceGeneration != 0 {
		if err := requireLockedResource(ctx, tx, "apis:write", "api", selection.SourceID); err != nil {
			return err
		}
	}
	return authorizeVersionDraftParents(ctx, tx, route)
}

func authorizeVersionDraftReset(ctx context.Context, tx pgx.Tx, prior contract.Route, selection apiSelection) error {
	if selection.SourceGeneration == 0 {
		return nil
	}
	if prior.GroupID != selection.Route.GroupID {
		if err := requireLockedResource(ctx, tx, "apis:write", "api_group", prior.GroupID); err != nil {
			return err
		}
	}
	if prior.ServiceID != selection.Route.ServiceID {
		return requireLockedResource(ctx, tx, "apis:write", "service", prior.ServiceID)
	}
	return nil
}

func (s *service) commitNewAPIVersion(ctx context.Context, tx pgx.Tx, live []contract.Route, selection apiSelection) error {
	if err := authorizeVersionCreation(ctx, tx, "releases:publish", selection); err != nil {
		return err
	}
	var generation int64
	var enabled bool
	err := tx.QueryRow(ctx, `SELECT a.draft_generation, a.enabled AND a.consumer_retired_at IS NULL AND u.enabled
FROM management.apis a JOIN management.services u ON u.id=$2 WHERE a.id=$1 FOR UPDATE OF a FOR SHARE OF u`,
		selection.SourceID, selection.Route.ServiceID).Scan(&generation, &enabled)
	if err != nil {
		return err
	}
	if !enabled || (selection.SourceGeneration != 0 && generation != selection.SourceGeneration) {
		return releaseFault{"Source API draft or status changed; preview the new version again"}
	}
	i := slices.IndexFunc(live, func(route contract.Route) bool { return route.ID == selection.SourceID })
	if i < 0 {
		return releaseFault{"Source API is no longer published"}
	}
	prior, route := live[i], selection.Route
	if err := authorizeVersionDraftReset(ctx, tx, prior, selection); err != nil {
		return err
	}
	draft, err := draftDefinition(route)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.apis(id,key,group_id,service_id,name,description,method,path,draft_definition)
VALUES($1,'api-' || replace($1::uuid::text,'-',''),$2,$3,$4,$5,$6,$7,$8)`,
		route.ID, route.GroupID, route.ServiceID, route.Name, route.Description, route.Method, route.Path, draft)
	if err != nil {
		return err
	}
	if err := s.grantCreatedAPI(ctx, tx, route.ID, route.GroupID, route.ServiceID); err != nil {
		return err
	}
	if _, err := recordAPIRevision(ctx, tx, route, 1); err != nil {
		return err
	}

	// Only the selected draft moves to the new version. Related task operations
	// copied from the active release keep their own working drafts.
	if selection.SourceGeneration != 0 {
		draft, err = draftDefinition(prior)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,service_id=$3,name=$4,description=$5,method=$6,path=$7,
draft_definition=$8 WHERE id=$1`, prior.ID, prior.GroupID, prior.ServiceID, prior.Name, prior.Description, prior.Method, prior.Path, draft)
		if err != nil {
			return err
		}
	}
	return audit(ctx, tx, "api.version.created", route.ID)
}
