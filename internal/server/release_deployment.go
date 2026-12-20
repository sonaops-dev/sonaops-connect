package server

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type deploymentReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type deploymentInstance struct {
	SnapshotDigest     string     `json:"snapshot_digest"`
	ExpectedDigest     string     `json:"expected_digest"`
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	RequiredGeneration int64      `json:"required_generation"`
	LoadedGeneration   int64      `json:"loaded_generation"`
	Ready              bool       `json:"ready"`
	LastSeen           *time.Time `json:"last_seen,omitempty"`
	ConfirmedAt        *time.Time `json:"confirmed_at,omitempty"`
	Deadline           time.Time  `json:"deadline"`
	Error              string     `json:"error,omitempty"`
	Superseded         bool       `json:"-"`
}

type deploymentView struct {
	Status     string               `json:"status"`
	Instances  []deploymentInstance `json:"instances"`
	ReadyCount int                  `json:"-"`
}

const (
	deploymentSubmitted       = "submitted"
	deploymentDeploying       = "deploying"
	deploymentEffective       = "effective"
	deploymentPartiallyFailed = "partially_failed"
	deploymentOffline         = "offline"
	deploymentSuperseded      = "superseded"
)

func deploymentReadiness(instances []deploymentInstance, now time.Time) (string, int) {
	if len(instances) == 0 {
		return deploymentSubmitted, 0
	}
	var ready int
	var failed, superseded bool
	for _, item := range instances {
		switch {
		case item.Ready && item.RequiredGeneration == item.LoadedGeneration &&
			item.ExpectedDigest != "" && item.SnapshotDigest == item.ExpectedDigest:
			ready++
		case item.Error != "":
			failed = true
		case item.Superseded:
			superseded = true
		case !now.Before(item.Deadline):
			failed = true
		}
	}
	switch {
	case failed:
		return deploymentPartiallyFailed, ready
	case ready == len(instances):
		return deploymentEffective, ready
	case superseded:
		return deploymentSuperseded, ready
	default:
		return deploymentDeploying, ready
	}
}

func classifyDeployment(instances []deploymentInstance, now time.Time) string {
	status, _ := deploymentReadiness(instances, now)
	return status
}

// Historical status is derived from observations recorded on the original
// targets. Later heartbeats and replacements affect only current status.
func readReleaseDeployments(ctx context.Context, reader deploymentReader, ids []int64) (map[int64]deploymentView, error) {
	out := make(map[int64]deploymentView, len(ids))
	for _, id := range ids {
		out[id] = deploymentView{Status: deploymentSubmitted, Instances: []deploymentInstance{}}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := reader.Query(ctx, `SELECT t.version_id,t.observed_digest,coalesce('sha256:'||(v.snapshot->>'payload_hash'),''),t.instance_id::text,t.instance_name,
 t.required_generation,t.observed_generation,t.confirmed_at IS NOT NULL,t.observed_at,t.confirmed_at,t.deadline,t.load_error,
 coalesce(successor.created_at < t.deadline,false)
FROM gateway.release_targets t JOIN gateway.versions v ON v.id=t.version_id
LEFT JOIN LATERAL (SELECT created_at FROM gateway.versions WHERE id>v.id ORDER BY id LIMIT 1) successor ON true
WHERE t.version_id=ANY($1::bigint[]) ORDER BY t.version_id,t.instance_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var item deploymentInstance
		if err := rows.Scan(&id, &item.SnapshotDigest, &item.ExpectedDigest, &item.ID, &item.Name,
			&item.RequiredGeneration, &item.LoadedGeneration, &item.Ready, &item.LastSeen, &item.ConfirmedAt,
			&item.Deadline, &item.Error, &item.Superseded); err != nil {
			return nil, err
		}
		view := out[id]
		view.Instances = append(view.Instances, item)
		out[id] = view
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	for id, view := range out {
		view.Status, view.ReadyCount = deploymentReadiness(view.Instances, now)
		out[id] = view
	}
	return out, nil
}

func (s *service) releaseDeployment(ctx context.Context, id int64) (deploymentView, error) {
	views, err := readReleaseDeployments(ctx, s.DB, []int64{id})
	return views[id], err
}

func (s *service) currentReleaseDeployment(ctx context.Context, id int64) (deploymentView, error) {
	return readCurrentReleaseDeployment(ctx, s.DB, id)
}

func readCurrentReleaseDeployment(ctx context.Context, reader deploymentReader, id int64) (deploymentView, error) {
	view := deploymentView{Instances: []deploymentInstance{}}
	rows, err := reader.Query(ctx, `SELECT i.snapshot_digest,coalesce('sha256:'||(v.snapshot->>'payload_hash'),''),i.instance_id::text,i.instance_name,
 a.generation,i.loaded_generation,i.ready AND i.serving AND i.loaded_version_id=a.version_id
 AND i.loaded_generation=a.generation AND i.snapshot_digest='sha256:'||(v.snapshot->>'payload_hash'),
 i.last_seen_at,NULL::timestamptz,
 greatest(v.created_at,i.first_seen_at)+interval '30 seconds',
 CASE WHEN i.attempted_version_id=a.version_id THEN i.load_error ELSE '' END,false
FROM gateway.active a JOIN gateway.versions v ON v.id=a.version_id
CROSS JOIN gateway.instances i
WHERE a.version_id=$1 AND i.stopped_at IS NULL AND i.last_seen_at>now()-interval '15 seconds'
ORDER BY i.instance_id`, id)
	if err != nil {
		return view, err
	}
	view.Instances, err = pgx.AppendRows(view.Instances, rows, pgx.RowToStructByPos[deploymentInstance])
	if err != nil {
		return view, err
	}
	view.Status, view.ReadyCount = deploymentReadiness(view.Instances, time.Now())
	if len(view.Instances) == 0 {
		view.Status = deploymentOffline
	}
	return view, nil
}

type serviceDeploymentInstance struct {
	ID               string                   `json:"id"`
	State            string                   `json:"state"`
	Serving          bool                     `json:"serving"`
	LoadedAddresses  []string                 `json:"loaded_addresses"`
	LoadedGeneration int64                    `json:"loaded_generation"`
	Runtime          *contract.ServiceRuntime `json:"runtime,omitempty"`
}

type serviceDeploymentView struct {
	Status          string                      `json:"status"`
	Ready           int                         `json:"ready"`
	Total           int                         `json:"total"`
	Serving         int                         `json:"serving"`
	Offline         int                         `json:"offline"`
	TargetReleaseID int64                       `json:"target_release_id"`
	Instances       []serviceDeploymentInstance `json:"instances"`
}

func (s *service) serviceDeployment(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.readServiceDeployment(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readServiceDeployment(ctx context.Context, id string) (serviceDeploymentView, error) {
	if err := s.requireResource(ctx, "services:read", "service", id); err != nil {
		return serviceDeploymentView{}, err
	}
	views, err := s.readServiceDeployments(ctx, []string{id})
	if err != nil {
		return serviceDeploymentView{}, err
	}
	view, ok := views[id]
	if !ok {
		return view, pgx.ErrNoRows
	}
	s.attachNodeRuntime(ctx, id, view.Instances)
	return view, nil
}

// This is called only by the authorized single-resource operation. Collection
// reads never trigger per-service runtime queries.
func (s *service) attachNodeRuntime(parent context.Context, id string, instances []serviceDeploymentInstance) {
	if len(instances) == 0 || s.Redis == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()
	keys := make([]string, len(instances))
	for i, item := range instances {
		keys[i] = contract.NodeRuntimeKey(item.ID, item.LoadedGeneration, id)
	}
	data, err := s.Redis.MGet(ctx, keys...).Result()
	if err != nil {
		return
	}
	for i, value := range data {
		if text, ok := value.(string); ok {
			instances[i].readRuntime(text, time.Now())
		}
	}
}

func (i *serviceDeploymentInstance) readRuntime(text string, now time.Time) {
	var runtime contract.ServiceRuntime
	if json.Unmarshal([]byte(text), &runtime) != nil || len(runtime.Nodes) != len(i.LoadedAddresses) ||
		runtime.ObservedAt.After(now.Add(time.Second)) || !runtime.ExpiresAt.After(now) ||
		runtime.ExpiresAt.Sub(runtime.ObservedAt) != contract.NodeRuntimeTTL {
		return
	}
	i.Runtime = &runtime
}

func serviceInstanceState(matches, serving, failed bool) string {
	switch {
	case matches && serving:
		return "effective"
	case matches:
		return "unavailable"
	case failed:
		return "failed"
	default:
		return "deploying"
	}
}

func (s *service) readServiceDeployments(ctx context.Context, ids []string) (map[string]serviceDeploymentView, error) {
	out := make(map[string]serviceDeploymentView, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	// Compare the immutable service configuration in each actually loaded
	// snapshot. Global readiness can lag while the requested service is already
	// in service. Keep absence, a different configuration, and fencing distinct.
	rows, err := s.DB.Query(ctx, `
WITH requested AS (
 SELECT u.id, u.published_revision_id, r.release_id, v.created_at,
   v.created_at > now()-interval '30 seconds'
   AND NOT EXISTS(SELECT 1 FROM gateway.release_targets t WHERE t.version_id=r.release_id)
   AND NOT EXISTS(SELECT 1 FROM gateway.instances i WHERE i.loaded_version_id>=r.release_id) AS awaiting_first_instance
 FROM management.services u
 CROSS JOIN LATERAL (SELECT a.release_id FROM management.service_applications a
   WHERE a.service_id=u.id ORDER BY a.release_id DESC LIMIT 1) r
 JOIN gateway.versions v ON v.id=r.release_id
 WHERE u.id=ANY($1::uuid[])
), observed AS (
 SELECT i.*, loaded.snapshot->'payload'->'services' AS loaded_config,
   attempted.snapshot->'payload'->'services' AS attempted_config
 FROM gateway.instances i
 LEFT JOIN gateway.versions loaded ON loaded.id=i.loaded_version_id
   AND i.snapshot_digest='sha256:'||(loaded.snapshot->>'payload_hash')
 LEFT JOIN gateway.versions attempted ON attempted.id=i.attempted_version_id
 WHERE i.stopped_at IS NULL AND i.last_seen_at>now()-interval '1 hour'
)
SELECT r.id::text,r.release_id,r.awaiting_first_instance,coalesce(i.instance_id::text,''),
 coalesce(i.last_seen_at>now()-interval '15 seconds',false),
 coalesce(i.serving,false),
 coalesce(c.spec->>'revision'=r.published_revision_id::text,false),
 coalesce(
   (i.load_error<>'' AND i.attempted_config @> jsonb_build_array(
     jsonb_build_object('id',r.id::text,'revision',r.published_revision_id::text)))
   OR greatest(r.created_at,i.first_seen_at)+interval '30 seconds'<=now(),false),
 coalesce(c.spec->>'scheme',''),coalesce(c.spec->'nodes','[]'::jsonb),coalesce(i.loaded_generation,0)
FROM requested r LEFT JOIN observed i ON true
LEFT JOIN LATERAL (
 SELECT jsonb_path_query_first(i.loaded_config,'$[*] ? (@.id == $id)',jsonb_build_object('id',r.id::text)) AS spec
) c ON true
ORDER BY r.id,i.instance_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, instanceID, scheme string
		var releaseID, generation int64
		var nodes []contract.ServiceNode
		var awaitingFirstInstance, online, serving, matches, failed bool
		if err := rows.Scan(&id, &releaseID, &awaitingFirstInstance, &instanceID, &online, &serving, &matches, &failed,
			&scheme, &nodes, &generation); err != nil {
			return nil, err
		}
		view, exists := out[id]
		if !exists {
			view = serviceDeploymentView{Status: "submitted", TargetReleaseID: releaseID, Instances: []serviceDeploymentInstance{}}
			if !awaitingFirstInstance {
				view.Status = "offline"
			}
		}
		switch {
		case instanceID == "":
		case !online:
			view.Offline++
			view.Status = "offline"
		default:
			view.Total++
			if serving {
				view.Serving++
			}
			state := serviceInstanceState(matches, serving, failed)
			if state == "effective" {
				view.Ready++
			}
			addresses := make([]string, len(nodes))
			for i, node := range nodes {
				addresses[i] = loadedServiceAddress(scheme, node.Host, node.Port)
			}
			view.Instances = append(view.Instances, serviceDeploymentInstance{
				ID: instanceID, State: state, Serving: serving, LoadedAddresses: addresses, LoadedGeneration: generation,
			})
		}
		out[id] = view
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for id, view := range out {
		if view.Total != 0 {
			view.Status = "deploying"
			if view.Ready == view.Total {
				view.Status = "effective"
			}
			for _, row := range view.Instances {
				if row.State == "unavailable" {
					view.Status = "unavailable"
				}
				if row.State == "failed" {
					view.Status = "partially_failed"
					break
				}
			}
		}
		out[id] = view
	}
	return out, nil
}

func loadedServiceAddress(scheme, host string, port int) string {
	if scheme == "" || host == "" || port == 0 {
		return ""
	}
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
}
