package pipeline_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// Another connection's commit must not make the run look unrecordable: the new
// agent would be killed for it. Needs a file database, ":memory:" has one connection.
func TestApplyTransition_AsyncRunning_SurvivesAConcurrentWriter(t *testing.T) {
	ctx := context.Background()
	bundle, err := db.Open(filepath.Join(t.TempDir(), "race.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	taskRepo, srRepo, auditRepo := repo.NewTaskRepo(bundle.Client), repo.NewStageRunRepo(bundle.Client), repo.NewAuditEventRepo(bundle.Client)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: srRepo, Client: bundle.WriteClient, AuditRepo: auditRepo,
		PermissionRepo: repo.NewPermissionRepo(bundle.Client), ConfigRepo: repo.NewPipelineConfigRepo(bundle.Client),
	})
	require.NoError(t, err)
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "concurrent-writer")
	task, err := taskRepo.GetByID(ctx, taskID)
	require.NoError(t, err)
	run := mustRun(t, srRepo, runID)

	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				_ = auditRepo.RecordTaskAudit(ctx, taskID, nil, "noise", "task:"+taskID, nil)
				time.Sleep(time.Millisecond)
			}
		}
	}()
	failures := 0
	for range 200 {
		if _, err := orch.ApplyTransitionForTest(ctx, task, run, pipeline.AsyncRunningTransition{PID: pipeline.SyntheticSpawnPIDForTest}); err != nil {
			failures++
		}
	}
	close(stop)
	<-stopped
	require.Zero(t, failures, "each failure is a healthy agent killed")
}

// Runs from before the update kept their pid when they ended. That pid may be
// anyone's by now, and an ended run has nothing left to stop.
func TestNotifyTaskTerminated_NeverSignalsThroughAnEndedOldRun(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "ended-old-run")
	pid := startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, nil, time.Now().Add(-3*time.Minute))
	ended := time.Now().Add(-2 * time.Minute)
	_, err := srRepo.Update(ctx, runID, repo.UpdateStageRunInput{Status: ptr("done"), EndedAt: &ended})
	require.NoError(t, err)
	setStage(t, taskRepo, taskID, "cancelled")

	orch.NotifyTaskTerminated(ctx, taskID, "cancelled")

	require.True(t, proc.IsPidAlive(pid))
}

// The server went down between writing "cancelled" and stopping the agent.
func TestRecover_StopsTheAgentOfACancelledRun(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	_, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "half-cancelled")
	_, otherID := seedRunningRun(t, ctx, taskRepo, srRepo, "half-cancelled-old")
	pid, unproven := startAgentProcess(t, agentScript), startAgentProcess(t, agentScript)
	recordPID(t, srRepo, runID, pid, ptr(proc.StartToken(pid)), time.Now())
	recordPID(t, srRepo, otherID, unproven, nil, time.Now())
	for _, id := range []string{runID, otherID} {
		_, err := srRepo.Update(ctx, id, repo.UpdateStageRunInput{Status: ptr("cancelled")})
		require.NoError(t, err)
	}

	orch.RecoverForTest(ctx)

	requireStopped(t, pid)
	require.True(t, proc.IsPidAlive(unproven), "only a provably own agent may be stopped")
}

// An unreadable start identity is stored as unknown, not as one that never matches.
func TestApplyTransition_UnreadableStartIdentityIsNull(t *testing.T) {
	ctx := context.Background()
	orch, taskRepo, srRepo := newReleaseOrch(t, &recordedRevokes{})
	taskID := newHTTPSpawnTestTask(t, taskRepo, "no-identity")
	orch.SetHandlerOverride("implementation", &spawnThenCancelHandler{spawn: func(*pipeline.StageContext) pipeline.StageTransition {
		return pipeline.AsyncRunningTransition{PID: pipeline.SyntheticSpawnPIDForTest}
	}})
	run, err := orch.ProgressTask(ctx, taskID, nil)
	require.NoError(t, err)
	require.NotNil(t, run.Pid)
	require.Nil(t, mustRun(t, srRepo, run.ID).PidStart)
}

// cancelAfterList cancels every run it lists, like a cancel that lands right
// after a sweep has read its snapshot.
type cancelAfterList struct{ repo.StageRunRepo }

func (r cancelAfterList) ListByStatus(ctx context.Context, statuses ...string) ([]*ent.StageRun, error) {
	runs, err := r.StageRunRepo.ListByStatus(ctx, statuses...)
	for _, run := range runs {
		if _, err := r.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("cancelled")}); err != nil {
			return nil, err
		}
	}
	return runs, err
}

func TestSweeps_NeverPromoteARunCancelledMeanwhile(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		sweep  func(*pipeline.PipelineOrchestrator, context.Context)
	}{
		"requeued": {"requeued", func(o *pipeline.PipelineOrchestrator, ctx context.Context) { _ = o.SweepRequeueableRunsForTest(ctx) }},
		"recovery": {"running", func(o *pipeline.PipelineOrchestrator, ctx context.Context) { o.RecoverForTest(ctx) }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c := openSharedBundle(t).Client
			taskRepo, srRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c)
			orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
				TaskRepo: taskRepo, StageRunRepo: cancelAfterList{srRepo}, AuditRepo: repo.NewAuditEventRepo(c),
				PermissionRepo: repo.NewPermissionRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
			})
			require.NoError(t, err)
			_, runID := seedRunningRun(t, ctx, taskRepo, srRepo, "promote-"+tc.status)
			due := time.Now().Add(-time.Second)
			_, err = srRepo.Update(ctx, runID, repo.UpdateStageRunInput{Status: &tc.status, NextRetryAt: &due, SessionID: &runID})
			require.NoError(t, err)

			tc.sweep(orch, ctx)

			require.Equal(t, "cancelled", mustRun(t, srRepo, runID).Status)
		})
	}
}

func TestProgressTask_EndedWhileTheWorktreeIsCreated(t *testing.T) {
	for _, how := range []string{"cancel", "delete"} {
		t.Run(how, func(t *testing.T) {
			ctx := context.Background()
			origin, repoDir := t.TempDir(), t.TempDir()
			runGit(t, origin, "init", "-q", "--bare")
			runGit(t, repoDir, "init", "-q", "-b", "main")
			runGit(t, repoDir, "commit", "-q", "--allow-empty", "-m", "init")
			runGit(t, repoDir, "remote", "add", "origin", origin)
			runGit(t, repoDir, "push", "-q", "origin", "main")
			c := openSharedBundle(t).Client
			taskRepo, srRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c)
			wm := services.NewWorktreeManager(taskRepo)
			capture := &captureSpawnFn{}
			var orch *pipeline.PipelineOrchestrator
			var path string
			orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
				TaskRepo: taskRepo, StageRunRepo: srRepo, Client: db.WriteClient{Client: c}, SpawnFn: capture.spawn,
				PermissionRepo: repo.NewPermissionRepo(c), AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c),
				ForceWorktrees: true, WorktreeRoot: t.TempDir(),
				EnsureWorktreeFn: func(ctx context.Context, task *ent.Task, root string) (string, string, error) {
					p, branch, err := pipeline.EnsureTaskWorktree(ctx, task, root)
					path = p
					if how == "delete" {
						require.NoError(t, orch.StopTask(ctx, task.ID))
						require.NoError(t, taskRepo.Delete(ctx, task.ID))
					} else {
						setStage(t, taskRepo, task.ID, "cancelled")
						orch.NotifyTaskTerminated(ctx, task.ID, "cancelled")
					}
					return p, branch, err
				},
				RemoveWorktreeFn: func(ctx context.Context, task *ent.Task, force bool) error {
					return wm.RemoveWorktree(ctx, task.ID, force)
				},
				HasUnpushedWorkFn: wm.HasUnpushedWork,
			})
			require.NoError(t, err)
			task, err := taskRepo.Create(ctx, repo.CreateTaskInput{
				Slug: "wt-" + how, Title: "t", Cwd: repoDir, CurrentStage: "implementation", Priority: "medium", MaxIterations: 5,
			})
			require.NoError(t, err)

			_, err = orch.ProgressTask(ctx, task.ID, nil)

			require.NoError(t, err)
			require.NotEmpty(t, path)
			require.NoDirExists(t, path, "a clean worktree nobody will use must not stay")
			require.Nil(t, capture.capturedOpts(), "no agent may start for an ended task")
		})
	}
}

// The first attempt used the run's id as its session id. claude refuses it a
// second time, so a respawn that cannot resume needs a new one, every time.
func TestSpawnPath_RespawnWithoutASessionFileUsesANewSessionID(t *testing.T) {
	ctx := context.Background()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capture := &captureSpawnFn{}
	orch, taskRepo, srRepo, _ := makeOrchWithCaptureSpawn(t, capture)
	cwd := t.TempDir()
	taskID := seedJob(t, taskRepo, "job-respawn", cwd)
	seen, last := map[string]bool{}, ""
	for range 3 {
		run, err := orch.ProgressTask(ctx, taskID, nil)
		require.NoError(t, err)
		args := pipeline.BuildSpawnArgs(*capture.capturedOpts())
		require.Equal(t, "--session-id", args[0])
		require.Equal(t, args[1], *run.SessionID, "the run must record the session it was started with")
		require.False(t, seen[args[1]], "session id %s used twice", args[1])
		seen[args[1]] = true
		_, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("pending"), PIDClear: true})
		require.NoError(t, err)
		last = *run.SessionID
	}

	writeRunSession(t, cwd, last, "half done", time.Now())
	_, err := orch.ProgressTask(ctx, taskID, nil)
	require.NoError(t, err)
	require.Equal(t, last, capture.capturedOpts().ResumeSessionID, "a renamed session is still the run's own")
}
