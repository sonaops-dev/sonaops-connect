package server

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Only visible applications participate in membership, pagination and aggregation.
// A developer grant without a visible assignment says nothing about hidden apps.
const migrationRowsSQL = `
WITH permissions AS (
 SELECT scope,resource_kind,resource_id FROM management.resource_permissions
 WHERE actor_type=$1 AND actor_key=$2
), visible AS MATERIALIZED (
 SELECT a.id,a.name FROM management.applications a
 WHERE $3 OR EXISTS (SELECT FROM permissions p WHERE p.scope='applications:read'
 AND p.resource_kind='application' AND p.resource_id=a.id)
), eligible AS (
 SELECT 'application' AS kind,a.id,a.name FROM visible a
 WHERE EXISTS (SELECT FROM management.application_apis g WHERE g.application_id=a.id
   AND g.api_id IN ($5::uuid,$6::uuid))
 OR EXISTS (SELECT FROM audit.calls c WHERE c.app_id=a.id::text AND c.api_id IN ($5::uuid::text,$6::uuid::text)
   AND c.occurred_at >= $7 AND c.occurred_at < $8)
 UNION ALL
 SELECT 'developer',d.id,d.name FROM management.developers d
 JOIN management.developer_api_permissions g ON g.developer_id=d.id AND g.api_id=$5
 WHERE ($3 OR ($4 AND EXISTS (SELECT FROM permissions p WHERE p.scope='developers:read'
   AND p.resource_kind='developer' AND p.resource_id=d.id)))
 AND NOT EXISTS (SELECT FROM management.application_apis link JOIN visible a ON a.id=link.application_id
   WHERE link.developer_id=d.id AND link.api_id=$5)
), page AS MATERIALIZED (
 SELECT * FROM eligible WHERE (kind,id)>($9::text,$10::uuid)
 ORDER BY kind,id LIMIT $11
), activity AS (
 SELECT DISTINCT ON (c.app_id,c.api_id) c.app_id,c.api_id,c.occurred_at,c.outcome,
 count(*) OVER (PARTITION BY c.app_id,c.api_id) AS calls,
 max(c.occurred_at) FILTER (WHERE c.outcome='success') OVER (PARTITION BY c.app_id,c.api_id) AS success
 FROM page p JOIN audit.calls c ON p.kind='application' AND c.app_id=p.id::text
 WHERE c.api_id IN ($5::uuid::text,$6::uuid::text) AND c.occurred_at >= $7 AND c.occurred_at < $8
 ORDER BY c.app_id,c.api_id,c.occurred_at DESC,c.id DESC
), days AS (
 SELECT c.app_id,c.api_id,count(DISTINCT (c.occurred_at AT TIME ZONE 'UTC')::date) AS active
 FROM page p JOIN audit.calls c ON p.kind='application' AND c.app_id=p.id::text
 WHERE c.api_id IN ($5::uuid::text,$6::uuid::text) AND c.occurred_at >= $7 AND c.occurred_at < $8
 GROUP BY c.app_id,c.api_id
)
SELECT p.kind,p.id::text,p.name,
 old_grant.api_id IS NOT NULL, old.occurred_at,old.success,coalesce(old.outcome,''),coalesce(old.calls,0),coalesce(d1.active,0),
 new_grant.api_id IS NOT NULL, replacement.occurred_at,replacement.success,coalesce(replacement.outcome,''),coalesce(replacement.calls,0),coalesce(d2.active,0)
FROM page p
LEFT JOIN management.application_apis old_grant ON p.kind='application' AND old_grant.application_id=p.id AND old_grant.api_id=$5
LEFT JOIN management.application_apis new_grant ON p.kind='application' AND new_grant.application_id=p.id AND new_grant.api_id=$6
LEFT JOIN activity old ON old.app_id=p.id::text AND old.api_id=$5::uuid::text
LEFT JOIN activity replacement ON replacement.app_id=p.id::text AND replacement.api_id=$6::uuid::text
LEFT JOIN days d1 ON d1.app_id=old.app_id AND d1.api_id=old.api_id
LEFT JOIN days d2 ON d2.app_id=replacement.app_id AND d2.api_id=replacement.api_id
ORDER BY p.kind,p.id`

func (m *migrationImpact) loadRows(ctx context.Context, tx pgx.Tx, source, target, kind, after string, limit int) error {
	var targetID, afterID any
	if target != "" {
		targetID = target
	}
	if after != "" {
		afterID = after
	}
	trend, err := tx.Query(ctx, `WITH activity AS (
 SELECT floor(extract(epoch FROM c.occurred_at-$4::timestamptz)*7/extract(epoch FROM $5::timestamptz-$4::timestamptz)) AS bucket,
 c.api_id FROM audit.calls c JOIN management.applications a ON a.id::text=c.app_id
 WHERE c.occurred_at >= $4 AND c.occurred_at < $5 AND c.api_id IN ($6::text,$7::text)
 AND ($3 OR EXISTS (SELECT FROM management.resource_permissions p
 WHERE p.actor_type=$1 AND p.actor_key=$2 AND p.scope='applications:read'
 AND p.resource_kind='application' AND p.resource_id=a.id))
 )
 SELECT $4::timestamptz+($5::timestamptz-$4::timestamptz)*(n/7.0)::float8,
 count(*) FILTER(WHERE a.api_id=$6), count(*) FILTER(WHERE a.api_id=$7)
 FROM generate_series(0,6) n LEFT JOIN activity a ON a.bucket=n
 GROUP BY n ORDER BY n`, managementAccess(ctx).ActorType(), actor(ctx).ID, actor(ctx).Role == "admin", m.From, m.To, source, targetID)
	if err != nil {
		return err
	}
	m.Trend, err = pgx.CollectRows(trend, pgx.RowToStructByPos[migrationBucket])
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, migrationRowsSQL, managementAccess(ctx).ActorType(), actor(ctx).ID,
		actor(ctx).Role == "admin", hasManagementScopes(ctx, "developers:read"), source, targetID, m.From, m.To, kind, afterID, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	m.Applications = []migrationRow{}
	m.Unassigned = []migrationDeveloper{}
	for rows.Next() {
		if len(m.Applications)+len(m.Unassigned) == limit {
			m.Next, err = m.cursor(ctx, source, kind, after)
			return err
		}
		var row migrationRow
		var next migrationActivity
		if err = rows.Scan(&kind, &row.ID, &row.Name, &row.Source.Granted, &row.Source.LastCall, &row.Source.LastSuccess, &row.Source.Outcome, &row.Source.Calls, &row.Source.ActiveDays,
			&next.Granted, &next.LastCall, &next.LastSuccess, &next.Outcome, &next.Calls, &next.ActiveDays); err != nil {
			return err
		}
		after = row.ID
		if kind == "developer" {
			m.Unassigned = append(m.Unassigned, migrationDeveloper{row.ID, row.Name})
			continue
		}
		if target != "" {
			row.Replacement = &next
		}
		row.Observation = row.observation()
		m.Applications = append(m.Applications, row)
	}
	return rows.Err()
}
