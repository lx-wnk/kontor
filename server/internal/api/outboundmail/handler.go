// Package outboundmail exposes the mail approval HTTP routes.
//
// Two auth models:
//   - MountIngress: bearer-token auth via McpAuthMiddleware (agent → dashboard).
//   - Mount and MountDecisions: JWT/same-origin auth (browser → dashboard).
package outboundmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
)

// Orchestrator is the subset of the pipeline orchestrator these routes need.
type Orchestrator interface {
	RequeueForUser(ctx context.Context, taskID, userPrompt string) (*ent.StageRun, error)
}

// Handler serves the outbound-mail HTTP routes.
type Handler struct {
	service      *mailapproval.Service
	mails        repo.OutboundMailRepo
	stageRuns    repo.StageRunRepo
	orchestrator Orchestrator
	broadcast    func(ctx context.Context, eventType, taskID string)
}

func NewHandler(
	service *mailapproval.Service,
	mails repo.OutboundMailRepo,
	stageRuns repo.StageRunRepo,
	orchestrator Orchestrator,
	broadcast func(ctx context.Context, eventType, taskID string),
) *Handler {
	return &Handler{
		service:      service,
		mails:        mails,
		stageRuns:    stageRuns,
		orchestrator: orchestrator,
		broadcast:    broadcast,
	}
}

// MountIngress registers the bearer-token-authed request endpoint (agent → dashboard).
// Caller must wrap the router group with mcp.McpAuthMiddleware.
func (h *Handler) MountIngress(r chi.Router) {
	r.Post("/api/outbound-mail/request", apierr.ErrorMiddleware(h.request))
}

// Mount registers the JWT-authed read endpoints (browser → dashboard).
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/outbound-mail", apierr.ErrorMiddleware(h.list))
	r.Get("/api/outbound-mail/{id}", apierr.ErrorMiddleware(h.get))
	r.Get("/api/outbound-mail/{id}/attachments/{index}", apierr.ErrorMiddleware(h.attachment))
}

// MountDecisions registers the routes that send or refuse a mail. The caller
// passes a router that demands a paired browser.
func (h *Handler) MountDecisions(r chi.Router) {
	r.Post("/api/outbound-mail/{id}/approve", apierr.ErrorMiddleware(h.approve))
	r.Post("/api/outbound-mail/{id}/reject", apierr.ErrorMiddleware(h.reject))
}

// ── agent ingress (bearer auth via McpAuthMiddleware) ────────────────────────

func (h *Handler) request(w http.ResponseWriter, r *http.Request) error {
	authInfo := mcp.AuthFromContext(r.Context())
	if authInfo == nil {
		return apierr.NewAppError(http.StatusUnauthorized, "unauthorized")
	}

	var body struct {
		StageRunID  string         `json:"stageRunId"`
		Application string         `json:"application"`
		DraftRef    map[string]any `json:"draftRef"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON")
	}
	if body.StageRunID == "" || body.Application == "" || len(body.DraftRef) == 0 {
		return apierr.NewAppError(http.StatusBadRequest, "stageRunId, application and draftRef are required")
	}

	// Scope check: stage-run keys may only act on their own run.
	if authInfo.StageRunID != "" && authInfo.StageRunID != body.StageRunID {
		return apierr.NewAppError(http.StatusForbidden, "key not issued for this stage run")
	}

	sr, err := h.stageRuns.GetByID(r.Context(), body.StageRunID)
	if err != nil {
		return apierr.NewAppError(http.StatusNotFound, "stage run not found")
	}

	mail, err := h.service.RequestSend(r.Context(), sr.TaskID, body.StageRunID, body.Application, body.DraftRef)
	if err != nil {
		switch {
		case errors.Is(err, mailapproval.ErrDraftUnusable):
			return apierr.NewAppError(http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, mailapproval.ErrDraftUnreadable):
			slog.WarnContext(r.Context(), "request_send: draft not read", "stageRunId", body.StageRunID, "err", err)
			return apierr.NewAppError(http.StatusUnprocessableEntity, mailapproval.ErrDraftUnreadable.Error())
		case errors.Is(err, mailapproval.ErrApplicationNotAttached):
			return apierr.NewAppError(http.StatusForbidden, err.Error())
		default:
			return fmt.Errorf("request_send: %w", err)
		}
	}

	safeBroadcast(h.broadcast, r.Context(), "outbound_mail_created", sr.TaskID)
	apierr.WriteJSON(w, http.StatusCreated, h.view(r.Context(), mail))
	return nil
}

// ── operator routes (JWT auth) ──────────────────────────────────────────────

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	taskID := r.URL.Query().Get("taskId")
	var rows []*ent.OutboundMail
	var err error
	if taskID != "" {
		rows, err = h.mails.ListByTask(r.Context(), taskID)
	} else {
		rows, err = h.mails.ListPending(r.Context())
	}
	if err != nil {
		return err
	}
	views := make([]mailViewDTO, 0, len(rows))
	for _, row := range rows {
		views = append(views, h.view(r.Context(), row))
	}
	apierr.WriteJSON(w, http.StatusOK, views)
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	row, err := h.mails.GetByID(r.Context(), id)
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, h.view(r.Context(), row))
	return nil
}

// attachment hands out a file an agent chose, so the browser may only save it.
func (h *Handler) attachment(w http.ResponseWriter, r *http.Request) error {
	index, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil {
		return apierr.ErrNotFound
	}
	name, data, err := h.service.Attachment(r.Context(), chi.URLParam(r, "id"), index)
	switch {
	case ent.IsNotFound(err), errors.Is(err, mailapproval.ErrAttachmentGone):
		return apierr.NewAppError(http.StatusNotFound, mailapproval.ErrAttachmentGone.Error())
	case errors.Is(err, mailapproval.ErrDraftUnreadable), errors.Is(err, mailapproval.ErrDraftUnusable):
		slog.WarnContext(r.Context(), "outbound-mail: attachment not read", "err", err)
		return apierr.NewAppError(http.StatusBadGateway, "the mail server did not hand out the attachment")
	case err != nil:
		return fmt.Errorf("attachment: %w", err)
	}
	name, _ = sanitize.Reveal(name, false)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	_, err = w.Write(data) // #nosec G705 -- saved as a file, never rendered: attachment, octet-stream, nosniff
	return err
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	userID := resolveUserID(r)

	row, err := h.service.Approve(r.Context(), id, userID)
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if errors.Is(err, mailapproval.ErrAlreadyDecided) {
		return apierr.NewAppError(http.StatusConflict, "mail already decided")
	}
	if err != nil {
		return fmt.Errorf("approve: %w", err)
	}

	h.maybeResume(r.Context(), row)
	safeBroadcast(h.broadcast, r.Context(), "outbound_mail_updated", row.TaskID)
	apierr.WriteJSON(w, http.StatusOK, h.view(r.Context(), row))
	return nil
}

func (h *Handler) reject(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	userID := resolveUserID(r)

	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	row, err := h.service.Reject(r.Context(), id, userID, body.Note)
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if errors.Is(err, mailapproval.ErrAlreadyDecided) {
		return apierr.NewAppError(http.StatusConflict, "mail already decided")
	}
	if err != nil {
		return fmt.Errorf("reject: %w", err)
	}

	h.maybeResume(r.Context(), row)
	safeBroadcast(h.broadcast, r.Context(), "outbound_mail_updated", row.TaskID)
	apierr.WriteJSON(w, http.StatusOK, h.view(r.Context(), row))
	return nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

func (h *Handler) maybeResume(ctx context.Context, mail *ent.OutboundMail) {
	allDone, err := h.service.AllDecided(ctx, mail.StageRunID)
	if err != nil || !allDone {
		return
	}
	prompt, err := h.service.BuildResumePrompt(ctx, mail.StageRunID)
	if err != nil {
		slog.Warn("outbound-mail: build resume prompt", "err", err)
		return
	}
	if _, err := h.orchestrator.RequeueForUser(ctx, mail.TaskID, prompt); err != nil {
		slog.Warn("outbound-mail: requeue for user", "task", mail.TaskID, "err", err)
	}
}

func resolveUserID(r *http.Request) string {
	payload, ok := auth.PayloadFromContext(r.Context())
	if ok && payload.Sub != "" {
		return payload.Sub
	}
	return auth.BypassUserID
}

// ── view DTOs ────────────────────────────────────────────────────────────────

type mailViewDTO struct {
	ID          string         `json:"id"`
	TaskID      string         `json:"taskId"`
	StageRunID  string         `json:"stageRunId"`
	ResourceID  string         `json:"resourceId"`
	Application string         `json:"application"`
	DraftRef    map[string]any `json:"draftRef"`
	Status      string         `json:"status"`
	Content     map[string]any `json:"content,omitempty"`
	// Hidden: characters that show as nothing were written out as \u{…}.
	Hidden         bool    `json:"hidden,omitempty"`
	HasAttachments bool    `json:"hasAttachments"`
	RequestedAt    string  `json:"requestedAt"`
	DecidedAt      *string `json:"decidedAt,omitempty"`
	DecidedBy      *string `json:"decidedBy,omitempty"`
	Note           *string `json:"note,omitempty"`
	SentMessageID  *string `json:"sentMessageId,omitempty"`
	Error          string  `json:"error,omitempty"`
}

// reveal returns fields with every hidden character written out: the operator
// decides on this text, and the mail that is sent keeps the characters.
func reveal(fields map[string]any) (map[string]any, bool) {
	out := make(map[string]any, len(fields))
	hidden := false
	for key, value := range fields {
		if text, ok := value.(string); ok {
			body := key == "text" || key == "html"
			if body {
				text = strings.ReplaceAll(text, "\r\n", "\n")
			}
			shown, found := sanitize.Reveal(text, body)
			value, hidden = shown, hidden || found
		}
		if list, ok := value.([]any); ok {
			shown := make([]any, len(list))
			for i, item := range list {
				shown[i] = item
				if fields, ok := item.(map[string]any); ok {
					var found bool
					shown[i], found = reveal(fields)
					hidden = hidden || found
				}
			}
			value = shown
		}
		out[key] = value
	}
	return out, hidden
}

func (h *Handler) view(ctx context.Context, m *ent.OutboundMail) mailViewDTO {
	content, hiddenContent := reveal(m.Content)
	draftRef, hiddenRef := reveal(m.DraftRef)
	v := mailViewDTO{
		ID:             m.ID,
		TaskID:         m.TaskID,
		StageRunID:     m.StageRunID,
		ResourceID:     m.ResourceID,
		Application:    h.service.ApplicationName(ctx, m.ResourceID),
		DraftRef:       draftRef,
		Status:         m.Status,
		Content:        content,
		Hidden:         hiddenContent || hiddenRef,
		HasAttachments: m.HasAttachments,
		RequestedAt:    m.RequestedAt.UTC().Format("2006-01-02T15:04:05Z"),
		DecidedBy:      m.DecidedBy,
		Note:           m.Note,
		SentMessageID:  m.SentMessageID,
		Error:          m.Error,
	}
	if m.DecidedAt != nil {
		s := m.DecidedAt.UTC().Format("2006-01-02T15:04:05Z")
		v.DecidedAt = &s
	}
	return v
}

func safeBroadcast(fn func(ctx context.Context, eventType, taskID string), ctx context.Context, event, taskID string) {
	if fn != nil {
		fn(ctx, event, taskID)
	}
}
