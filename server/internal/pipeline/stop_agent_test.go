package pipeline_test

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// startAgentProcess runs script in its own process group, like a spawned agent,
// and returns once it has printed its first line.
func startAgentProcess(t *testing.T, script string) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	pid := cmd.Process.Pid
	_, err = bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL); <-done })
	return pid
}

// agentScript is an agent with a child process of its own.
const agentScript = "sleep 60 & echo ready; wait"

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// requireStopped expects the agent to be gone already; its killed children may
// stay as zombies until init reaps them.
func requireStopped(t *testing.T, pid int) {
	t.Helper()
	require.False(t, proc.IsPidAlive(pid), "the agent must be gone when the call returns")
	require.Eventually(t, func() bool { return errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) }, 10*time.Second, 20*time.Millisecond,
		"the agent's children must be gone too")
}

func recordPID(t *testing.T, srRepo repo.StageRunRepo, runID string, pid int, token *string, startedAt time.Time) {
	t.Helper()
	_, err := srRepo.Update(context.Background(), runID, repo.UpdateStageRunInput{PID: &pid, PIDStart: token, StartedAt: &startedAt})
	require.NoError(t, err)
}

func setStage(t *testing.T, taskRepo repo.TaskRepo, taskID, stage string) {
	t.Helper()
	_, err := taskRepo.Update(context.Background(), taskID, repo.UpdateTaskInput{CurrentStage: &stage})
	require.NoError(t, err)
}

func TestNotifyTaskTerminated_StopsTheRunningAgent(t *testing.T) {
	for _, stage := range []string{"cancelled", "done"} {
		t.Run(stage, func(t *testing.T) {
			ctx := context.Background()
			orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
			taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "stop-"+stage)
			pid := startAgentProcess(t, agentScript)
			recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())
			setStage(t, taskRepo, taskID, stage)

			orch.NotifyTaskTerminated(ctx, taskID, stage)

			requireStopped(t, pid)
			run, err := srRepo.GetByID(ctx, runID)
			require.NoError(t, err)
			require.Equal(t, "cancelled", run.Status)
		})
	}
}

func TestNotifyTaskTerminated_KillsAnAgentThatIgnoresSIGTERM(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "stop-stubborn")
	pid := startAgentProcess(t, `trap "" TERM; echo ready; while :; do sleep 1; done`)
	recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())
	setStage(t, taskRepo, taskID, "cancelled")

	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	require.Eventually(t, func() bool { return !proc.IsPidAlive(pid) }, 2*time.Second, 10*time.Millisecond)
}

// K-078: the system reuses pids, so the number alone does not name the agent.
func TestNotifyTaskTerminated_LeavesAForeignProcessAlone(t *testing.T) {
	cases := map[string]struct {
		token     *string
		startedAt time.Time
	}{
		"another start identity":                          {ptr("other"), time.Now()},
		"no identity readable at spawn":                   {ptr(""), time.Now()},
		"run from before the column, process far younger": {nil, time.Now().Add(-time.Hour)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
			taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "foreign")
			pid := startAgentProcess(t, agentScript)
			recordPID(t, srRepo, runID, pid, tc.token, tc.startedAt)
			setStage(t, taskRepo, taskID, "cancelled")

			orch.NotifyTaskTerminated(ctx, taskID, "cancelled")
			require.NoError(t, orch.SweepOrphanRunsForTest(ctx, []*ent.StageRun{mustRun(t, srRepo, runID)}))

			require.True(t, proc.IsPidAlive(pid))
		})
	}
}

// A run spawned before the update has no start identity but must stay stoppable.
func TestNotifyTaskTerminated_StopsAnAgentFromBeforeTheStartIdentity(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "stop-legacy")
	pid := startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, nil, time.Now().Add(-2*time.Second))
	setStage(t, taskRepo, taskID, "cancelled")

	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	requireStopped(t, pid)
}

func mustRun(t *testing.T, srRepo repo.StageRunRepo, id string) *ent.StageRun {
	t.Helper()
	run, err := srRepo.GetByID(context.Background(), id)
	require.NoError(t, err)
	return run
}

func TestCancelCascade_StopsTheDependentAgent(t *testing.T) {
	ctx := context.Background()
	c := openSharedBundle(t).Client
	taskRepo, srRepo, depRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c), repo.NewDependencyRepo(c)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: srRepo, DepRepo: depRepo, Client: db.WriteClient{Client: c},
		PermissionRepo: repo.NewPermissionRepo(c), AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
	})
	require.NoError(t, err)
	upstream, _ := seedRunningRun(t, ctx, taskRepo, srRepo, "cascade-up")
	downstream, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "cascade-down")
	_, err = depRepo.Add(ctx, downstream, upstream, "done", "cancel")
	require.NoError(t, err)
	pid := startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())
	setStage(t, taskRepo, upstream, "cancelled")

	orch.NotifyTaskTerminated(ctx, upstream, "cancelled")

	requireStopped(t, pid)
}

// A tick can run between the route's stage write and NotifyTaskTerminated. It
// must neither report the user's own cancel as a failed stage nor start anew.
func TestTick_BetweenCancelAndStop_CancelsTheRun(t *testing.T) {
	ctx := context.Background()
	c := openSharedBundle(t).Client
	taskRepo, srRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c)
	failed := 0
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: srRepo, Client: db.WriteClient{Client: c},
		PermissionRepo: repo.NewPermissionRepo(c), AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
		OnStageFailed: func(string, pipeline.StageFailedInfo) { failed++ },
	})
	require.NoError(t, err)
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "tick-race")
	pid := startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())
	setStage(t, taskRepo, taskID, "cancelled")

	require.NoError(t, orch.TickForTest(ctx))
	require.NoError(t, orch.TickForTest(ctx))
	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	requireStopped(t, pid)
	runs, err := srRepo.ListForTask(ctx, taskID)
	require.NoError(t, err)
	require.Len(t, runs, 1, "a cancelled task must not get another run")
	require.Equal(t, "cancelled", runs[0].Status)
	require.Zero(t, failed, "a cancel is not a failed stage")
}

// The tick decided on a snapshot; the cancel landed before it wrote.
func TestApplyTransition_NeverOverwritesACancelledRun(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "late-tick")
	task, err := taskRepo.GetByID(ctx, taskID)
	require.NoError(t, err)
	snapshot := mustRun(t, srRepo, runID)
	setStage(t, taskRepo, taskID, "cancelled")
	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	_, err = orch.ApplyTransitionForTest(ctx, task, snapshot, pipeline.FailTransition{Reason: "agent exited"})

	require.Error(t, err)
	require.Equal(t, "cancelled", mustRun(t, srRepo, runID).Status)
}

// spawnThenCancelHandler lets the task be cancelled while its agent is starting.
type spawnThenCancelHandler struct {
	spawn func(*pipeline.StageContext) pipeline.StageTransition
}

func (h *spawnThenCancelHandler) Stage() string       { return "implementation" }
func (h *spawnThenCancelHandler) RequiresAgent() bool { return true }
func (h *spawnThenCancelHandler) Execute(ctx *pipeline.StageContext) (pipeline.StageTransition, error) {
	return h.spawn(ctx), nil
}

func TestProgressTask_CancelledWhileSpawning_StopsTheNewAgent(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID := newHTTPSpawnTestTask(t, taskRepo, "cancel-while-spawning")
	var pid int
	orch.SetHandlerOverride("implementation", &spawnThenCancelHandler{spawn: func(*pipeline.StageContext) pipeline.StageTransition {
		pid = startAgentProcess(t, agentScript)
		setStage(t, taskRepo, taskID, "cancelled")
		orch.NotifyTaskTerminated(ctx, taskID, "cancelled")
		return pipeline.AsyncRunningTransition{PID: pid}
	}})

	_, err := orch.ProgressTask(ctx, taskID, nil)

	require.Error(t, err)
	requireStopped(t, pid)
	runs, err := srRepo.ListForTask(ctx, taskID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, "cancelled", runs[0].Status)
}

// An HTTP or ACP adapter has no recorded pid: its spawn context is what stops it.
func TestNotifyTaskTerminated_StopsAnHTTPSpawn(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo := makeOrchFromBundle(t, openSharedBundle(t))
	started := make(chan struct{})
	var returned atomic.Bool
	orch.SetHandlerOverride("implementation", &spawnThenCancelHandler{spawn: func(sc *pipeline.StageContext) pipeline.StageTransition {
		sc.DispatchHTTPSpawn(sc.StageRun.ID, sc.Task.ID, func(spawnCtx context.Context) (string, error) {
			close(started)
			<-spawnCtx.Done()
			returned.Store(true)
			return "", spawnCtx.Err()
		})
		return pipeline.AsyncRunningTransition{PID: 0}
	}})
	taskID := newHTTPSpawnTestTask(t, taskRepo, "cancel-http")
	_, err := orch.ProgressTask(ctx, taskID, nil)
	require.NoError(t, err)
	<-started
	setStage(t, taskRepo, taskID, "cancelled")

	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	require.True(t, returned.Load(), "the adapter call must have ended before the worktree is touched")
}

func TestStopTask_StopsTheAgentAndLeavesDependentsAlone(t *testing.T) {
	ctx := context.Background()
	c := openSharedBundle(t).Client
	taskRepo, srRepo, depRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c), repo.NewDependencyRepo(c)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: srRepo, DepRepo: depRepo, Client: db.WriteClient{Client: c},
		PermissionRepo: repo.NewPermissionRepo(c), AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
	})
	require.NoError(t, err)
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "delete-up")
	dependent, _ := seedRunningRun(t, ctx, taskRepo, srRepo, "delete-down")
	_, err = depRepo.Add(ctx, dependent, taskID, "done", "cancel")
	require.NoError(t, err)
	pid := startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())

	require.NoError(t, orch.StopTask(ctx, taskID))

	requireStopped(t, pid)
	require.Equal(t, "implementation", stageOf(t, taskRepo, dependent), "deleting a task never cancelled its dependents")
}

func TestStopTask_UnknownTask(t *testing.T) {
	require.True(t, ent.IsNotFound(makeTestOrchestrator(t).StopTask(context.Background(), "nope")))
}

func TestProgressTask_DeletedWhileSpawning_StopsTheNewAgent(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, _ := newReleaseOrch(t, &recordedRevokes{})
	taskID := newHTTPSpawnTestTask(t, taskRepo, "delete-while-spawning")
	var pid int
	orch.SetHandlerOverride("implementation", &spawnThenCancelHandler{spawn: func(*pipeline.StageContext) pipeline.StageTransition {
		pid = startAgentProcess(t, agentScript)
		require.NoError(t, orch.StopTask(ctx, taskID))
		require.NoError(t, taskRepo.Delete(ctx, taskID))
		return pipeline.AsyncRunningTransition{PID: pid}
	}})

	_, err := orch.ProgressTask(ctx, taskID, nil)

	require.Error(t, err)
	requireStopped(t, pid)
}

func TestStopTask_KeepsAWorktreeWithUncommittedWork(t *testing.T) {
	ctx := context.Background()
	repoDir := t.TempDir()
	runGit(t, repoDir, "init", "-q")
	runGit(t, repoDir, "commit", "-q", "--allow-empty", "-m", "init")
	c := openSharedBundle(t).Client
	taskRepo := repo.NewTaskRepo(c)
	wm := services.NewWorktreeManager(taskRepo)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: repo.NewStageRunRepo(c), Client: db.WriteClient{Client: c},
		PermissionRepo: repo.NewPermissionRepo(c), AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
		RemoveWorktreeFn: func(ctx context.Context, task *ent.Task, force bool) error {
			return wm.RemoveWorktree(ctx, task.ID, force)
		},
		UnpushedWorkFn: wm.UnpushedWork,
	})
	require.NoError(t, err)
	task := seedTaskWithWorktree(t, ctx, taskRepo, "delete-dirty", "implementation")
	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, repoDir, "worktree", "add", "-q", "-b", "feat/delete-dirty", wt)
	_, err = taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{WorktreePath: &wt})
	require.NoError(t, err)
	draft := filepath.Join(wt, "draft.txt")
	require.NoError(t, os.WriteFile(draft, []byte("unsaved"), 0o600))

	require.NoError(t, orch.StopTask(ctx, task.ID))

	require.FileExists(t, draft)
}

func TestAgentTaskID(t *testing.T) {
	ctx := context.Background()
	_, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	pid := startAgentProcess(t, agentScript)
	token := proc.StartToken(pid)
	agent := sdk.Agent{PID: pid, SessionID: "sess-1", CWD: "/nowhere"}
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	require.NoError(t, err)
	child, err := strconv.Atoi(strings.TrimSpace(string(out)))
	require.NoError(t, err)

	cases := map[string]struct {
		run  repo.UpdateStageRunInput
		cwd  func(task *ent.Task) string
		want bool
		pid  int // the agent's, pid when 0
	}{
		"the agent of a running stage":                    {repo.UpdateStageRunInput{PID: &pid, PIDStart: &token}, nil, true, 0},
		"the agent below the wrapper of a stage":          {repo.UpdateStageRunInput{PID: &pid, PIDStart: &token}, nil, true, child},
		"a process outside the stage's group":             {repo.UpdateStageRunInput{PID: &pid, PIDStart: &token}, nil, false, os.Getpid()},
		"the agent of a stage waiting for a user":         {repo.UpdateStageRunInput{PID: &pid, PIDStart: &token, Status: ptr("awaiting_user")}, nil, true, 0},
		"a pid the stage's agent once had":                {repo.UpdateStageRunInput{PID: &pid, PIDStart: ptr("other")}, nil, false, 0},
		"a stage that has ended":                          {repo.UpdateStageRunInput{PID: &pid, PIDStart: &token, Status: ptr("done")}, nil, false, 0},
		"a session resumed by hand while its stage waits": {repo.UpdateStageRunInput{SessionID: ptr("sess-1"), Status: ptr("awaiting_user")}, nil, false, 0},
		"a stage without a pid, by its session":           {repo.UpdateStageRunInput{SessionID: ptr("sess-1")}, nil, true, 0},
		"a stage without a pid, by its folder":            {repo.UpdateStageRunInput{}, func(task *ent.Task) string { return task.Cwd }, true, 0},
		"a stage without a pid in another folder":         {repo.UpdateStageRunInput{}, nil, false, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "own-"+uuid.NewString())
			_, err := srRepo.Update(ctx, runID, tc.run)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, err := srRepo.Update(ctx, runID, repo.UpdateStageRunInput{Status: ptr("done")})
				require.NoError(t, err)
			})
			a := agent
			if tc.pid != 0 {
				a.PID = tc.pid
			}
			if tc.cwd != nil {
				task, err := taskRepo.GetByID(ctx, taskID)
				require.NoError(t, err)
				a.CWD, err = filepath.EvalSymlinks(tc.cwd(task)) // as the scan reports it
				require.NoError(t, err)
			}
			want := ""
			if tc.want {
				want = taskID
			}

			got, err := pipeline.AgentTaskID(ctx, srRepo, taskRepo, a)

			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}
