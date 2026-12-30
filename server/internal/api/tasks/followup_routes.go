package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// maxFollowUpBody is well above the limits pipeline.FollowUpRequest checks.
const maxFollowUpBody = 1 << 20

// followUp answers POST /api/tasks/{id}/follow-up.
func (h *Handler) followUp(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	task, err := h.taskForGit(r)
	if err != nil {
		return err
	}
	var body pipeline.FollowUpRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFollowUpBody)).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid request body")
	}
	if err := body.Validate(); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, err.Error())
	}
	checks := ""
	if body.IncludeChecks {
		// The orchestrator decides, but loading the logs of a busy task would be for nothing.
		runs, err := h.srRepo.ListForTask(ctx, task.ID)
		if err != nil {
			return fmt.Errorf("follow-up: %w", err)
		}
		if refusal := taskwork.Check(ctx, task, nil, hasRunIn(runs, "pending", "running"), nil).FollowUp; refusal != nil {
			return jsonReply(w, http.StatusConflict, refusal)
		}
		pr, err := pipeline.LoadPullRequest(ctx, task)
		switch {
		case errors.Is(err, pipeline.ErrNoPullRequest):
			return jsonReply(w, http.StatusConflict, &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: "This task has no pull request."})
		case err != nil:
			return apierr.NewAppError(http.StatusBadGateway, err.Error())
		case len(pr.Checks.Failed) == 0:
			return jsonReply(w, http.StatusConflict, &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: "The pull request has no failing checks."})
		}
		checks = pr.FailingChecks(ctx)
	}
	prompt, err := body.Prompt(checks)
	if err != nil {
		return apierr.NewAppError(http.StatusBadRequest, err.Error())
	}

	run, err := h.orchestrator.FollowUp(ctx, task.ID, prompt)
	var refusal *taskwork.Refusal
	switch {
	case errors.As(err, &refusal):
		return jsonReply(w, http.StatusConflict, refusal)
	case ent.IsNotFound(err):
		return apierr.ErrNotFound
	case err != nil:
		return fmt.Errorf("follow-up: %w", err)
	}
	h.broadcastEnrichedUpdate(ctx, task.ID)
	return jsonReply(w, http.StatusAccepted, toStageRunResponse(run))
}

// pullRequestReply is TaskPullRequest in src/features/pipeline/taskWork.ts.
type pullRequestReply struct {
	*pipeline.PullRequest
	// MergeMethod is how the project merges approved pull requests, "" for never.
	MergeMethod string `json:"mergeMethod"`
}

// getPullRequest answers GET /api/tasks/{id}/pull-request.
func (h *Handler) getPullRequest(w http.ResponseWriter, r *http.Request) error {
	task, err := h.taskForGit(r)
	if err != nil {
		return err
	}
	pr, err := pipeline.LoadPullRequest(r.Context(), task)
	if errors.Is(err, pipeline.ErrNoPullRequest) {
		return apierr.NewAppError(http.StatusNotFound, "This task has no pull request.")
	}
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, err.Error())
	}
	for i, check := range pr.Checks.Failed {
		// A status is written by any program with access, and its URL becomes a link.
		if check.URL != nil && !isHTTPURL(*check.URL) {
			pr.Checks.Failed[i].URL = nil
		}
	}
	method, err := h.orchestrator.PullRequestMergeMethod(r.Context(), task)
	if err != nil {
		return err
	}
	return jsonReply(w, http.StatusOK, pullRequestReply{PullRequest: pr, MergeMethod: method})
}
