package server

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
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
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, contract.MaxBundleBytes+2*contract.MaxSignedCases+4096))
	if err != nil || contract.DecodeDocument(raw, &in) != nil {
		platform.Problem(w, 400, "Invalid bundle document")
		return
	}
	result, err := s.planBundleImport(r.Context(), in)
	var report *bundleReport
	if errors.As(err, &report) {
		platform.JSON(w, http.StatusUnprocessableEntity, report)
		return
	}
	s.writeBundleResult(w, r, result, http.StatusCreated, err)
}

func (s *service) bundleChangeSets(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	kind := query.Get("kind")
	page, pageErr := positiveFilter(query.Get("page"), 1_000_000, 1)
	size, sizeErr := positiveFilter(query.Get("page_size"), 100, 10)
	if pageErr != nil || sizeErr != nil || (kind != "" && kind != "selected" && kind != "bundle" && kind != "rollback" && kind != "service") {
		s.writeBundleResult(w, r, nil, 0, bundleInputError("Invalid change set filters"))
		return
	}
	result, err := s.listAPIChangeSets(r.Context(), kind, page, size)
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (s *service) bundleChangeSet(w http.ResponseWriter, r *http.Request) {
	result, err := s.getAPIChangeSet(r.Context(), chi.URLParam(r, "id"))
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
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	platform.JSON(w, status, out)
}
