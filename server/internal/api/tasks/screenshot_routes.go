package tasks

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

// getScreenshot answers GET /api/tasks/{id}/screenshot with the newest picture of the task's running app.
func (h *Handler) getScreenshot(w http.ResponseWriter, r *http.Request) error {
	if h.screenshots == nil {
		return apierr.ErrNotFound
	}
	image, err := h.screenshots.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("tasks.getScreenshot: %w", err)
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	// #nosec G705 -- what an app drew, but sent as image/webp with nosniff, so no browser reads it as a page.
	_, err = w.Write(image)
	return err
}
