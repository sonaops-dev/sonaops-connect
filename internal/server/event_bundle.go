package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/webhook"
)

// The offline format intentionally cannot represent local identities or grants.
type eventTypeBundle struct {
	APIVersion string          `json:"api_version"`
	Kind       string          `json:"kind"`
	Key        string          `json:"key"`
	Version    string          `json:"version"`
	Schema     contract.Schema `json:"schema"`
}

func (s *service) mountEventAdmin(r chi.Router) {
	r.Post("/event-types", s.webhookAvailable(s.createEventType))
	r.Put("/event-types/{id}/grants", s.webhookAvailable(s.grantEventType))
	r.Get("/event-types/{id}/bundle", s.webhookAvailable(s.exportEventType))
	r.Post("/event-types/import", s.webhookAvailable(s.importEventType))
}

func (s *service) exportEventType(w http.ResponseWriter, r *http.Request) {
	t, err := s.webhooks.Type(r.Context(), chi.URLParam(r, "id"))
	s.deliveryResult(w, r, eventTypeBundle{APIVersion: contract.BundleVersion, Kind: "EventType", Key: t.Key, Version: t.Version, Schema: t.Schema}, http.StatusOK, err)
}

func (s *service) importEventType(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Bundle   eventTypeBundle `json:"bundle"`
		SourceID string          `json:"source_id"`
		GroupID  string          `json:"group_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	b := in.Bundle
	if b.APIVersion != contract.BundleVersion || b.Kind != "EventType" {
		platform.Problem(w, 400, "Invalid event type bundle")
		return
	}
	t, err := s.webhooks.CreateType(r.Context(), webhook.EventTypeInput{Key: b.Key, Version: b.Version, Schema: b.Schema, SourceID: in.SourceID, GroupID: in.GroupID})
	s.deliveryResult(w, r, t, http.StatusCreated, err)
}
