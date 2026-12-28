// Package updates serves the release check and the in-place update.
package updates

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/update"
)

// Handler serves /api/update. restart runs the same safety check as POST
// /api/admin/restart and relaunches once the new version is in place.
type Handler struct {
	checker *update.Checker
	restart func(context.Context) error
}

func New(c *update.Checker, restart func(context.Context) error) *Handler {
	return &Handler{checker: c, restart: restart}
}

func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/update", h.status(false))
	r.Post("/api/update/check", h.status(true))
	r.Post("/api/update/apply", h.apply)
	r.Post("/api/update/cancel", h.cancel)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) status(force bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.checker.Status(r.Context(), force))
	}
}

// apply takes nothing from the request: it can only install the release the
// checker found on GitHub, verified against that release's checksums.txt. It
// answers at once; GET /api/update reports the progress.
func (h *Handler) apply(w http.ResponseWriter, _ *http.Request) {
	if err := h.checker.Start(h.restart); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (h *Handler) cancel(w http.ResponseWriter, _ *http.Request) {
	if !h.checker.Cancel() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "nothing to cancel: no update runs, or it is already being installed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}
