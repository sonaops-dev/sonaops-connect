package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

func (s *service) bundleExport(w http.ResponseWriter, r *http.Request) {
	var in bundleExportInput
	if !decode(w, r, &in) {
		return
	}
	result, err := s.exportBundle(r.Context(), in)
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (s *service) bundleImportPlan(w http.ResponseWriter, r *http.Request) {
	var in bundlePlanInput
	if !decode(w, r, &in, contract.MaxBundleBytes+4096) {
		return
	}
	result, err := s.planBundleImport(r.Context(), in)
	s.writeBundleResult(w, r, result, http.StatusCreated, err)
}

func (s *service) bundleChangeSets(w http.ResponseWriter, r *http.Request) {
	result, err := s.listBundleChangeSets(r.Context())
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (s *service) bundleChangeSet(w http.ResponseWriter, r *http.Request) {
	result, err := s.getBundleChangeSet(r.Context(), chi.URLParam(r, "id"))
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (s *service) bundleChangeSetPublish(w http.ResponseWriter, r *http.Request) {
	var in bundlePublishInput
	if !decode(w, r, &in) {
		return
	}
	result, err := s.publishBundleChangeSet(r.Context(), chi.URLParam(r, "id"), in)
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (s *service) writeBundleResult(w http.ResponseWriter, r *http.Request, out any, status int, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, status, out)
}
