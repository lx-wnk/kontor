package projects

import (
	"errors"
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/folderdialog"
)

// ChooseFolders opens the system's folder dialog and answers with what the user picked,
// an empty list when they cancelled.
// POST /api/projects/choose-folders[?multiple=1]
func (h *Handler) ChooseFolders(w http.ResponseWriter, r *http.Request) error {
	if !h.bypassAuth { // with logins the caller may sit at another computer than the dialog
		return apierr.NewAppError(http.StatusForbidden, "The folder dialog is only available without logins.")
	}
	paths, err := folderdialog.Choose(r.Context(), r.URL.Query().Get("multiple") == "1")
	switch {
	case errors.Is(err, folderdialog.ErrBusy):
		return apierr.NewAppError(http.StatusConflict, err.Error())
	case errors.Is(err, folderdialog.ErrUnavailable):
		return apierr.NewAppError(http.StatusNotImplemented, err.Error())
	case err != nil:
		return err
	}
	if paths == nil {
		paths = []string{}
	}
	apierr.WriteJSON(w, http.StatusOK, map[string][]string{"paths": paths})
	return nil
}
