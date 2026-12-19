package server

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type startRegressionInput struct {
	Revision string `json:"revision"`
}

func (s *service) regressionHTTP(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	run := chi.URLParam(r, "run")
	var out regressionReport
	var err error
	switch {
	case run == "":
		var in startRegressionInput
		if !decodeCase(w, r, &in, 1024) {
			return
		}
		out, err = s.regression(r.Context(), id, "", in.Revision, 0, false)
	case r.Method == http.MethodPost:
		var b regressionBatch
		if !decodeCase(w, r, &b, 1024) {
			return
		}
		out, err = s.runRegressionBatch(r.Context(), id, run, b)
	default:
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			offset, err = strconv.Atoi(raw)
			if err != nil || offset < 0 {
				platform.Problem(w, 400, "Invalid result offset")
				return
			}
		}
		out, err = s.regression(r.Context(), id, run, "", offset, r.Method == http.MethodDelete)
	}
	s.writeBundleResult(w, r, out, 200, err)
}
