package tasks

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
)

// MountLanding registers the routes that merge, publish or remove a task's work.
// The caller passes a router that demands a paired browser.
func (h *Handler) MountLanding(r chi.Router) {
	r.Post("/api/tasks/{id}/merge", apierr.ErrorMiddleware(h.mergeTask))
	r.Post("/api/tasks/{id}/pull-request", apierr.ErrorMiddleware(h.openPullRequest))
	r.Post("/api/tasks/{id}/discard", apierr.ErrorMiddleware(h.discardTask))
}

func (h *Handler) mergeTask(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}

func (h *Handler) openPullRequest(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}

func (h *Handler) discardTask(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}
