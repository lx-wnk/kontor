package tasks

import (
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/apierr"
)

// followUp answers POST /api/tasks/{id}/follow-up.
func (h *Handler) followUp(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}

// getPullRequest answers GET /api/tasks/{id}/pull-request.
func (h *Handler) getPullRequest(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}
