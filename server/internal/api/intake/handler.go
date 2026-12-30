// Package intake serves the rules that turn new mails and tickets into tasks.
package intake

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/intake"
	"github.com/lx-wnk/kontor/server/internal/pairing"
)

// Handler serves /api/intake.
type Handler struct{ svc *intake.Service }

func NewHandler(svc *intake.Service) *Handler { return &Handler{svc: svc} }

// Mount registers the routes. r must run pairing.Handler.Recognize.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/intake", apierr.ErrorMiddleware(h.list))
	r.Post("/api/intake/rules", apierr.ErrorMiddleware(h.save))
	r.Patch("/api/intake/rules/{id}", apierr.ErrorMiddleware(h.save))
	r.Delete("/api/intake/rules/{id}", apierr.ErrorMiddleware(h.delete))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	rules, err := h.svc.List(r.Context())
	if err != nil {
		return err
	}
	sources, err := h.svc.Sources(r.Context())
	if err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"rules": rules, "sources": sources})
	return nil
}

// save creates a rule, or replaces the one in the path. Without a login any
// local process could otherwise make itself one and read a mailbox through the
// tasks, so it takes a paired browser. Removing a rule does not.
func (h *Handler) save(w http.ResponseWriter, r *http.Request) error {
	if !pairing.Confirmed(r.Context()) {
		return apierr.NewAppError(http.StatusUnauthorized, pairing.Unpaired)
	}
	var rule intake.Rule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	rule.ID, rule.UserID = chi.URLParam(r, "id"), auth.PayloadOrBypass(r.Context()).Sub
	saved, err := h.svc.Save(r.Context(), rule)
	if err != nil {
		return ruleError(err)
	}
	apierr.WriteJSON(w, http.StatusOK, saved)
	return nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) error {
	if err := h.svc.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		return ruleError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func ruleError(err error) error {
	switch {
	case errors.Is(err, intake.ErrInvalidRule):
		return apierr.NewAppError(http.StatusBadRequest, err.Error())
	case errors.Is(err, intake.ErrRuleNotFound):
		return apierr.NewAppError(http.StatusNotFound, err.Error())
	default:
		return err
	}
}
