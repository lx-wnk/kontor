// Package questions implements the browser-facing endpoint that answers an
// AskUserQuestion call held by heldquestion.Broker.
package questions

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/askgate"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

const maxBodyBytes = 64 * 1024

// Resolver is the one method Handler needs from *heldquestion.Broker.
type Resolver interface {
	Resolve(id string, out heldquestion.Outcome) error
}

// Handler answers POST /api/questions/{id}.
type Handler struct{ resolver Resolver }

// New returns a Handler that delivers answers through resolver.
func New(resolver Resolver) *Handler { return &Handler{resolver: resolver} }

// Answer delivers the body, a heldquestion.Outcome, to the question named in
// the path. 400 for a body the question does not accept, 409 when nothing is
// held under that id any more (answered, lapsed or never held).
func (h *Handler) Answer(w http.ResponseWriter, r *http.Request) {
	var out heldquestion.Outcome
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&out); err != nil {
		apierr.JSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch err := h.resolver.Resolve(r.PathValue("id"), out); {
	case errors.Is(err, heldquestion.ErrInvalid):
		apierr.JSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, askgate.ErrNotPending):
		apierr.JSONError(w, http.StatusConflict, "question is no longer waiting for an answer")
	case err != nil:
		apierr.JSONError(w, http.StatusInternalServerError, err.Error())
	default:
		apierr.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}
