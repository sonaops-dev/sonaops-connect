package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

var qualityRead = []string{"apis:read", "logs:read"}
var qualityWrite = []string{"apis:read", "apis:write"}

type qualityTarget struct {
	Generation *int64 `json:"generation"`
	TargetBPS  int    `json:"target_bps"`
	Latency    int    `json:"latency_ms"`
	Days       int    `json:"days"`
	Minimum    int    `json:"minimum_samples"`
}
type qualitySample struct {
	Total      int64 `json:"total"`
	Successful int64 `json:"successful"`
	Good       int64 `json:"good"`
	Missing    int64 `json:"missing_timing"`
}
type qualityBucket struct {
	From time.Time `json:"from"`
	qualitySample
}
type qualityProtocol struct {
	Protocol string          `json:"protocol"`
	Status   string          `json:"status"`
	Trend    []qualityBucket `json:"trend"`
	qualitySample
}
type qualityReport struct {
	Target    *qualityTarget    `json:"target"`
	To        time.Time         `json:"to"`
	Protocols []qualityProtocol `json:"protocols"`
}

func (s *service) qualityHTTP(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		out, err := s.readQuality(r.Context(), id)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		platform.JSON(w, 200, out)
		return
	}
	var in qualityTarget
	if !decode(w, r, &in, 2048) {
		return
	}
	out, err := s.updateQuality(r.Context(), id, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, out)
}

func (s *service) updateQuality(ctx context.Context, id string, in qualityTarget) (qualityTarget, error) {
	if in.Generation == nil || *in.Generation < 0 || in.TargetBPS < 1 || in.TargetBPS > 10000 || in.Latency < 1 || in.Latency > 600000 || in.Minimum < 1 || in.Minimum > 1000000 || (in.Days != 1 && in.Days != 7 && in.Days != 30) {
		return qualityTarget{}, bundleInputError("Invalid service objective")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return qualityTarget{}, err
	}
	defer tx.Rollback(ctx)
	for _, scope := range qualityWrite {
		if err = requireLockedResource(ctx, tx, scope, "api", id); err != nil {
			return qualityTarget{}, err
		}
	}
	var next int64
	if *in.Generation == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO management.api_quality_targets(api_id,target_bps,latency_ms,days,minimum_samples)
 SELECT id,$2,$3,$4,$5 FROM management.apis WHERE id=$1
 ON CONFLICT DO NOTHING RETURNING generation`, id, in.TargetBPS, in.Latency, in.Days, in.Minimum).Scan(&next)
	} else {
		err = tx.QueryRow(ctx, `UPDATE management.api_quality_targets SET target_bps=$2,latency_ms=$3,days=$4,minimum_samples=$5,generation=generation+1
 WHERE api_id=$1 AND generation=$6 RETURNING generation`, id, in.TargetBPS, in.Latency, in.Days, in.Minimum, *in.Generation).Scan(&next)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return qualityTarget{}, releaseFault{"Reload the current service objective"}
	}
	if err != nil {
		return qualityTarget{}, err
	}
	if err = audit(ctx, tx, "api.quality.update", id); err != nil {
		return qualityTarget{}, err
	}
	in.Generation = &next
	return in, tx.Commit(ctx)
}

func (s *service) readQuality(ctx context.Context, id string) (qualityReport, error) {
	out := qualityReport{Protocols: []qualityProtocol{}}
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, qualityRead...) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	for _, scope := range qualityRead {
		if err = requireResourceWith(ctx, tx.QueryRow, scope, "api", id); err != nil {
			return out, err
		}
	}
	var target qualityTarget
	err = tx.QueryRow(ctx, `SELECT now(),q.generation,coalesce(q.target_bps,0),coalesce(q.latency_ms,0),coalesce(q.days,0),coalesce(q.minimum_samples,0)
 FROM management.apis a LEFT JOIN management.api_quality_targets q ON a.id=q.api_id WHERE a.id=$1`, id).
		Scan(&out.To, &target.Generation, &target.TargetBPS, &target.Latency, &target.Days, &target.Minimum)
	if err != nil || target.Generation == nil {
		return out, err
	}
	out.Target = &target
	span := time.Duration(target.Days) * 24 * time.Hour
	from := out.To.Add(-span)
	rows, err := tx.Query(ctx, `WITH samples AS (
 SELECT protocol, floor(extract(epoch FROM occurred_at-$2::timestamptz)*7/extract(epoch FROM $3::timestamptz-$2::timestamptz))::int AS bucket,
 audit.call_category(outcome,termination_reason)='success' AS ok,
 CASE WHEN protocol='http' THEN latency_ms WHEN event_count>0 THEN first_event_ms END AS ms
 FROM audit.calls WHERE api_id=$1 AND occurred_at >= $2 AND occurred_at < $3 AND protocol IN ('http','stream','websocket')
 )
 SELECT protocol,bucket,count(*),count(*) FILTER(WHERE ok),count(*) FILTER(WHERE ok AND ms<=$4),
 count(*) FILTER(WHERE ok AND ms IS NULL)
 FROM samples GROUP BY protocol,bucket ORDER BY protocol,bucket`, id, from, out.To, target.Latency)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var current *qualityProtocol
	for rows.Next() {
		var protocol string
		var n int
		var sample qualitySample
		if err = rows.Scan(&protocol, &n, &sample.Total, &sample.Successful, &sample.Good, &sample.Missing); err != nil {
			return out, err
		}
		if current == nil || current.Protocol != protocol {
			out.Protocols = append(out.Protocols, qualityProtocol{Protocol: protocol, Trend: make([]qualityBucket, 7)})
			current = &out.Protocols[len(out.Protocols)-1]
			for i := range current.Trend {
				current.Trend[i].From = from.Add(span * time.Duration(i) / 7)
			}
		}
		current.Trend[n].qualitySample = sample
		current.Total += sample.Total
		current.Successful += sample.Successful
		current.Missing += sample.Missing
		current.Good += sample.Good
		current.Status = current.evaluate(target)
	}
	return out, rows.Err()
}

// Missing first output leaves a successful stream unmeasured. Only issue
// a verdict if the observed bounds agree, even if every unknown were fast.
func (p qualitySample) evaluate(t qualityTarget) string {
	switch {
	case p.Total-p.Missing < int64(t.Minimum):
		return "insufficient"
	case p.Good*10000 >= p.Total*int64(t.TargetBPS):
		return "met"
	case (p.Good+p.Missing)*10000 < p.Total*int64(t.TargetBPS):
		return "missed"
	default:
		return "uncertain"
	}
}
