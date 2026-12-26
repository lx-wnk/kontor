package tasks

import (
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/apierr"
)

// getChanges answers GET /api/tasks/{id}/changes.
func (h *Handler) getChanges(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}

// getChangedFile answers GET /api/tasks/{id}/changes/file.
func (h *Handler) getChangedFile(http.ResponseWriter, *http.Request) error {
	return apierr.NewAppError(http.StatusNotImplemented, "not implemented yet")
}
