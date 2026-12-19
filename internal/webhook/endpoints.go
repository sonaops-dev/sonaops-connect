package webhook

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type Endpoint struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	DeveloperID   string    `json:"developer_id"`
	URL           string    `json:"url"`
	EventTypeIDs  []string  `json:"event_type_ids"`
	Revision      int64     `json:"revision"`
	Verified      bool      `json:"verified"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	RotatedAt     time.Time `json:"rotated_at"`
}
type EndpointInput struct {
	ApplicationID string `json:"application_id"`
	EndpointUpdate
}
type EndpointUpdate struct {
	URL          string   `json:"url"`
	EventTypeIDs []string `json:"event_type_ids"`
}
type Credential struct {
	Endpoint Endpoint `json:"endpoint"`
	Secret   string   `json:"secret"`
}

const endpointSelect = `SELECT ep.id::text,ep.application_id::text,a.developer_id::text,ep.url,
 ARRAY(SELECT g.event_type_id::text FROM management.event_selections s
 JOIN management.event_grants g ON g.id=s.grant_id WHERE s.endpoint_id=ep.id ORDER BY g.event_type_id),
 ep.revision,ep.verified,ep.enabled,ep.created_at,ep.rotated_at
 FROM management.event_endpoints ep JOIN management.applications a ON a.id=ep.application_id`

func readEndpoint(row pgx.Row) (Endpoint, error) {
	var ep Endpoint
	err := row.Scan(&ep.ID, &ep.ApplicationID, &ep.DeveloperID, &ep.URL, &ep.EventTypeIDs, &ep.Revision, &ep.Verified, &ep.Enabled, &ep.CreatedAt, &ep.RotatedAt)
	return ep, databaseError(err)
}

func (s *Service) Endpoints(ctx context.Context, dev string) ([]Endpoint, error) {
	rows, err := s.db.Query(ctx, endpointSelect+` WHERE $1::text='' OR a.developer_id=nullif($1,'')::uuid ORDER BY ep.created_at DESC`, dev)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Endpoint{}
	for rows.Next() {
		ep, err := readEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (s *Service) Endpoint(ctx context.Context, id string) (Endpoint, error) {
	if !platform.IsUUID(id) {
		return Endpoint{}, ErrInvalid
	}
	return readEndpoint(s.db.QueryRow(ctx, endpointSelect+" WHERE ep.id=$1", id))
}

func (s *Service) key(id string) (string, string, []byte, error) {
	version, key := platform.UUID(), platform.GenerateUpstreamKey()
	defer clear(key)
	sealed, err := platform.SealAuthSecret(s.masterKey, id, "", version, "webhook-delivery-signing", key)
	return version, "whsec_" + base64.StdEncoding.EncodeToString(key), sealed, err
}

// Select only published versions explicitly granted to this developer.
// A removed grant destroys the selection; re-grant does not opt anyone in.
func selectEvents(ctx context.Context, tx pgx.Tx, dev, id string, types []string) error {
	if !validIDs(types, 128) {
		return ErrInvalid
	}
	_, err := tx.Exec(ctx, `DELETE FROM management.event_selections s USING management.event_grants g
 WHERE s.endpoint_id=$1 AND g.id=s.grant_id AND NOT(g.event_type_id=ANY($2::uuid[]))`, id, types)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.event_selections(endpoint_id,grant_id)
 SELECT $1,g.id FROM management.event_grants g JOIN management.event_types t ON t.id=g.event_type_id
 WHERE g.developer_id=$2 AND t.published AND t.id=ANY($3::uuid[]) ON CONFLICT DO NOTHING`, id, dev, types)
	if err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM management.event_selections WHERE endpoint_id=$1", id).Scan(&count); err != nil {
		return err
	}
	if count != len(types) {
		return ErrDenied
	}
	return nil
}

func (s *Service) CreateEndpoint(ctx context.Context, dev string, input EndpointInput) (Credential, error) {
	var out Credential
	url, err := s.policy.target(input.URL)
	if err != nil || !platform.IsUUID(input.ApplicationID) || !platform.IsUUID(dev) {
		return out, ErrInvalid
	}
	id := platform.UUID()
	keyID, secret, sealed, err := s.key(id)
	if err != nil {
		return out, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	row, err := tx.Exec(ctx, `INSERT INTO management.event_endpoints(id,application_id,url,credential_id,credential_ciphertext)
 SELECT $1,a.id,$3,$4,$5 FROM management.applications a JOIN management.developers d ON d.id=a.developer_id
 WHERE a.id=$2 AND a.developer_id=$6 AND d.enabled AND a.enabled`, id, input.ApplicationID, url.String(), keyID, sealed, dev)
	if err != nil {
		return out, databaseError(err)
	}
	if row.RowsAffected() != 1 {
		return out, ErrDenied
	}
	if err := selectEvents(ctx, tx, dev, id, input.EventTypeIDs); err != nil {
		return out, err
	}
	ep, err := readEndpoint(tx.QueryRow(ctx, endpointSelect+" WHERE ep.id=$1", id))
	if err != nil {
		return out, err
	}
	if err := s.mutation(ctx, tx, "event.endpoint.create", id); err != nil {
		return out, err
	}
	out.Endpoint, out.Secret = ep, secret
	// A pending endpoint must still return the only copy of its signing secret.
	if verified, err := s.verify(ctx, dev, id); err == nil {
		out.Endpoint = verified
	}
	return out, nil
}

func (s *Service) ChangeEndpoint(ctx context.Context, dev, id, action string, in EndpointUpdate) (Credential, error) {
	var out Credential
	if !platform.IsUUID(dev) || !platform.IsUUID(id) {
		return out, ErrInvalid
	}
	if action == "verify" {
		ep, err := s.verify(ctx, dev, id)
		out.Endpoint = ep
		return out, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	ep, err := readEndpoint(tx.QueryRow(ctx, endpointSelect+" WHERE ep.id=$1 AND a.developer_id=$2 FOR UPDATE OF ep", id, dev))
	if err != nil {
		return out, err
	}
	var changed bool
	switch action {
	case "pause", "resume":
		if action == "resume" && !ep.Verified {
			return out, ErrConflict
		}
		_, err = tx.Exec(ctx, "UPDATE management.event_endpoints SET enabled=$2 WHERE id=$1", id, action == "resume")
	case "rotate":
		var keyID string
		var sealed []byte
		keyID, out.Secret, sealed, err = s.key(id)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE management.event_endpoints SET credential_id=$2,credential_ciphertext=$3,rotated_at=now() WHERE id=$1`, id, keyID, sealed)
		}
	case "update":
		url, parseErr := s.policy.target(in.URL)
		if parseErr != nil {
			return out, ErrInvalid
		}
		if err := selectEvents(ctx, tx, dev, id, in.EventTypeIDs); err != nil {
			return out, err
		}
		changed = url.String() != ep.URL
		if changed {
			_, err = tx.Exec(ctx, `UPDATE management.event_endpoints SET url=$2,revision=revision+1,verified=false,enabled=false WHERE id=$1`, id, url.String())
		}
	default:
		return out, ErrInvalid
	}
	if err != nil {
		return Credential{}, databaseError(err)
	}
	out.Endpoint, err = readEndpoint(tx.QueryRow(ctx, endpointSelect+" WHERE ep.id=$1", id))
	if err != nil {
		return Credential{}, err
	}
	if err := s.mutation(ctx, tx, "event.endpoint."+action, id); err != nil {
		return Credential{}, err
	}
	if changed {
		if verified, err := s.verify(ctx, dev, id); err == nil {
			out.Endpoint = verified
		}
	}
	return out, nil
}

func (s *Service) verify(ctx context.Context, dev, id string) (Endpoint, error) {
	var ep Endpoint
	select {
	case s.challenges <- struct{}{}:
		defer func() { <-s.challenges }()
	default:
		return ep, ErrCapacity
	}
	var address, keyID string
	var revision int64
	var sealed []byte
	err := s.db.QueryRow(ctx, `SELECT ep.url,ep.revision,ep.credential_id::text,ep.credential_ciphertext
 FROM management.event_endpoints ep JOIN management.applications a ON a.id=ep.application_id
 JOIN management.developers d ON d.id=a.developer_id WHERE ep.id=$1 AND d.id=$2 AND a.enabled AND d.enabled`, id, dev).Scan(&address, &revision, &keyID, &sealed)
	if err != nil {
		return ep, databaseError(err)
	}
	key, err := platform.OpenAuthSecret(s.masterKey, id, "", keyID, "webhook-delivery-signing", sealed)
	if err != nil {
		return ep, err
	}
	defer clear(key)
	if !s.challenge(ctx, address, key) {
		return ep, ErrConflict
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return ep, err
	}
	defer tx.Rollback(ctx)
	row, err := tx.Exec(ctx, `UPDATE management.event_endpoints SET verified=true,enabled=CASE WHEN verified THEN enabled ELSE true END
 WHERE id=$1 AND url=$2 AND revision=$3 AND credential_id=$4`, id, address, revision, keyID)
	if err != nil {
		return ep, err
	}
	if row.RowsAffected() != 1 {
		return ep, ErrConflict
	}
	ep, err = readEndpoint(tx.QueryRow(ctx, endpointSelect+" WHERE ep.id=$1", id))
	if err != nil {
		return ep, err
	}
	return ep, s.mutation(ctx, tx, "event.endpoint.verify", id)
}

func (s *Service) challenge(parent context.Context, address string, key []byte) bool {
	url, err := s.policy.target(address)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	nonce := platform.UUID()
	body, _ := json.Marshal(map[string]string{"type": "webhook.challenge", "challenge": nonce})
	request, err := signedPost(ctx, url.String(), platform.UUID(), body, key)
	if err != nil {
		return false
	}
	response, err := s.client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1025))
	if err != nil || len(raw) > 1024 {
		return false
	}
	value, err := contract.DecodeJSON(raw)
	fields, ok := value.(map[string]any)
	return err == nil && ok && len(fields) == 1 && fields["challenge"] == nonce
}
