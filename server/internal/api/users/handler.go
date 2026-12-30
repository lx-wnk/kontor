// Package users serves who has signed in to Kontor and who holds the admin role.
package users

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

// Handler serves /api/users.
type Handler struct {
	users repo.UserRepo
	audit repo.AuditEventRepo // may be nil: nothing is recorded then
}

// NewHandler creates a users Handler.
func NewHandler(users repo.UserRepo, audit repo.AuditEventRepo) *Handler {
	return &Handler{users: users, audit: audit}
}

// Mount registers the routes on r, all of them behind requireAdmin: the list
// names other people.
func (h *Handler) Mount(r chi.Router, requireAdmin func(http.Handler) http.Handler) {
	admins := r.With(requireAdmin)
	admins.Get("/api/users", apierr.ErrorMiddleware(h.list))
	admins.Patch("/api/users/{id}", apierr.ErrorMiddleware(h.patch))
}

type userView struct {
	ID          string `json:"id"`
	Login       string `json:"login"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
}

func toView(u *ent.User) userView {
	return userView{ID: u.ID, Login: u.ProviderLogin, DisplayName: u.DisplayName, IsAdmin: u.IsAdmin}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	rows, err := h.users.List(r.Context())
	if err != nil {
		return err
	}
	out := make([]userView, len(rows))
	for i, u := range rows {
		out[i] = toView(u)
	}
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		IsAdmin *bool `json:"isAdmin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.IsAdmin == nil {
		return apierr.NewAppError(http.StatusBadRequest, "isAdmin is required")
	}
	u, err := h.users.SetAdmin(r.Context(), chi.URLParam(r, "id"), *body.IsAdmin)
	if errors.Is(err, repo.ErrLastAdmin) {
		return apierr.NewAppError(http.StatusConflict, repo.ErrLastAdmin.Error())
	}
	if ent.IsNotFound(err) {
		return apierr.NewAppError(http.StatusNotFound, "user not found")
	}
	if err != nil {
		return err
	}
	h.record(r, u)
	apierr.WriteJSON(w, http.StatusOK, toView(u))
	return nil
}

// record runs after the change took effect, so a failed write is only logged.
func (h *Handler) record(r *http.Request, u *ent.User) {
	if h.audit == nil {
		return
	}
	by := auth.PayloadOrBypass(r.Context()).Sub
	if err := h.audit.RecordAudit(context.WithoutCancel(r.Context()), &by, repo.AdminAuditAction(u.IsAdmin), "user:"+u.ID, map[string]any{"login": u.ProviderLogin}); err != nil {
		slog.Warn("users: audit write failed", "user", u.ID, "err", err)
	}
}
