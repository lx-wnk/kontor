package pipeline

import (
	"context"
	"log/slog"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

const (
	// stopGracePeriod is how long a stopped agent may take to exit on SIGTERM.
	stopGracePeriod = 3 * time.Second
	stopPoll        = 50 * time.Millisecond
	// unidentifiedSpawnWindow bounds how long after a run's started_at its agent
	// can have started; only consulted for runs without a pid_start.
	unidentifiedSpawnWindow = 5 * time.Minute
)

// ownsProcess reports whether run's pid still names the process Kontor started
// for it: the system hands a pid to another process once the agent is gone.
func ownsProcess(run *ent.StageRun) bool {
	pid := stageRunPid(run)
	if !proc.IsPidAlive(pid) {
		return false
	}
	if run.PidStart != nil {
		return *run.PidStart == proc.StartToken(pid)
	}
	// Spawned before pid_start existed, or it was unreadable. An ended run has no
	// agent left, so its pid is somebody else's.
	if terminalStageRunStatuses[run.Status] {
		return false
	}
	// Such an agent leads its own process group and started right after the run did.
	pgid, err := syscall.Getpgid(pid)
	if err != nil || pgid != pid || run.StartedAt == nil {
		return false
	}
	started, err := proc.StartTime(pid)
	return err == nil && started.Before(run.StartedAt.Add(unidentifiedSpawnWindow))
}

// RunHoldsAgent reports whether pid, a process working in run's session, is the
// agent run waits for: the process it started, or one that a wrapper such as npx
// started in its process group. False for a session somebody resumed by hand: the
// run has ended by then, or names a process of another group.
func RunHoldsAgent(run *ent.StageRun, pid int) bool {
	if terminalStageRunStatuses[run.Status] {
		return false
	}
	if run.Pid == nil {
		return run.Status == "running" // an HTTP or ACP adapter, which records no pid
	}
	if *run.Pid == pid {
		return true
	}
	pgid, err := syscall.Getpgid(pid)
	return err == nil && pgid == *run.Pid
}

// AgentTaskID returns the task whose running stage agent works for, "" when it is
// not a pipeline agent. Its process must be ended through that task: the pipeline
// takes an agent that just disappears for a crash and retries or fails the stage.
func AgentTaskID(ctx context.Context, runs repo.StageRunRepo, tasks repo.TaskRepo, agent sdk.Agent) (string, error) {
	active, err := runs.ListByStatus(ctx, "running", "awaiting_user", "on_hold")
	if err != nil {
		return "", err
	}
	var withoutPid []string
	for _, run := range active {
		if !RunHoldsAgent(run, agent.PID) {
			continue
		}
		if run.Pid != nil {
			if ownsProcess(run) {
				return run.TaskID, nil
			}
			continue
		}
		if run.SessionID != nil && *run.SessionID == agent.SessionID {
			return run.TaskID, nil
		}
		withoutPid = append(withoutPid, run.TaskID)
	}
	// Such a run learns its session only at the end; until then the folder tells.
	candidates, err := tasks.ListByIDs(ctx, withoutPid)
	if err != nil {
		return "", err
	}
	for _, task := range candidates {
		dir := workDir(task)
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real // the scan reports resolved paths
		}
		if dir == agent.CWD {
			return task.ID, nil
		}
	}
	return "", nil
}

// startToken is proc.StartToken as pid_start stores it: nil when it cannot be
// read, so that ownsProcess falls back to its rule for runs without one.
func startToken(pid int) *string {
	token := proc.StartToken(pid)
	if token == "" {
		if proc.IsPidAlive(pid) {
			slog.Warn("orchestrator: start identity of a new agent is unreadable", "pid", pid)
		}
		return nil
	}
	return &token
}

// stopAgent ends run's agent process with everything in its process group and
// returns once the agent is gone: SIGTERM, then SIGKILL for whatever is left when
// the agent has exited or stopGracePeriod is over. It is the only place that
// signals a pipeline agent. No process, or one that is not ours, is a no-op.
func stopAgent(run *ent.StageRun) error {
	if !ownsProcess(run) {
		return nil
	}
	pid := *run.Pid
	target := -pid // the process group, see Setpgid in SpawnStageAgent
	if err := syscall.Kill(target, syscall.SIGTERM); err != nil {
		target = pid
		if err := syscall.Kill(target, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
			return err
		}
	}
	deadline := time.Now().Add(stopGracePeriod)
	for proc.IsPidAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(stopPoll)
	}
	if target == pid && !proc.IsPidAlive(pid) {
		return nil
	}
	if err := syscall.Kill(target, syscall.SIGKILL); err != nil && proc.IsPidAlive(pid) {
		return err
	}
	return nil
}

// stopRun stops whatever is still working on run: its agent process, or the
// in-flight HTTP/ACP spawn of an adapter that records no pid.
func (o *PipelineOrchestrator) stopRun(ctx context.Context, run *ent.StageRun) {
	if err := stopAgent(run); err != nil {
		slog.Warn("orchestrator: stopping the agent failed", "taskID", run.TaskID, "runID", run.ID, "pid", stageRunPid(run), "err", err)
	}
	if spawn, ok := o.httpSpawns.Load(run.ID); ok {
		spawn.(*backgroundWork).stop()
	}
	o.bookStoppedRun(ctx, run)
}

// bookStoppedRun records what a stopped run used since the last tick. A run that
// had ended before is left alone: a later one may have gone on in its session.
func (o *PipelineOrchestrator) bookStoppedRun(ctx context.Context, run *ent.StageRun) {
	if run.Pid == nil || terminalStageRunStatuses[run.Status] {
		return
	}
	if task, err := o.opts.TaskRepo.GetByID(ctx, run.TaskID); err == nil {
		o.updateTokenUsage(ctx, run, workDir(task))
	}
}

// backgroundWork is what a goroutine still does for a run: an HTTP/ACP adapter
// call, the project check or the final push.
type backgroundWork struct {
	cancel context.CancelFunc
	done   chan struct{} // closed when it has ended
}

func (s *backgroundWork) stop() {
	s.cancel()
	select {
	case <-s.done:
	case <-time.After(stopGracePeriod):
	}
}

// abandonSpawn undoes a spawn whose run could not be recorded as running,
// because the task was cancelled or deleted while the agent was starting.
func (o *PipelineOrchestrator) abandonSpawn(ctx context.Context, task *ent.Task, run *ent.StageRun, agent AsyncRunningTransition, cause error) {
	ctx = context.WithoutCancel(ctx)
	spawned := *run
	spawned.Pid, spawned.PidStart = &agent.PID, agent.PIDStart
	o.stopRun(ctx, &spawned)
	// The credentials were issued during the spawn, so after the cancel had already released the run.
	o.stageRuns.releaseStageRun(ctx, run.ID)
	current, err := o.opts.TaskRepo.GetByID(ctx, task.ID)
	if err != nil {
		return // deleted, and its runs with it
	}
	if IsTerminalStage(current.CurrentStage) {
		o.cancelOpenStageRuns(ctx, task.ID)
		return
	}
	if _, err := o.applyTransition(ctx, task, run, FailTransition{Reason: "could not record the started agent: " + cause.Error()}); err != nil {
		slog.Error("orchestrator: failing an unrecorded spawn", "runID", run.ID, "err", err)
	}
}
