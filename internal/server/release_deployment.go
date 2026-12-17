package server

import (
	"context"
	"github.com/jackc/pgx/v5"
	"time"
)

type deploymentInstance struct {
	SnapshotDigest     string     `json:"snapshot_digest"`
	ExpectedDigest     string     `json:"expected_digest"`
	ID                 string     `json:"id"`
	RequiredGeneration int64      `json:"required_generation"`
	LoadedGeneration   int64      `json:"loaded_generation"`
	Ready              bool       `json:"ready"`
	LastSeen           *time.Time `json:"last_seen,omitempty"`
	Deadline           time.Time  `json:"deadline"`
	Error              string     `json:"error,omitempty"`
}
type deploymentView struct {
	Status     string               `json:"status"`
	Instances  []deploymentInstance `json:"instances"`
	ReadyCount int                  `json:"-"`
}

func deploymentReadiness(instances []deploymentInstance, now time.Time) (string, int) {
	if len(instances) == 0 {
		return "submitted", 0
	}
	var ready int
	var failed bool
	for _, instance := range instances {
		matches := instance.ExpectedDigest != "" && instance.SnapshotDigest == instance.ExpectedDigest && instance.Ready && instance.LoadedGeneration == instance.RequiredGeneration && instance.LastSeen != nil && now.Sub(*instance.LastSeen) < 15*time.Second
		if matches {
			ready++
		} else if !now.Before(instance.Deadline) || instance.Error != "" {
			failed = true
		}
	}
	if failed {
		return "partially_failed", ready
	}
	if ready == len(instances) {
		return "effective", ready
	}
	return "deploying", ready
}

func classifyDeployment(instances []deploymentInstance, now time.Time) string {
	status, _ := deploymentReadiness(instances, now)
	return status
}

func (s *service) releaseDeployment(ctx context.Context, id int64) (deploymentView, error) {
	out := deploymentView{Instances: []deploymentInstance{}}
	rows, err := s.DB.Query(ctx, `SELECT coalesce(i.snapshot_digest,''),coalesce('sha256:'||(v.snapshot->>'payload_hash'),''),t.instance_id::text,t.required_generation,coalesce(i.loaded_generation,0),coalesce(i.ready,false),i.last_seen_at,t.deadline,coalesce(i.load_error,'')
FROM gateway.release_targets t JOIN gateway.versions v ON v.id=t.version_id LEFT JOIN gateway.instances i ON i.instance_id=t.instance_id WHERE t.version_id=$1 ORDER BY t.instance_id`, id)
	if err != nil {
		return out, err
	}
	out.Instances, err = pgx.AppendRows(out.Instances, rows, pgx.RowToStructByPos[deploymentInstance])
	if err != nil {
		return out, err
	}
	out.Status, out.ReadyCount = deploymentReadiness(out.Instances, time.Now().UTC())
	return out, nil
}
