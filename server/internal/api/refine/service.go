package refine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/refine"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// ConfirmDeps are the subset of Deps required by Confirm.
type ConfirmDeps struct {
	Turns     repo.RefinementTurnRepo
	Tasks     repo.TaskRepo
	StageRuns repo.StageRunRepo
	Advance   func(ctx context.Context, taskID string) error
	// Revoke invalidates the concept stage run's MCP credentials once it is
	// marked done — its agent is gone by then. Nil disables revocation; a
	// failure logs and never blocks confirmation.
	Revoke func(ctx context.Context, stageRunID string) error
	Audit  repo.AuditEventRepo
	Origin repo.AuditOrigin
	// Runner tells whether a refinement is still running. Nil skips that check.
	Runner *refine.Runner
}

// ErrNotApprovable is returned when a spec cannot be approved in the current
// state: the task has left the backlog, its refinement is still running, or its
// source branch is taken.
var ErrNotApprovable = errors.New("spec cannot be approved")

// RequireBacklog returns an error naming the stage unless the task is in the
// backlog, the only stage where a spec can be refined or approved.
func RequireBacklog(task *ent.Task) error {
	if task.CurrentStage != "backlog" {
		return fmt.Errorf("the task is in stage %s, not backlog", task.CurrentStage)
	}
	return nil
}

// confirmMu makes the checks in freezeConcept and the stage move one step, so
// that of two approvals at the same time only one passes.
var confirmMu sync.Mutex

// Confirm freezes the concept from refinement turns onto the task and advances
// it past the backlog stage. It is the shared implementation called by both
// the REST handler and the MCP approve_spec tool.
// Returns the updated task on success, or ErrNotApprovable.
func Confirm(ctx context.Context, d ConfirmDeps, taskID string) (*ent.Task, error) {
	stageRunID, err := freezeConcept(ctx, d, taskID)
	if err != nil {
		return nil, err
	}
	if d.Audit != nil {
		meta := d.Origin.Metadata()
		if stageRunID != "" {
			meta["stageRunId"] = stageRunID
		}
		if err := d.Audit.RecordTaskAudit(ctx, taskID, d.Origin.UserID, repo.AuditActionSpecApproved, "task:"+taskID, meta); err != nil {
			slog.Warn("refine: audit spec_approved failed", "task", taskID, "stageRun", stageRunID, "err", err)
		}
	}
	if d.Advance != nil {
		_ = d.Advance(ctx, taskID)
	}

	return d.Tasks.GetByID(ctx, taskID)
}

// freezeConcept moves a backlog task to ready with its concept and closes the
// backlog stage run, whose ID it returns ("" without one).
func freezeConcept(ctx context.Context, d ConfirmDeps, taskID string) (string, error) {
	confirmMu.Lock()
	defer confirmMu.Unlock()

	task, err := d.Tasks.GetByID(ctx, taskID)
	if err != nil {
		return "", err
	}
	if err := RequireBacklog(task); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotApprovable, err)
	}
	if d.Runner != nil && d.Runner.IsRunning(taskID) {
		return "", fmt.Errorf("%w: the refinement is still running", ErrNotApprovable)
	}

	ready := "ready"
	update := repo.UpdateTaskInput{CurrentStage: &ready}
	if d.Turns != nil {
		if turns, err := d.Turns.ListForTask(ctx, taskID, 0); err == nil {
			if concept, ok := refine.ExtractConcept(turns); ok {
				if meta := concept.Metadata(); len(meta) > 0 {
					update.Metadata = meta
				}
				if concept.RefinedTitle != "" {
					update.Title = &concept.RefinedTitle
				}
				if concept.SourceBranch != "" {
					n, err := d.Tasks.CountActiveBySourceBranch(ctx, concept.SourceBranch, taskID)
					if err != nil {
						return "", err
					}
					if n > 0 {
						return "", fmt.Errorf("%w: source_branch %q already in use by another active task", ErrNotApprovable, concept.SourceBranch)
					}
					if held, gErr := worktree.BranchCheckedOutAt(ctx, task.Cwd, concept.SourceBranch); gErr == nil && held != "" {
						return "", fmt.Errorf("%w: source_branch %q already checked out at %s", ErrNotApprovable, concept.SourceBranch, held)
					}
					update.SourceBranch = &concept.SourceBranch
				}
				if concept.TargetBranch != "" {
					update.TargetBranch = &concept.TargetBranch
				}
			}
		}
	}

	phase := "confirmed"
	if _, err := d.Turns.Create(ctx, repo.CreateTurnInput{
		TaskID:  taskID,
		Role:    "assistant",
		Content: "confirmed",
		Phase:   &phase,
	}); err != nil {
		return "", err
	}

	var stageRunID string
	if d.StageRuns != nil {
		now := time.Now()
		done := "done"
		if sr, err := d.StageRuns.GetLatestByTaskAndStage(ctx, taskID, "backlog"); err == nil && sr != nil {
			stageRunID = sr.ID
			_, _ = d.StageRuns.Update(ctx, sr.ID, repo.UpdateStageRunInput{
				Status:  &done,
				EndedAt: &now,
			})
			if d.Revoke != nil {
				if rerr := d.Revoke(ctx, sr.ID); rerr != nil {
					slog.Warn("refine: revoking stage-run credentials failed", "stageRun", sr.ID, "err", rerr)
				}
			}
		}
	}
	// The task update is the load-bearing write (stage move + concept freeze);
	// fail loudly rather than advancing a task whose spec never landed.
	if _, err := d.Tasks.Update(ctx, taskID, update); err != nil {
		return "", fmt.Errorf("confirm: apply concept to task: %w", err)
	}
	return stageRunID, nil
}
