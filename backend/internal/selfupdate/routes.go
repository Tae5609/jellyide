package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

// RegisterRoutes mounts the admin endpoints under /admin/app:
//
//	GET  /admin/app           status
//	POST /admin/app/check     refresh the latest release, returns status
//	POST /admin/app/update    {"force": bool}: install and restart (202)
//	POST /admin/app/rollback  back to the image version and restart (202)
func RegisterRoutes(r *mux.Router, m *Manager, requireAdmin func(http.Handler) http.Handler) {
	sub := r.PathPrefix("/admin/app").Subrouter()
	sub.Use(requireAdmin)
	sub.HandleFunc("", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, m.Status())
	}).Methods(http.MethodGet)

	sub.HandleFunc("/check", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		// A failed check is reported in the status (last_error).
		_, _ = m.Check(ctx)
		writeJSON(w, http.StatusOK, m.Status())
	}).Methods(http.MethodPost)

	sub.HandleFunc("/update", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Force bool `json:"force"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req)
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		err := m.StartUpdate(ctx, req.Force)
		switch {
		case err == nil:
			writeJSON(w, http.StatusAccepted, m.Status())
		case errors.Is(err, ErrBusy), errors.Is(err, ErrUpToDate):
			writeError(w, http.StatusConflict, err)
		case errors.Is(err, ErrUnsupported):
			writeError(w, http.StatusBadRequest, err)
		default:
			writeError(w, http.StatusBadGateway, err)
		}
	}).Methods(http.MethodPost)

	sub.HandleFunc("/rollback", func(w http.ResponseWriter, _ *http.Request) {
		err := m.Rollback()
		switch {
		case err == nil:
			writeJSON(w, http.StatusAccepted, m.Status())
		case errors.Is(err, ErrBusy), errors.Is(err, ErrNoRollback):
			writeError(w, http.StatusConflict, err)
		case errors.Is(err, ErrUnsupported):
			writeError(w, http.StatusBadRequest, err)
		default:
			writeError(w, http.StatusInternalServerError, err)
		}
	}).Methods(http.MethodPost)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
