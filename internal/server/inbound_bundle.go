package server

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type inboundPreview struct {
	Key                string `json:"key"`
	Path               string `json:"path"`
	UpstreamID         string `json:"upstream_id"`
	CredentialRequired bool   `json:"credential_required"`
}

func (s *service) inboundBundle(ctx context.Context, id string) (contract.InboundBundle, error) {
	var out contract.InboundBundle
	if !platform.IsUUID(id) {
		return out, bundleInputError("Invalid endpoint ID")
	}
	if err := s.requireResource(ctx, "inbound:read", "inbound_endpoint", id); err != nil {
		return out, err
	}
	var endpoint contract.InboundEndpoint
	if err := s.DB.QueryRow(ctx, `SELECT u.identifier,r.definition FROM management.inbound_endpoints e
 JOIN management.inbound_revisions r ON r.id=e.published_revision
 JOIN management.upstreams u ON u.id=e.upstream_id WHERE e.id=$1`, id).Scan(&out.UpstreamIdentifier, &endpoint); err != nil {
		return out, err
	}
	if err := s.requireResource(ctx, "upstreams:read", "upstream", endpoint.UpstreamID); err != nil {
		return contract.InboundBundle{}, err
	}
	out.APIVersion = contract.BundleVersion
	out.Kind = contract.InboundBundleKind
	out.Definition = endpoint.InboundDefinition
	return out, nil
}

func (s *service) resolveInbound(ctx context.Context, b contract.InboundBundle, apply bool) (inboundPreview, inboundID, error) {
	var preview inboundPreview
	var result inboundID
	if b.APIVersion != contract.BundleVersion || b.Kind != contract.InboundBundleKind || b.UpstreamIdentifier == "" {
		return preview, result, bundleInputError("Invalid inbound bundle format")
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		draft := contract.InboundEndpoint{InboundDefinition: b.Definition}
		if err := tx.QueryRow(ctx, "SELECT id::text FROM management.upstreams WHERE identifier=$1 FOR SHARE", b.UpstreamIdentifier).Scan(&draft.UpstreamID); err != nil {
			return err
		}
		if err := requireLockedResource(ctx, tx, "upstreams:read", "upstream", draft.UpstreamID); err != nil {
			return err
		}
		id := platform.UUID()
		if _, _, err := draft.Compile(id); err != nil {
			return bundleInputError(err.Error())
		}
		var conflict bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM management.inbound_endpoints WHERE key=$1 OR path=$2)", draft.Key, draft.Path).Scan(&conflict); err != nil {
			return err
		}
		if conflict {
			return releaseFault{"An endpoint already owns the key or path"}
		}
		preview = inboundPreview{draft.Key, draft.Path, draft.UpstreamID, true}
		if !apply {
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO management.inbound_endpoints(id,upstream_id,key,path,draft,enabled) VALUES($1,$2,$3,$4,$5,false)`, id, draft.UpstreamID, draft.Key, draft.Path, draft); err != nil {
			return err
		}
		result.ID = id
		return audit(ctx, tx, "inbound.imported", id)
	})
	return preview, result, err
}

func (s *service) exportInboundBundle(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.inboundBundle(r.Context(), id)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) previewInboundBundle(w http.ResponseWriter, r *http.Request) {
	var b contract.InboundBundle
	if !decode(w, r, &b) {
		return
	}
	out, _, err := s.resolveInbound(r.Context(), b, false)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) importInboundBundle(w http.ResponseWriter, r *http.Request) {
	var b contract.InboundBundle
	if !decode(w, r, &b) {
		return
	}
	_, out, err := s.resolveInbound(r.Context(), b, true)
	s.writeBundleResult(w, r, out, 201, err)
}
