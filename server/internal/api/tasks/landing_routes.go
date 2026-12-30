package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// MountLanding registers the routes that merge, publish or remove a task's work.
// The caller passes a router that demands a paired browser.
func (h *Handler) MountLanding(r chi.Router) {
	r.Post("/api/tasks/{id}/merge", apierr.ErrorMiddleware(h.mergeTask))
	r.Post("/api/tasks/{id}/pull-request", apierr.ErrorMiddleware(h.openPullRequest))
	r.Post("/api/tasks/{id}/pull-request/merge-approval", apierr.ErrorMiddleware(h.approvePullRequestMerge))
	r.Post("/api/tasks/{id}/discard", apierr.ErrorMiddleware(h.discardTask))
}

// landingRequest is the state the user was looking at. It is only compared.
type landingRequest struct {
	ExpectedHead     string `json:"expectedHead"`
	ExpectedRevision string `json:"expectedRevision"`
}

// landingReply is LandingReply in src/features/pipeline/taskWork.ts.
type landingReply struct {
	Outcome *taskwork.Outcome `json:"outcome"`
	Kept    []string          `json:"kept"`
}

func (h *Handler) mergeTask(w http.ResponseWriter, r *http.Request) error {
	return h.land(w, r, func(ctx context.Context, task *ent.Task, req landingRequest) error {
		result, err := h.orchestrator.MergeTask(ctx, task.ID, req.ExpectedHead)
		return replyLanding(ctx, w, task, result, err)
	})
}

func (h *Handler) openPullRequest(w http.ResponseWriter, r *http.Request) error {
	return h.land(w, r, func(ctx context.Context, task *ent.Task, req landingRequest) error {
		if err := h.orchestrator.OpenPullRequest(ctx, task.ID, req.ExpectedHead); err != nil {
			return err
		}
		return h.getOne(w, r)
	})
}

// approvePullRequestMerge approves the merge of the pull request the page showed,
// or takes the approval back.
func (h *Handler) approvePullRequestMerge(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		pipeline.MergeRequest
		Approve bool `json:"approve"`
	}
	return h.actOnTask(w, r, &req, func(ctx context.Context, task *ent.Task) error {
		var err error
		if req.Approve {
			err = h.orchestrator.ApprovePullRequestMerge(ctx, task.ID, req.MergeRequest)
		} else {
			err = h.orchestrator.WithdrawPullRequestMerge(ctx, task.ID)
		}
		if err != nil {
			return err
		}
		return h.getOne(w, r)
	})
}

func (h *Handler) discardTask(w http.ResponseWriter, r *http.Request) error {
	return h.land(w, r, func(ctx context.Context, task *ent.Task, req landingRequest) error {
		result, err := h.orchestrator.DiscardTask(ctx, task.ID, req.ExpectedHead, req.ExpectedRevision)
		return replyLanding(ctx, w, task, result, err)
	})
}

func (h *Handler) land(w http.ResponseWriter, r *http.Request, act func(context.Context, *ent.Task, landingRequest) error) error {
	var req landingRequest
	return h.actOnTask(w, r, &req, func(ctx context.Context, task *ent.Task) error { return act(ctx, task, req) })
}

// actOnTask decodes the request into req, runs act, tells the clients about the
// task and maps the errors the actions share.
func (h *Handler) actOnTask(w http.ResponseWriter, r *http.Request, req any, act func(context.Context, *ent.Task) error) error {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON")
	}
	task, err := h.taskRepo.GetByID(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("tasks.land: %w", err)
	}
	err = act(r.Context(), task)
	// After a failure too: a failed gh call is recorded on the task.
	h.broadcastEnrichedUpdate(r.Context(), task.ID)

	var refusal *taskwork.Refusal
	var remote *pipeline.RemoteError
	switch {
	case errors.As(err, &refusal):
		return jsonReply(w, http.StatusConflict, refusal)
	case errors.As(err, &remote):
		return apierr.NewAppError(http.StatusBadGateway, remote.Message)
	case err != nil:
		return fmt.Errorf("tasks.land: %w", err)
	}
	return nil
}

func replyLanding(ctx context.Context, w http.ResponseWriter, task *ent.Task, result *pipeline.LandingResult, err error) error {
	if err != nil {
		return err
	}
	kept := result.Kept
	if kept == nil {
		kept = []string{}
	}
	return jsonReply(w, http.StatusOK, landingReply{Outcome: result.Outcome(ctx, task.Cwd), Kept: kept})
}
