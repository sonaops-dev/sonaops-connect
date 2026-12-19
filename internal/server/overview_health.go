package server

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type upstreamSignal struct {
	ID         string `json:"id"`
	Identifier string `json:"identifier"`
	Success    int64  `json:"success"`
	Failures   int64  `json:"failures"`
	Ignored    int64  `json:"ignored"`
	Reason     string `json:"reason"`
}

type releaseSignals struct {
	PreviousID      *int64           `json:"previous_id"`
	Added           int64            `json:"added"`
	Removed         int64            `json:"removed"`
	Changed         int64            `json:"changed"`
	UpstreamChanges int64            `json:"upstream_changes"`
	From            time.Time        `json:"from"`
	To              time.Time        `json:"to"`
	Upstreams       []upstreamSignal `json:"upstreams"`
}

// Use the exact release that served the request. Never attach an older
// observation to the upstream currently selected by a draft.
func readReleaseSignals(ctx context.Context, tx pgx.Tx, version int64, w overviewWindow) (releaseSignals, error) {
	out := releaseSignals{From: w.from, To: w.to}
	err := tx.QueryRow(ctx, `WITH snapshots AS MATERIALIZED (
 SELECT id,snapshot->'payload' AS payload FROM gateway.versions WHERE id<=$1 ORDER BY id DESC LIMIT 2
 ), entries AS (
 SELECT id,kind,entry->>'id' AS key,entry FROM snapshots
 CROSS JOIN (VALUES('routes'),('upstreams')) AS kinds(kind)
 CROSS JOIN LATERAL jsonb_array_elements(payload->kind) entry
 ), delta AS (
 SELECT coalesce(a.kind,b.kind) AS kind,a.entry AS current,b.entry AS previous
 FROM (SELECT * FROM entries WHERE id=$1) a FULL JOIN (SELECT * FROM entries WHERE id<$1) b
 ON a.kind=b.kind AND a.key=b.key WHERE a.entry IS DISTINCT FROM b.entry
 )
 SELECT (SELECT id FROM snapshots WHERE id<$1),
 count(*) FILTER(WHERE kind='routes' AND previous IS NULL),
 count(*) FILTER(WHERE kind='routes' AND current IS NULL),
 count(*) FILTER(WHERE kind='routes' AND current IS NOT NULL AND previous IS NOT NULL),
 count(*) FILTER(WHERE kind='upstreams')
 FROM delta`, version).Scan(&out.PreviousID, &out.Added, &out.Removed, &out.Changed, &out.UpstreamChanges)
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `WITH mapping AS MATERIALIZED (
 SELECT r->>'id' AS api_id,r->>'upstream_id' AS upstream_id FROM gateway.versions v
 CROSS JOIN LATERAL jsonb_array_elements(v.snapshot->'payload'->'routes') r WHERE v.id=$1
 ), observations AS (
 SELECT m.upstream_id,c.upstream_observation AS result,c.termination_reason AS reason,count(*) AS n
 FROM audit.calls c JOIN mapping m ON m.api_id=c.api_id
 WHERE c.version_id=$1 AND c.occurred_at >= $2 AND c.occurred_at < $3
 GROUP BY 1,2,3
 )
 SELECT u.id::text,u.identifier,
 coalesce(sum(n) FILTER(WHERE result='success'),0)::bigint,
 coalesce(sum(n) FILTER(WHERE result='failure'),0)::bigint AS failures,
 coalesce(sum(n) FILTER(WHERE result='ignored'),0)::bigint,
 coalesce((array_agg(reason ORDER BY n DESC,reason) FILTER(WHERE result='failure'))[1],'')
 FROM observations o JOIN management.upstreams u ON u.id::text=o.upstream_id
 GROUP BY u.id,u.identifier ORDER BY failures DESC,sum(n) DESC,u.id LIMIT 5`, version, w.from, w.to)
	if err != nil {
		return out, err
	}
	out.Upstreams, err = pgx.CollectRows(rows, pgx.RowToStructByPos[upstreamSignal])
	return out, err
}
