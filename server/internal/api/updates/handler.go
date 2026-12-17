// Package updates serves the release check and the in-place update.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/update"
)

// Handler serves /api/update. restart runs the same safety check and relaunch
// as POST /api/admin/restart once the new binary is in place.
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
// checker found on GitHub, verified against that release's checksums.txt.
func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	version, err := h.checker.Apply(r.Context())
	switch {
	case errors.Is(err, update.ErrNotApplicable):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	case err != nil:
		slog.Warn("update failed", "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	slog.Info("updated the kontor binary, restarting", "version", version)
	if err := h.restart(r.Context()); err != nil {
		// The new binary is in place and runs at the next start.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "installed " + version + ", but restart refused: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "restarting", "version": version})
}
