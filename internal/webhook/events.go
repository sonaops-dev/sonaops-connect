package webhook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type EventTypeInput struct {
	Key      string          `json:"key"`
	Version  string          `json:"version"`
	GroupID  string          `json:"group_id"`
	SourceID string          `json:"source_id"`
	Schema   contract.Schema `json:"schema"`
}
type EventType struct {
	ID           string          `json:"id"`
	Key          string          `json:"key"`
	Version      string          `json:"version"`
	GroupID      string          `json:"group_id"`
	SourceID     string          `json:"source_id,omitempty"`
	Schema       contract.Schema `json:"schema"`
	Published    bool            `json:"published"`
	DeveloperIDs []string        `json:"developer_ids,omitempty"`
}
type Grants struct {
	DeveloperIDs []string `json:"developer_ids"`
}
type Recipient struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type EventInput struct {
	EventKey  string          `json:"event_key"`
	EventType string          `json:"event_type"`
	Version   string          `json:"version"`
	Recipient Recipient       `json:"recipient"`
	Data      json.RawMessage `json:"data"`
}
type TestInput struct {
	EventTypeID string          `json:"event_type_id"`
	Data        json.RawMessage `json:"data"`
}

var versionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,39}$`)

const typeSelect = `SELECT t.id::text,t.key,t.version,t.group_id::text,t.source_id::text,t.public_schema,t.published,
 ARRAY(SELECT developer_id::text FROM management.event_grants WHERE event_type_id=t.id ORDER BY developer_id)
 FROM management.event_types t`

func readType(row pgx.Row) (EventType, error) {
	var v EventType
	err := row.Scan(&v.ID, &v.Key, &v.Version, &v.GroupID, &v.SourceID, &v.Schema, &v.Published, &v.DeveloperIDs)
	return v, databaseError(err)
}

func (s *Service) Type(ctx context.Context, id string) (EventType, error) {
	if !platform.IsUUID(id) {
		return EventType{}, ErrInvalid
	}
	return readType(s.db.QueryRow(ctx, typeSelect+" WHERE t.id=$1", id))
}

func (s *Service) Types(ctx context.Context, developer string) ([]EventType, error) {
	rows, err := s.db.Query(ctx, typeSelect+` WHERE $1::text='' OR t.published AND EXISTS(
 SELECT 1 FROM management.event_grants g WHERE g.event_type_id=t.id AND g.developer_id=nullif($1,'')::uuid)
 ORDER BY t.key,t.version`, developer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventType{}
	for rows.Next() {
		v, err := readType(rows)
		if err != nil {
			return nil, err
		}
		if developer != "" {
			v.SourceID = ""
			v.DeveloperIDs = nil
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) CreateType(ctx context.Context, in EventTypeInput) (EventType, error) {
	if !contract.ResourceKey(in.Key) || !versionPattern.MatchString(in.Version) || !platform.IsUUID(in.GroupID) || !platform.IsUUID(in.SourceID) || contract.CheckEventSchema(in.Schema) != nil {
		return EventType{}, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return EventType{}, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO management.event_types(key,version,group_id,source_id,public_schema)
 SELECT $1,$2,$3,$4,$5 FROM management.clients WHERE id=$4 AND 'events:publish'=ANY(scopes)
 AND EXISTS(SELECT 1 FROM management.api_groups WHERE id=$3)
 RETURNING id::text`, in.Key, in.Version, in.GroupID, in.SourceID, in.Schema).Scan(&id)
	if err != nil {
		return EventType{}, databaseError(err)
	}
	out, err := readType(tx.QueryRow(ctx, typeSelect+" WHERE t.id=$1", id))
	if err != nil {
		return out, err
	}
	return out, s.mutation(ctx, tx, "event.type.create", id)
}

func validIDs(ids []string, max int) bool {
	if ids == nil || len(ids) > max {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !platform.IsUUID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (s *Service) UpdateType(ctx context.Context, id string, grants *Grants) (EventType, error) {
	if !platform.IsUUID(id) || grants != nil && !validIDs(grants.DeveloperIDs, 5000) {
		return EventType{}, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return EventType{}, err
	}
	defer tx.Rollback(ctx)
	var published bool
	if err = tx.QueryRow(ctx, "SELECT published FROM management.event_types WHERE id=$1 FOR UPDATE", id).Scan(&published); err != nil {
		return EventType{}, databaseError(err)
	}
	action := "event.type.publish"
	if grants == nil {
		if published {
			return EventType{}, ErrConflict
		}
		_, err = tx.Exec(ctx, "UPDATE management.event_types SET published=true WHERE id=$1", id)
	} else {
		if !published {
			return EventType{}, ErrConflict
		}
		action = "event.grants.replace"
		ids := grants.DeveloperIDs
		_, err = tx.Exec(ctx, `DELETE FROM management.event_grants WHERE event_type_id=$1 AND NOT (developer_id=ANY($2::uuid[]))`, id, ids)
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO management.event_grants(event_type_id,developer_id)
 SELECT $1,unnest($2::uuid[]) ON CONFLICT DO NOTHING`, id, ids)
		}
	}
	if err != nil {
		return EventType{}, databaseError(err)
	}
	out, err := readType(tx.QueryRow(ctx, typeSelect+" WHERE t.id=$1", id))
	if err != nil {
		return out, err
	}
	return out, s.mutation(ctx, tx, action, id)
}

func (s *Service) Accept(ctx context.Context, source string, in EventInput) (EventReceipt, error) {
	return s.enqueue(ctx, source, in, "")
}

func (s *Service) Test(ctx context.Context, developer, endpoint string, in TestInput) (EventReceipt, error) {
	if !platform.IsUUID(in.EventTypeID) || !platform.IsUUID(endpoint) {
		return EventReceipt{}, ErrInvalid
	}
	msg := EventInput{EventKey: "test-" + platform.UUID(), Recipient: Recipient{Kind: "application"}, Data: in.Data}
	err := s.db.QueryRow(ctx, `SELECT t.key,t.version,a.id::text FROM management.event_types t
 CROSS JOIN management.event_endpoints ep JOIN management.applications a ON a.id=ep.application_id
 WHERE t.id=$1 AND ep.id=$2 AND a.developer_id=$3`, in.EventTypeID, endpoint, developer).Scan(&msg.EventType, &msg.Version, &msg.Recipient.ID)
	if err != nil {
		return EventReceipt{}, databaseError(err)
	}
	return s.enqueue(ctx, "test:"+developer, msg, endpoint)
}

func (s *Service) enqueue(ctx context.Context, source string, in EventInput, only string) (EventReceipt, error) {
	var out EventReceipt
	recipient := in.Recipient
	if !sourceEventKey.MatchString(in.EventKey) || !contract.ResourceKey(in.EventType) || !versionPattern.MatchString(in.Version) ||
		!platform.IsUUID(recipient.ID) || recipient.Kind != "application" && recipient.Kind != "developer" || len(in.Data) == 0 || len(in.Data) > maxEventBytes {
		return out, ErrInvalid
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var eventType string
	var schema contract.Schema
	err = tx.QueryRow(ctx, `SELECT id::text,public_schema FROM management.event_types WHERE key=$1 AND version=$2 AND published
 AND ($4 OR source_id::text=$3) FOR SHARE`, in.EventType, in.Version, source, only != "").Scan(&eventType, &schema)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrDenied
	}
	if err != nil {
		return out, err
	}
	if only == "" {
		var permitted bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM management.clients c
 JOIN management.resource_permissions t ON t.actor_key=c.id::text AND t.actor_type='management_client' AND t.scope='events:publish'
 JOIN management.resource_permissions r ON r.actor_key=t.actor_key AND r.actor_type=t.actor_type AND r.scope=t.scope
 WHERE c.id=$1 AND c.enabled AND 'events:publish'=ANY(c.scopes)
 AND t.resource_kind='event_type' AND t.resource_id=$2 AND r.resource_kind=$3 AND r.resource_id=$4)`, source, eventType, recipient.Kind, recipient.ID).Scan(&permitted)
		if err != nil {
			return out, err
		}
		if !permitted {
			return out, ErrDenied
		}
	}
	if contract.ValidateEventPayload(schema, in.Data) != nil {
		return out, ErrInvalid
	}
	payload, err := json.Marshal(in)
	if only != "" {
		payload, err = json.Marshal(struct {
			EventInput
			Test bool `json:"test"`
		}{in, true})
	}
	if err != nil || len(payload) > maxEventBytes {
		return out, ErrInvalid
	}
	id := platform.UUID()
	digest := sha256.Sum256(payload)
	encrypted, err := platform.SealAuthSecret(s.masterKey, source, "", id, "webhook-delivery-event", payload)
	if err != nil {
		return out, err
	}
	row, err := tx.Exec(ctx, `INSERT INTO management.webhook_delivery_events(id,source,source_event_id,digest,body_ciphertext,event_type_id,recipient_kind,recipient_id,synthetic)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(source,source_event_id) DO NOTHING`, id, source, in.EventKey, digest[:], encrypted, eventType, recipient.Kind, recipient.ID, only != "")
	if err != nil {
		return out, err
	}
	if row.RowsAffected() == 0 {
		var recorded []byte
		err = tx.QueryRow(ctx, `SELECT id::text,digest FROM management.webhook_delivery_events WHERE source=$1 AND source_event_id=$2 AND expires_at>now()`, source, in.EventKey).Scan(&out.ID, &recorded)
		if err != nil {
			return out, databaseError(err)
		}
		if !bytes.Equal(recorded, digest[:]) {
			return out, ErrConflict
		}
		out.Replayed = true
	} else {
		// Lock endpoint rows through commit. Grant removal cascades to the exact
		// selection, so an old delivery cannot become current after reauthorization.
		rows, err := tx.Query(ctx, `SELECT ep.id::text,ep.url,ep.revision,sel.id::text
 FROM management.event_endpoints ep
 JOIN management.applications a ON a.id=ep.application_id AND a.enabled
 JOIN management.developers d ON d.id=a.developer_id AND d.enabled
 JOIN management.event_grants g ON g.developer_id=d.id AND g.event_type_id=$1
 JOIN management.event_selections sel ON sel.endpoint_id=ep.id AND sel.grant_id=g.id
 WHERE ep.enabled AND ep.verified AND ($2::text='' OR ep.id=nullif($2,'')::uuid)
 AND CASE $3::text WHEN 'application' THEN a.id ELSE d.id END=$4::uuid
 ORDER BY ep.id LIMIT 65 FOR SHARE OF ep,a,d`, eventType, only, recipient.Kind, recipient.ID)
		if err != nil {
			return out, err
		}
		type destination struct {
			ID, URL   string
			Revision  int64
			Selection string
		}
		destinations, err := pgx.CollectRows(rows, pgx.RowToStructByPos[destination])
		if err != nil {
			return out, err
		}
		if len(destinations) == 0 {
			return out, ErrDenied
		}
		if len(destinations) > maxEndpointsPerEvent {
			return out, ErrCapacity
		}
		if err = reserveQueue(ctx, tx, len(destinations)); err != nil {
			return out, err
		}
		for _, ep := range destinations {
			if _, err = tx.Exec(ctx, `INSERT INTO management.webhook_deliveries(id,event_id,endpoint_id,target_url,endpoint_revision,selection_id)
 VALUES($1,$2,$3,$4,$5,$6)`, platform.UUID(), id, ep.ID, ep.URL, ep.Revision, ep.Selection); err != nil {
				return out, err
			}
		}
		out.ID = id
	}
	out.Deliveries, err = listEventDeliveries(ctx, tx, out.ID)
	if err != nil {
		return out, err
	}
	action := "event.accept"
	if only != "" {
		action = "event.test"
	} else if out.Replayed {
		action = "event.duplicate"
	}
	return out, s.mutation(ctx, tx, action, out.ID)
}
