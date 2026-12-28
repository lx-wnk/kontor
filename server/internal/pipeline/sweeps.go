package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

// sweepAwaitingUserRuns reaps awaiting_user stage_runs whose agent process has
// died or whose wallclock time has exceeded the configured limit.
// allRunning is the prefetched slice of non-terminal runs from tick().
func (o *PipelineOrchestrator) sweepAwaitingUserRuns(ctx context.Context, allRunning []*ent.StageRun) error {
	timeoutSec := o.configCache.Number(ctx, awaitingUserTimeoutKey, defaultAwaitingUserTimeout)
	for _, run := range allRunning {
		if run.Status != "awaiting_user" {
			continue
		}
		// The user may have answered since the tick listed the run.
		run, err := o.opts.StageRunRepo.GetByID(ctx, run.ID)
		if err != nil || run.Status != "awaiting_user" {
			continue
		}
		task, err := o.opts.TaskRepo.GetByID(ctx, run.TaskID)
		if err != nil {
			continue
		}
		// The agent goes on working after it filed a request, so its budgets still apply.
		if !IsTerminalStage(task.CurrentStage) && o.enforceBudgets(ctx, task, run) {
			continue
		}
		// Only reap runs that had a live agent process which has since died.
		// Nil-PID runs are legitimate: backlog/ready WaitUser transitions never
		// spawn an agent, so IsPidAlive(0) == false must not trigger the reaper.
		if run.Pid != nil && !proc.IsPidAlive(*run.Pid) {
			slog.Warn("orchestrator: awaiting_user run has dead PID — reaping as failed",
				"runID", run.ID, "stage", run.Stage, "pid", *run.Pid)
			if _, locked, err := o.sweepApplyTransition(ctx, task, run, FailTransition{
				Reason: "awaiting_user reaper: stage agent exited while permissions pending",
			}); err != nil {
				slog.Error("sweepAwaitingUserRuns.applyTransition", "err", err)
			} else if !locked {
				slog.Debug("sweepAwaitingUserRuns: task locked by progressTask — deferring to next tick", "taskID", task.ID)
			}
			continue
		}
		// Only a live agent can busy-wait. A run whose agent already exited is
		// waiting for a human, and a human wait has no limit.
		if timeoutSec > 0 && run.Pid != nil {
			anchor := run.StartedAt
			if run.LastGrantAt != nil {
				anchor = run.LastGrantAt
			}
			if anchor != nil && time.Since(*anchor) > time.Duration(timeoutSec)*time.Second {
				timeoutPid := 0
				if run.Pid != nil {
					timeoutPid = *run.Pid
				}
				slog.Warn("orchestrator: awaiting_user run exceeded wallclock timeout — killing agent",
					"runID", run.ID, "pid", timeoutPid, "timeoutSec", timeoutSec)
				o.stopRun(ctx, run)
				fresh, _ := o.opts.StageRunRepo.GetByID(ctx, run.ID)
				if fresh != nil && fresh.Status == "awaiting_user" {
					elapsed := time.Since(*anchor).Seconds()
					if _, locked, err := o.sweepApplyTransition(ctx, task, fresh, FailTransition{
						Reason: fmt.Sprintf("awaiting_user timeout: ran %.0fs (limit %ds) — agent likely busy-waiting", elapsed, timeoutSec),
					}); err != nil {
						slog.Error("sweepAwaitingUserRuns.timeout.applyTransition", "err", err)
					} else if !locked {
						slog.Debug("sweepAwaitingUserRuns timeout: task locked by progressTask — deferring to next tick", "taskID", task.ID)
					}
				}
			}
		}
	}
	return nil
}

// sweepRequeueableRuns promotes requeued runs back to pending once their cooldown has elapsed.
func (o *PipelineOrchestrator) sweepRequeueableRuns(ctx context.Context) error {
	requeued, _ := o.opts.StageRunRepo.ListByStatus(ctx, cooldownStageRunStatuses...)
	now := time.Now()
	for _, run := range requeued {
		if run.NextRetryAt == nil || run.NextRetryAt.After(now) {
			continue
		}
		slog.Info("orchestrator: requeue cooldown elapsed — promoting to pending",
			"runID", run.ID, "stage", run.Stage, "retryCount", run.RetryCount)
		if _, err := o.opts.StageRunRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{
			IfStatus:         cooldownStageRunStatuses, // a cancel may have landed since the list
			Status:           strPtr("pending"),
			PIDClear:         true,
			StartedAtClear:   true,
			NextRetryAtClear: true,
			OutputClear:      true,
		}); err != nil && !ent.IsNotFound(err) {
			slog.Error("sweepRequeueableRuns.update", "runID", run.ID, "err", err)
		}
	}
	return nil
}

// sweepMailApprovals expires pending outbound mails whose timeout has elapsed
// and resumes the run when all mails for a stage run are decided.
func (o *PipelineOrchestrator) sweepMailApprovals(ctx context.Context, allRunning []*ent.StageRun) error {
	if o.opts.MailApprovalSweepFn == nil {
		return nil
	}
	timeout := time.Duration(o.configCache.Number(ctx, mailApprovalTimeoutKey, defaultMailApprovalTimeout)) * time.Second
	for _, run := range allRunning {
		if run.Status != "awaiting_user" {
			continue
		}
		allDone, prompt, err := o.opts.MailApprovalSweepFn(ctx, run.ID, timeout)
		if err != nil {
			slog.Warn("sweepMailApprovals", "runID", run.ID, "err", err)
			continue
		}
		if allDone && prompt != "" {
			if _, err := o.RequeueForUser(ctx, run.TaskID, prompt); err != nil {
				slog.Warn("sweepMailApprovals: requeue", "task", run.TaskID, "err", err)
			}
		}
	}
	return nil
}

// sweepOrphanRuns reaps four zombie modes:
//  1. Non-terminal stage_run whose parent task is parked (done/cancelled/on_hold).
//  2. on_hold stage_run with a dead PID.
//  3. pending stage_run stuck > 5 min without a PID.
//  4. running stage_run that started before this orchestrator process did and
//     has no live PID (see case 4 below for why a nil/zero PID alone isn't enough).
func (o *PipelineOrchestrator) sweepOrphanRuns(ctx context.Context, allRunning []*ent.StageRun) error {
	pendings, _ := o.opts.StageRunRepo.ListPending(ctx)
	requeued, _ := o.opts.StageRunRepo.ListByStatus(ctx, cooldownStageRunStatuses...)
	all := make([]*ent.StageRun, 0, len(allRunning)+len(pendings)+len(requeued))
	all = append(all, allRunning...)
	all = append(all, pendings...)
	all = append(all, requeued...)
	for _, run := range all {
		task, err := o.opts.TaskRepo.GetByID(ctx, run.TaskID)
		if err != nil {
			continue
		}
		// Case 1: task is parked but stage_run is non-terminal
		if task.CurrentStage == "done" || task.CurrentStage == "cancelled" || task.CurrentStage == "on_hold" {
			fresh, _ := o.opts.StageRunRepo.GetByID(ctx, run.ID)
			if fresh == nil || terminalStageRunStatuses[fresh.Status] {
				continue
			}
			if IsTerminalStage(task.CurrentStage) {
				o.reapTerminatedTask(ctx, task.ID)
				continue
			}
			o.stopRun(ctx, fresh)
			slog.Warn("orchestrator: orphan stage_run — task is parked, reaping run as failed",
				"runID", fresh.ID, "taskStage", task.CurrentStage)
			if _, locked, err := o.sweepApplyTransition(ctx, task, fresh, FailTransition{
				Reason: fmt.Sprintf("orphan reaper: task reached %s with stage_run still %s", task.CurrentStage, fresh.Status),
			}); err != nil {
				slog.Error("sweepOrphanRuns.case1.applyTransition", "err", err)
			} else if !locked {
				slog.Debug("sweepOrphanRuns case1: task locked by progressTask — deferring to next tick", "taskID", task.ID)
			}
			continue
		}
		// Case 2: on_hold with dead PID
		if run.Status == "on_hold" && run.Pid != nil && !proc.IsPidAlive(*run.Pid) {
			fresh, _ := o.opts.StageRunRepo.GetByID(ctx, run.ID)
			if fresh == nil || terminalStageRunStatuses[fresh.Status] {
				continue
			}
			slog.Warn("orchestrator: on_hold run has dead PID — reaping as failed", "runID", fresh.ID)
			if _, locked, err := o.sweepApplyTransition(ctx, task, fresh, FailTransition{Reason: "orphan reaper: on_hold agent exited"}); err != nil {
				slog.Error("sweepOrphanRuns.case2.applyTransition", "err", err)
			} else if !locked {
				slog.Debug("sweepOrphanRuns case2: task locked by progressTask — deferring to next tick", "taskID", task.ID)
			}
			continue
		}
		// Case 3: pending stuck > 5 min without a PID
		if run.Status == "pending" && run.Pid == nil && run.StartedAt != nil {
			if time.Since(*run.StartedAt) > pendingStaleDuration {
				fresh, _ := o.opts.StageRunRepo.GetByID(ctx, run.ID)
				if fresh == nil || fresh.Status != "pending" {
					continue
				}
				elapsed := time.Since(*run.StartedAt).Seconds()
				slog.Warn("orchestrator: pending run stuck without spawn — reaping as failed",
					"runID", fresh.ID, "elapsedSec", elapsed)
				if _, locked, err := o.sweepApplyTransition(ctx, task, fresh, FailTransition{
					Reason: fmt.Sprintf("orphan reaper: pending stage_run never promoted to running (%.0fs elapsed)", elapsed),
				}); err != nil {
					slog.Error("sweepOrphanRuns.case3.applyTransition", "err", err)
				} else if !locked {
					slog.Debug("sweepOrphanRuns case3: task locked by progressTask — deferring to next tick", "taskID", task.ID)
				}
			}
			continue
		}
		// Case 4: running run that predates this orchestrator process.
		// A nil/zero PID alone is not evidence of a zombie — HTTP-adapter stages run
		// legitimately with no local process (stage_handlers.go AsyncRunningTransition{PID: 0}).
		// Only "started before we did" rules that out: no in-process goroutine of ours is
		// still feeding it, and a live subprocess PID would mean it survived our restart.
		//
		// The verdict comes from DecideRecovery, the same authority recoverRunningStageRuns
		// uses for this exact row state at startup: a run with a session is re-queued so it
		// can be respawned with --resume, and only a run with nothing to resume from is
		// failed. This sweep covers what the startup pass structurally cannot — a run whose
		// process was still alive when we recovered and died afterwards.
		if run.Status == "running" && run.StartedAt != nil && run.StartedAt.Before(o.startedAt) {
			fresh, _ := o.opts.StageRunRepo.GetByID(ctx, run.ID)
			if fresh == nil || fresh.Status != "running" {
				continue
			}
			// Decide on the re-fetched row: session_id is attached asynchronously
			// after spawn, so a run that became resumable since the tick snapshot
			// would otherwise be judged unresumable and failed.
			decision := DecideRecovery(fresh)
			if decision.Kind == "alive" {
				continue
			}
			if decision.Kind == "resume" {
				slog.Warn("orchestrator: running run predates this orchestrator — re-queueing for resume",
					"runID", fresh.ID, "stage", fresh.Stage, "reason", decision.Reason)
				if locked, err := o.sweepMarkPending(ctx, task.ID, fresh.ID); err != nil {
					slog.Error("sweepOrphanRuns.case4.markPending", "err", err)
				} else if !locked {
					slog.Debug("sweepOrphanRuns case4: task locked by progressTask — deferring to next tick", "taskID", task.ID)
				}
				continue
			}
			slog.Warn("orchestrator: running run predates this orchestrator with nothing to resume — reaping as failed",
				"runID", fresh.ID, "stage", fresh.Stage, "reason", decision.Reason)
			if _, locked, err := o.sweepApplyTransition(ctx, task, fresh, FailTransition{
				Reason: "orphan reaper: run was started by a previous orchestrator process that no longer exists, and no live agent process took it over",
			}); err != nil {
				slog.Error("sweepOrphanRuns.case4.applyTransition", "err", err)
			} else if !locked {
				slog.Debug("sweepOrphanRuns case4: task locked by progressTask — deferring to next tick", "taskID", task.ID)
			}
		}
	}
	return nil
}
