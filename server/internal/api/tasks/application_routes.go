package tasks

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

// MountApplications registers the route that decides which MCP applications,
// mailboxes included, a task may use. The caller passes a router that demands a
// paired browser: an agent must not hand itself a mailbox.
func (h *Handler) MountApplications(r chi.Router) {
	r.Post("/api/tasks/{id}/applications", apierr.ErrorMiddleware(h.setApplications))
}

// setApplications replaces the task's list. Runs read it when a stage starts, so
// one already running keeps what it was started with.
func (h *Handler) setApplications(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Applications *[]string `json:"applications"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	// Required, so that a body without it does not detach everything.
	if body.Applications == nil {
		return apierr.NewAppError(http.StatusBadRequest, "applications is required")
	}
	id := chi.URLParam(r, "id")
	task, err := h.taskRepo.GetByID(r.Context(), id)
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("tasks.setApplications: %w", err)
	}

	ids := []string{}
	for _, appID := range *body.Applications {
		if slices.Contains(ids, appID) {
			continue
		}
		if _, err := h.appRepo.GetByResourceID(r.Context(), appID); ent.IsNotFound(err) {
			if slices.Contains(task.Applications, appID) {
				continue // removed since it was attached
			}
			return apierr.NewAppError(http.StatusBadRequest, "applications: unknown application "+appID)
		} else if err != nil {
			return fmt.Errorf("tasks.setApplications: %w", err)
		}
		ids = append(ids, appID)
	}
	if _, err := h.taskRepo.Update(r.Context(), id, repo.UpdateTaskInput{Applications: &ids}); err != nil {
		return fmt.Errorf("tasks.setApplications: %w", err)
	}
	origin := repo.UIAuditOrigin(auth.PayloadOrBypass(r.Context()).Sub)
	meta := origin.Metadata()
	meta["from"], meta["to"] = task.Applications, ids
	if err := h.auditRepo.RecordTaskAudit(r.Context(), id, origin.UserID, repo.AuditActionTaskApplications, "task:"+id, meta); err != nil {
		slog.Warn("tasks.setApplications: audit write failed", "taskID", id, "err", err)
	}
	h.broadcastEnrichedUpdate(r.Context(), id)
	return h.getOne(w, r)
}
