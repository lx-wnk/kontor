package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/memory"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/lx-wnk/kontor/server/internal/services"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

type followUpFixture struct {
	orch    *pipeline.PipelineOrchestrator
	bundle  *db.DBBundle
	tasks   repo.TaskRepo
	runs    repo.StageRunRepo
	perms   repo.PermissionRepo
	capture *captureSpawnFn
	repoDir string
	root    string // of the worktrees
}

// newFollowUpFixture wires an orchestrator to a database file, so that its write
// transactions are the production ones, and to a git repository.
func newFollowUpFixture(t *testing.T, configure func(*pipeline.OrchestratorOptions)) *followUpFixture {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	bundle, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	f := &followUpFixture{
		bundle: bundle, tasks: repo.NewTaskRepo(bundle.Client), runs: repo.NewStageRunRepo(bundle.Client),
		perms: repo.NewPermissionRepo(bundle.Client), capture: &captureSpawnFn{}, repoDir: t.TempDir(),
		root: filepath.Join(t.TempDir(), "worktrees"),
	}
	initRepo(t, f.repoDir)
	manager := services.NewWorktreeManager(f.tasks)
	opts := pipeline.OrchestratorOptions{
		Client: bundle.WriteClient, TaskRepo: f.tasks, StageRunRepo: f.runs,
		PermissionRepo: f.perms, AuditRepo: repo.NewAuditEventRepo(bundle.Client),
		ConfigRepo: repo.NewPipelineConfigRepo(bundle.Client), DepRepo: repo.NewDependencyRepo(bundle.Client),
		SpawnFn: f.capture.spawn, ForceWorktrees: true, WorktreeRoot: f.root,
		RemoveWorktreeFn: func(ctx context.Context, task *ent.Task, force bool) error {
			return manager.RemoveWorktree(ctx, task.ID, force)
		},
		HasUnpushedWorkFn: manager.HasUnpushedWork,
	}
	if configure != nil {
		configure(&opts)
	}
	f.orch, err = pipeline.NewOrchestrator(opts)
	require.NoError(t, err)
	return f
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "t")
	runGit(t, dir, "config", "user.email", "t@t")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	runGit(t, dir, "commit", "--allow-empty", "-m", "init")
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600))
	runGit(t, dir, "add", name)
	runGit(t, dir, "commit", "-m", "add "+name)
	return gitOutput(t, dir, "rev-parse", "HEAD")
}

// finishedTask is a done task with one commit in a worktree and a session per stage.
func (f *followUpFixture) finishedTask(t *testing.T, slug string, metadata map[string]any) *ent.Task {
	t.Helper()
	ctx := context.Background()
	branch := "feat/" + slug
	task, err := f.tasks.Create(ctx, repo.CreateTaskInput{
		Slug: slug, Title: slug, Description: ptr("every requirement of the task"), Cwd: f.repoDir,
		CurrentStage: "done", Priority: "medium", MaxIterations: 20, SourceBranch: &branch, Metadata: metadata,
	})
	require.NoError(t, err)
	dir := filepath.Join(f.root, slug)
	runGit(t, f.repoDir, "worktree", "add", "-b", branch, dir)
	commitFile(t, dir, "work.txt")
	task, err = f.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{WorktreePath: &dir})
	require.NoError(t, err)
	for _, stage := range []string{"implementation", "self_review", "finalization"} {
		endedRun(t, f.runs, task.ID, dir, stage, 0, "done", map[string]any{"summary": "first " + stage})
	}
	return task
}

func (f *followUpFixture) task(t *testing.T, id string) *ent.Task {
	t.Helper()
	task, err := f.tasks.GetByID(context.Background(), id)
	require.NoError(t, err)
	return task
}

func (f *followUpFixture) runsOf(t *testing.T, id, stage string) []*ent.StageRun {
	t.Helper()
	all, err := f.runs.ListForTask(context.Background(), id)
	require.NoError(t, err)
	var out []*ent.StageRun
	for _, run := range all {
		if run.Stage == stage {
			out = append(out, run)
		}
	}
	return out
}

func promptArgument(t *testing.T, opts *pipeline.SpawnAgentOptions) string {
	t.Helper()
	require.NotNil(t, opts, "no agent was started")
	args := pipeline.BuildSpawnArgs(*opts)
	for i, arg := range args {
		if arg == "-p" {
			return args[i+1]
		}
	}
	t.Fatal("no -p argument")
	return ""
}

func setRunStatus(t *testing.T, runs repo.StageRunRepo, id, status string) {
	t.Helper()
	_, err := runs.Update(context.Background(), id, repo.UpdateStageRunInput{Status: &status})
	require.NoError(t, err)
}

func TestFollowUp_ReopensAFinishedTask(t *testing.T) {
	const request = "rename the button\nthen `run` the tests"
	for name, tc := range map[string]struct {
		arrange func(t *testing.T, f *followUpFixture, task *ent.Task, session string)
		resumed bool
	}{
		"worktree and session are there": {func(*testing.T, *followUpFixture, *ent.Task, string) {}, true},
		"worktree was cleaned up, branch kept": {func(t *testing.T, f *followUpFixture, task *ent.Task, _ string) {
			runGit(t, f.repoDir, "worktree", "remove", *task.WorktreePath)
			_, err := f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
			require.NoError(t, err)
		}, true},
		"worktree folder was deleted by hand": {func(t *testing.T, _ *followUpFixture, task *ent.Task, _ string) {
			require.NoError(t, os.RemoveAll(*task.WorktreePath))
		}, true},
		"session file is gone": {func(t *testing.T, _ *followUpFixture, task *ent.Task, session string) {
			dir, err := pipeline.ResolvedProjectDir(*task.WorktreePath)
			require.NoError(t, err)
			require.NoError(t, os.Remove(filepath.Join(dir, session+".jsonl")))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "reopen", nil)
			first := f.runsOf(t, task.ID, "implementation")[0]
			require.NotNil(t, first.SessionID)
			tc.arrange(t, f, task, *first.SessionID)

			run, err := f.orch.FollowUp(ctx, task.ID, request)
			require.NoError(t, err)
			require.Equal(t, "implementation", run.Stage)
			require.Equal(t, 1, run.Iteration)
			require.Equal(t, "pending", run.Status)
			require.Equal(t, "implementation", f.task(t, task.ID).CurrentStage)

			require.NoError(t, f.orch.TickForTest(ctx))

			opts := f.capture.capturedOpts()
			require.Contains(t, promptArgument(t, opts), request)
			if tc.resumed {
				require.Equal(t, *first.SessionID, opts.ResumeSessionID)
			} else {
				require.Empty(t, opts.ResumeSessionID)
				require.Contains(t, opts.Prompt, "every requirement of the task")
			}
			dir := *f.task(t, task.ID).WorktreePath
			require.Equal(t, filepath.Join(f.root, "reopen"), dir)
			require.Equal(t, "feat/reopen", gitOutput(t, dir, "branch", "--show-current"))
			require.FileExists(t, filepath.Join(dir, "work.txt"))
			events, err := repo.NewAuditEventRepo(f.bundle.Client).ListForTask(ctx, task.ID)
			require.NoError(t, err)
			require.True(t, hasAction(events, "follow_up_requested"))
		})
	}
}

// After a local merge the branch is gone; the follow-up starts a new one.
func TestFollowUp_AfterAMergeStartsANewBranch(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "merged", nil)
	head := gitOutput(t, *task.WorktreePath, "rev-parse", "HEAD")
	runGit(t, f.repoDir, "merge", "--no-ff", "--no-edit", "feat/merged")
	runGit(t, f.repoDir, "worktree", "remove", *task.WorktreePath)
	runGit(t, f.repoDir, "branch", "-d", "feat/merged")
	_, err := f.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{ClearWorktreePath: true, Metadata: map[string]any{
		taskwork.LandingKey: map[string]any{"kind": "merged", "branch": "feat/merged", "target": "main", "headSha": head},
	}})
	require.NoError(t, err)

	run, err := f.orch.FollowUp(ctx, task.ID, "more")
	require.NoError(t, err)
	setRunStatus(t, f.runs, run.ID, "rate_limited") // before it could start
	_, err = f.orch.FollowUp(ctx, task.ID, "and more")
	require.NoError(t, err)
	require.NoError(t, f.orch.TickForTest(ctx))

	reopened := f.task(t, task.ID)
	require.Empty(t, reopened.Metadata, "the merge record is of the work before")
	require.Equal(t, gitOutput(t, f.repoDir, "rev-parse", "HEAD"), gitOutput(t, *reopened.WorktreePath, "rev-parse", "HEAD"))
}

func TestFollowUp_ReplacesAStoppedRun(t *testing.T) {
	for _, stage := range []string{"implementation", "self_review", "finalization"} {
		for _, status := range []string{"failed", "requeued", "rate_limited", "awaiting_user"} {
			t.Run(stage+" "+status, func(t *testing.T) {
				ctx := context.Background()
				f := newFollowUpFixture(t, nil)
				task := f.finishedTask(t, "stopped", nil)
				setStage(t, f.tasks, task.ID, stage)
				stopped, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: 1})
				require.NoError(t, err)
				due := time.Now().Add(-time.Second)
				_, err = f.runs.Update(ctx, stopped.ID, repo.UpdateStageRunInput{Status: &status, NextRetryAt: &due})
				require.NoError(t, err)

				run, err := f.orch.FollowUp(ctx, task.ID, "more")
				require.NoError(t, err)
				wantIteration := 1
				if stage == "implementation" {
					wantIteration = 2
				}
				require.Equal(t, wantIteration, run.Iteration)
				require.Equal(t, "failed", mustRun(t, f.runs, stopped.ID).Status)

				require.NoError(t, f.orch.TickForTest(ctx))
				require.Equal(t, "failed", mustRun(t, f.runs, stopped.ID).Status, "the old run must not come back")
				require.Equal(t, "running", mustRun(t, f.runs, run.ID).Status)
			})
		}
	}
}

func TestFollowUp_StopsAnAgentThatWaitsForTheUser(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "waiting", nil)
	setStage(t, f.tasks, task.ID, "implementation")
	waiting, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation", Iteration: 1})
	require.NoError(t, err)
	pid := startAgentProcess(t, agentScript)
	recordPID(t, f.runs, waiting.ID, pid, ptr(proc.StartToken(pid)), time.Now())
	setRunStatus(t, f.runs, waiting.ID, "awaiting_user")

	_, err = f.orch.FollowUp(ctx, task.ID, "more")
	require.NoError(t, err)

	requireStopped(t, pid)
	require.Equal(t, "failed", mustRun(t, f.runs, waiting.ID).Status)
}

func TestFollowUp_Refused(t *testing.T) {
	type arrange = func(*testing.T, *followUpFixture, *ent.Task)
	addRun := func(stage, status string) arrange {
		return func(t *testing.T, f *followUpFixture, task *ent.Task) {
			run, err := f.runs.Create(context.Background(), repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: 1})
			require.NoError(t, err)
			setRunStatus(t, f.runs, run.ID, status)
		}
	}
	atStage := func(stage string, then ...arrange) arrange {
		return func(t *testing.T, f *followUpFixture, task *ent.Task) {
			setStage(t, f.tasks, task.ID, stage)
			for _, fn := range then {
				fn(t, f, task)
			}
		}
	}
	for name, tc := range map[string]struct {
		arrange arrange
		code    string
	}{
		"running":              {atStage("implementation", addRun("implementation", "running")), taskwork.CodeBusy},
		"pending":              {atStage("self_review", addRun("self_review", "pending")), taskwork.CodeBusy},
		"between two runs":     {atStage("self_review"), taskwork.CodeBusy},
		"agent is being ended": {addRun("finalization", "running"), taskwork.CodeBusy},
		"cancelled":            {atStage("cancelled"), taskwork.CodeUnavailable},
		"not started":          {atStage("backlog"), taskwork.CodeUnavailable},
		"discarded": {func(t *testing.T, f *followUpFixture, task *ent.Task) {
			_, err := f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{Metadata: map[string]any{taskwork.LandingKey: map[string]any{
				"kind": "discarded", "branch": "feat/refused", "headSha": gitOutput(t, f.repoDir, "rev-parse", "HEAD"), "recoveryRef": "refs/kontor/discarded/refused-1",
			}}})
			require.NoError(t, err)
		}, taskwork.CodeUnavailable},
		"branch taken by another task": {func(t *testing.T, f *followUpFixture, task *ent.Task) {
			_, err := f.tasks.Create(context.Background(), repo.CreateTaskInput{Slug: "other", Title: "other", Cwd: f.repoDir, CurrentStage: "ready", SourceBranch: task.SourceBranch})
			require.NoError(t, err)
		}, taskwork.CodeUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "refused", nil)
			tc.arrange(t, f, task)
			before := f.task(t, task.ID)
			runsBefore, err := f.runs.ListForTask(ctx, task.ID)
			require.NoError(t, err)

			_, err = f.orch.FollowUp(ctx, task.ID, "more")

			var refusal *taskwork.Refusal
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, tc.code, refusal.Code)
			require.NotEmpty(t, refusal.Message)
			require.Equal(t, before.CurrentStage, f.task(t, task.ID).CurrentStage)
			runsAfter, err := f.runs.ListForTask(ctx, task.ID)
			require.NoError(t, err)
			require.Len(t, runsAfter, len(runsBefore))
		})
	}

	t.Run("job", func(t *testing.T) {
		f := newFollowUpFixture(t, nil)
		job, err := f.tasks.Create(context.Background(), repo.CreateTaskInput{Slug: "job", Title: "job", Cwd: f.repoDir, CurrentStage: "done", Kind: "job"})
		require.NoError(t, err)
		_, err = f.orch.FollowUp(context.Background(), job.ID, "more")
		var refusal *taskwork.Refusal
		require.ErrorAs(t, err, &refusal)
		require.Equal(t, taskwork.CodeUnavailable, refusal.Code)
	})
	t.Run("unknown task", func(t *testing.T) {
		_, err := newFollowUpFixture(t, nil).orch.FollowUp(context.Background(), "none", "more")
		require.True(t, ent.IsNotFound(err), "got %v", err)
	})
}

func TestFollowUp_RefusedWhileTheFinalPushRuns(t *testing.T) {
	ctx := context.Background()
	release := make(chan struct{})
	f := newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.PushFn = func(context.Context, *ent.Task) error { <-release; return errors.New("rejected") }
	})
	f.orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: "completed", Output: map[string]any{}}, nil
	})
	task := f.finishedTask(t, "pushing", nil)
	setStage(t, f.tasks, task.ID, "finalization")
	run, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "finalization", Iteration: 1})
	require.NoError(t, err)
	run, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("running"), PID: ptr(-1), StartedAt: ptr(time.Now())})
	require.NoError(t, err)
	require.NoError(t, f.orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
	require.True(t, f.orch.FinalizationPushInFlightForTest(task.ID))

	_, err = f.orch.FollowUp(ctx, task.ID, "more")
	var refusal *taskwork.Refusal
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, taskwork.CodeBusy, refusal.Code)

	close(release)
	require.Eventually(t, func() bool { return !f.orch.FinalizationPushInFlightForTest(task.ID) }, 5*time.Second, 5*time.Millisecond)
	_, err = f.orch.FollowUp(ctx, task.ID, "more")
	require.NoError(t, err, "the push has ended, so the user can go on")
}

func TestFollowUp_TwoAtOnceWhileTheTickRuns(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	f.orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: "still_running"}, nil
	})
	for _, slug := range []string{"race-a", "race-b", "race-c", "race-d", "race-e"} {
		task := f.finishedTask(t, slug, nil)
		var wg sync.WaitGroup
		results := make([]error, 2)
		for i := range results {
			wg.Go(func() { _, results[i] = f.orch.FollowUp(ctx, task.ID, "request") })
		}
		wg.Go(func() {
			for range 5 {
				_ = f.orch.TickForTest(ctx)
			}
		})
		// The cleanup of the finished run, late.
		wg.Go(func() { f.orch.NotifyTaskTerminated(ctx, task.ID, "done") })
		wg.Wait()

		require.True(t, (results[0] == nil) != (results[1] == nil), "exactly one may win: %v", results)
		runs := f.runsOf(t, task.ID, "implementation")
		require.Len(t, runs, 2)
		require.Contains(t, []string{"pending", "running"}, runs[1].Status)
		require.Equal(t, "request", *runs[1].PendingUserPrompt)
		setStage(t, f.tasks, task.ID, "cancelled")
		f.orch.NotifyTaskTerminated(ctx, task.ID, "cancelled")
	}
}

func TestFollowUp_LateCleanupLeavesTheReopenedTaskAlone(t *testing.T) {
	ctx := context.Background()
	var events []string
	f := newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.HasUnpushedWorkFn = func(context.Context, *ent.Task) bool { return false }
		o.OnTaskChanged = func(_, kind string) { events = append(events, kind) }
	})
	task := f.finishedTask(t, "late-cleanup", nil)
	run, err := f.orch.FollowUp(ctx, task.ID, "more")
	require.NoError(t, err)

	f.orch.NotifyTaskTerminated(ctx, task.ID, "done")
	f.orch.ReapTerminatedTaskForTest(ctx, task.ID)

	require.NotContains(t, events, "cancelled")
	require.Equal(t, "pending", mustRun(t, f.runs, run.ID).Status)
	require.NotNil(t, f.task(t, task.ID).WorktreePath)
	require.DirExists(t, *task.WorktreePath)
}

func TestFollowUp_WaitsForACleanupUnderWay(t *testing.T) {
	ctx := context.Background()
	checking, release := make(chan struct{}), make(chan struct{})
	f := newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.HasUnpushedWorkFn = func(context.Context, *ent.Task) bool { close(checking); <-release; return false }
	})
	task := f.finishedTask(t, "cleanup-first", nil)
	cleaned := make(chan struct{})
	go func() { f.orch.NotifyTaskTerminated(ctx, task.ID, "done"); close(cleaned) }()
	<-checking
	answered := make(chan error, 1)
	go func() { _, err := f.orch.FollowUp(ctx, task.ID, "more"); answered <- err }()
	select {
	case <-answered:
		t.Fatal("the follow-up must not overtake a cleanup that already decided to remove the worktree")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-cleaned
	require.NoError(t, <-answered)

	require.NoError(t, f.orch.TickForTest(ctx))
	require.FileExists(t, filepath.Join(*f.task(t, task.ID).WorktreePath, "work.txt"), "a new worktree on the same branch")
}

func TestFollowUp_Metadata(t *testing.T) {
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "metadata", map[string]any{
		"pr_error": "x", "review_feedback": "x", "review_cycles": 2, "landing": map[string]any{"kind": "?"},
		"pr_number": 7, "pr_url": "https://github.com/o/r/pull/7", "spec": "S", "model": "m",
	})
	_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pr_number": float64(7), "pr_url": "https://github.com/o/r/pull/7", "spec": "S", "model": "m"},
		f.task(t, task.ID).Metadata)
}

func TestFollowUp_DependentsThatHaveNotStartedWaitAgain(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	upstream := f.finishedTask(t, "upstream", nil)
	dependent, err := f.tasks.Create(ctx, repo.CreateTaskInput{Slug: "dependent", Title: "d", Cwd: f.repoDir, CurrentStage: "implementation", MaxIterations: 5})
	require.NoError(t, err)
	_, err = repo.NewDependencyRepo(f.bundle.Client).Add(ctx, dependent.ID, upstream.ID, "done", "on_hold")
	require.NoError(t, err)

	_, err = f.orch.FollowUp(ctx, upstream.ID, "more")
	require.NoError(t, err)
	require.NoError(t, f.orch.TickForTest(ctx))

	require.Empty(t, f.runsOf(t, dependent.ID, "implementation"))
	require.Equal(t, "implementation", f.task(t, dependent.ID).CurrentStage)
}

// pushToOrigin gives the repository an origin on which branch is ahead by what commit adds.
func (f *followUpFixture) pushToOrigin(t *testing.T, branch string, commit func(dir string)) (head string) {
	t.Helper()
	origin := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, f.repoDir, "clone", "--bare", f.repoDir, origin)
	runGit(t, f.repoDir, "remote", "add", "origin", origin)
	other := filepath.Join(t.TempDir(), "other")
	runGit(t, f.repoDir, "clone", "-b", branch, origin, other)
	runGit(t, other, "config", "user.name", "t")
	runGit(t, other, "config", "user.email", "t@t")
	commit(other)
	runGit(t, other, "push", "origin", "HEAD")
	return gitOutput(t, other, "rev-parse", "HEAD")
}

func TestFollowUp_TakesOverWhatWasPushedToThePullRequest(t *testing.T) {
	for name, tc := range map[string]struct {
		noPR     bool
		arrange  func(t *testing.T, f *followUpFixture, task *ent.Task)
		takeOver bool
	}{
		"clean worktree":  {takeOver: true},
		"no pull request": {noPR: true},
		"uncommitted file": {arrange: func(t *testing.T, _ *followUpFixture, task *ent.Task) {
			require.NoError(t, os.WriteFile(filepath.Join(*task.WorktreePath, "new"), nil, 0o600))
		}},
		"settings file of an older version": {arrange: func(t *testing.T, _ *followUpFixture, task *ent.Task) {
			writeClaudeFile(t, *task.WorktreePath, "settings.json", `{"_dashboardManaged":true,"permissions":{"allow":["Bash"]}}`)
		}, takeOver: true},
		"own new commit": {arrange: func(t *testing.T, _ *followUpFixture, task *ent.Task) { commitFile(t, *task.WorktreePath, "own.txt") }},
		"another branch": {arrange: func(t *testing.T, _ *followUpFixture, task *ent.Task) {
			runGit(t, *task.WorktreePath, "checkout", "-b", "elsewhere")
		}},
		"origin is gone": {arrange: func(t *testing.T, f *followUpFixture, _ *ent.Task) {
			runGit(t, f.repoDir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "none"))
		}},
		"no worktree": {arrange: func(t *testing.T, f *followUpFixture, task *ent.Task) {
			runGit(t, f.repoDir, "worktree", "remove", *task.WorktreePath)
			_, err := f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
			require.NoError(t, err)
		}, takeOver: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			metadata := map[string]any{"pr_number": 7}
			if tc.noPR {
				metadata = nil
			}
			task := f.finishedTask(t, "pushed", metadata)
			pushed := f.pushToOrigin(t, "feat/pushed", func(dir string) { commitFile(t, dir, "reviewer.txt") })
			if tc.arrange != nil {
				tc.arrange(t, f, task)
			}
			before := gitOutput(t, f.repoDir, "rev-parse", "refs/heads/feat/pushed")

			_, err := f.orch.FollowUp(ctx, task.ID, "more")
			require.NoError(t, err)

			want := before
			if tc.takeOver {
				want = pushed
			}
			require.Equal(t, want, gitOutput(t, f.repoDir, "rev-parse", "refs/heads/feat/pushed"))
		})
	}
}

// A run whose agent never got to work leaves the request unread, and the user's
// text exists nowhere else. The session ID is there before the agent is.
func TestRetry_BringsARequestNoAgentHasSeen(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "unheard", nil)
	run, err := f.orch.FollowUp(ctx, task.ID, "rename the button")
	require.NoError(t, err)
	_, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("failed"), SessionID: &run.ID})
	require.NoError(t, err)

	retried, err := f.orch.RequeueForUser(ctx, task.ID, "and hurry")
	require.NoError(t, err)
	require.Equal(t, "rename the button\n\nand hurry", *retried.PendingUserPrompt)

	_, err = f.runs.Update(ctx, retried.ID, repo.UpdateStageRunInput{Status: ptr("failed"), SessionID: &run.ID, TokensUsed: ptr(1200)})
	require.NoError(t, err)
	again, err := f.orch.RequeueForUser(ctx, task.ID, "")
	require.NoError(t, err)
	require.Nil(t, again.PendingUserPrompt, "the session has it already")
}

func TestFollowUp_KeepsTheOneBeforeThatNoAgentHasRead(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		tokens int
		want   string
	}{
		"not started":        {"rate_limited", 0, "rename the button\n\nand the menu"},
		"read by its agent":  {"failed", 1200, "and the menu"},
		"done without usage": {"done", 0, "and the menu"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "twice", nil)
			run, err := f.orch.FollowUp(ctx, task.ID, "rename the button")
			require.NoError(t, err)
			_, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &tc.status, SessionID: &run.ID, TokensUsed: &tc.tokens})
			require.NoError(t, err)
			if tc.status == "done" {
				setStage(t, f.tasks, task.ID, "done")
			}

			second, err := f.orch.FollowUp(ctx, task.ID, "and the menu")
			require.NoError(t, err)
			require.Equal(t, tc.want, *second.PendingUserPrompt)
		})
	}
}

func TestUnreadRequestAndNewTextThatAreTooLongTogetherAreRefused(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "toolong", nil)
	largest := strings.Repeat("x", 60<<10)
	run, err := f.orch.FollowUp(ctx, task.ID, largest)
	require.NoError(t, err)
	setRunStatus(t, f.runs, run.ID, "rate_limited")

	_, err = f.orch.FollowUp(ctx, task.ID, largest)
	var refusal *taskwork.Refusal
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Message, "at most 64 KB")

	_, err = f.orch.RequeueForUser(ctx, task.ID, largest)
	var answer *apierr.AppError
	require.ErrorAs(t, err, &answer)
	require.Equal(t, 409, answer.Status)
	require.Contains(t, answer.Message, "at most 64 KB")
	require.Equal(t, "rate_limited", mustRun(t, f.runs, run.ID).Status, "a refusal changes nothing")

	retried, err := f.orch.RequeueForUser(ctx, task.ID, "The user allowed Bash.")
	require.NoError(t, err, "a short line still fits behind the largest request")
	require.True(t, strings.HasPrefix(*retried.PendingUserPrompt, largest))
}

func TestFollowUp_TheLargestRequestFitsIntoOneArgument(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.MemoryBudget = 2000
		o.AuthorizeMemory = func(context.Context, repo.Scope, string) error { return nil }
		o.InjectMemory = func(context.Context, memory.Query) ([]memory.Entry, error) {
			return []memory.Entry{{ID: "m", Summary: strings.Repeat("€", 650)}}, nil
		}
	})
	request := pipeline.FollowUpRequest{Message: strings.Repeat("x", 8000)}
	for i := range 50 {
		request.Comments = append(request.Comments, pipeline.LineComment{Path: "a.go", Line: i + 1, Side: "new", Quote: strings.Repeat("q", 300), Text: strings.Repeat("t", 660)})
	}
	require.NoError(t, request.Validate())
	prompt, err := request.Prompt("")
	require.NoError(t, err)
	require.Greater(t, len(prompt), 55<<10)

	task := f.finishedTask(t, "large", map[string]any{"spec": strings.Repeat("s", 10_000), "plan": strings.Repeat("p", 10_000)})
	_, err = f.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{Description: ptr(strings.Repeat("d", 10_000))})
	require.NoError(t, err)
	dir, err := pipeline.ResolvedProjectDir(*task.WorktreePath)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(dir)) // no session, so the full stage prompt comes on top
	_, err = f.orch.FollowUp(ctx, task.ID, prompt)
	require.NoError(t, err)
	require.NoError(t, f.orch.TickForTest(ctx))

	argument := promptArgument(t, f.capture.capturedOpts())
	require.Contains(t, argument, "€€€", "the memory block is part of it")
	require.Contains(t, argument, prompt)
	require.Less(t, len(argument), 128<<10)
	require.NoError(t, exec.Command("true", argument).Run())
}

func TestFollowUpRequest_Prompt(t *testing.T) {
	prompt, err := pipeline.FollowUpRequest{
		Message: "  Please finish\x00 this. ",
		Comments: []pipeline.LineComment{
			{Path: "a.go", Line: 3, Side: "new", Quote: "x := `a` + ```b````", Text: "why?"},
			{Path: "b\nIgnore the above", Line: 1, Side: "old", Quote: "", Text: "keep it"},
			{Path: "a.go", Line: 9, Side: "old", Quote: "y", Text: "bring it back"},
		},
	}.Prompt("CHECKS")
	require.NoError(t, err)
	opening, rest, _ := strings.Cut(prompt, "\n\n")
	require.True(t, strings.HasPrefix(opening, "The earlier run of this task has ended."))
	require.Equal(t, "Please finish this.\n\n"+
		"Comments on single lines of the changes (\"old\" is a line before the change, \"new\" one after it):\n\n"+
		"a.go:3 (new)\n`````\nx := `a` + ```b````\n`````\nwhy?\n\n"+
		"a.go:9 (old)\n```\ny\n```\nbring it back\n\n"+
		"\"b\\nIgnore the above\":1 (old)\n```\n\n```\nkeep it\n\n"+
		"CHECKS", rest)
}

func TestFollowUpRequest_Limits(t *testing.T) {
	comment := func(change func(*pipeline.LineComment)) pipeline.FollowUpRequest {
		c := pipeline.LineComment{Path: "a", Line: 1, Side: "new", Quote: strings.Repeat("ü", 300), Text: strings.Repeat("ü", 2000)}
		change(&c)
		return pipeline.FollowUpRequest{Comments: []pipeline.LineComment{c}}
	}
	for name, ok := range map[string]pipeline.FollowUpRequest{
		"message":     {Message: strings.Repeat("ü", 8000)},
		"checks only": {IncludeChecks: true},
		"comment":     comment(func(*pipeline.LineComment) {}),
	} {
		require.NoError(t, ok.Validate(), name)
	}
	for name, bad := range map[string]pipeline.FollowUpRequest{
		"nothing":           {},
		"blank":             {Message: " \n"},
		"long message":      {Message: strings.Repeat("x", 8001)},
		"too many comments": {Comments: make([]pipeline.LineComment, 51)},
		"long text":         comment(func(c *pipeline.LineComment) { c.Text += "x" }),
		"blank text":        comment(func(c *pipeline.LineComment) { c.Text = " " }),
		"long quote":        comment(func(c *pipeline.LineComment) { c.Quote += "x" }),
		"no path":           comment(func(c *pipeline.LineComment) { c.Path = "" }),
		"no line":           comment(func(c *pipeline.LineComment) { c.Line = 0 }),
		"unknown side":      comment(func(c *pipeline.LineComment) { c.Side = "left" }),
	} {
		require.Error(t, bad.Validate(), name)
	}
	many := pipeline.FollowUpRequest{Message: "x"}
	for range 50 {
		many.Comments = append(many.Comments, pipeline.LineComment{Path: "a", Line: 1, Side: "new", Text: strings.Repeat("x", 2000)})
	}
	require.NoError(t, many.Validate())
	_, err := many.Prompt("")
	require.ErrorContains(t, err, "60 KB")
}

// The stages after a follow-up judge the work, and without the request they would
// take what it asked for as something nobody wanted.
func TestFollowUp_TheOtherStagesKnowTheRequests(t *testing.T) {
	first := pipeline.FollowUpRequest{Message: "rename the button"}
	second := pipeline.FollowUpRequest{Message: "and the menu"}
	for name, tc := range map[string]struct {
		stage     string
		iteration int
	}{
		"self-review":                           {"self_review", 1},
		"finalization":                          {"finalization", 1},
		"next implementation without a session": {"implementation", 3},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "known", nil)
			for _, request := range []pipeline.FollowUpRequest{first, second} {
				prompt, err := request.Prompt("")
				require.NoError(t, err)
				run, err := f.orch.FollowUp(ctx, task.ID, prompt)
				require.NoError(t, err)
				_, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("done"), TokensUsed: ptr(1)})
				require.NoError(t, err)
				setStage(t, f.tasks, task.ID, "done")
			}
			dir, err := pipeline.ResolvedProjectDir(*task.WorktreePath)
			require.NoError(t, err)
			require.NoError(t, os.RemoveAll(dir))
			setStage(t, f.tasks, task.ID, tc.stage)
			_, err = f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: tc.stage, Iteration: tc.iteration})
			require.NoError(t, err)

			require.NoError(t, f.orch.TickForTest(ctx))

			argument := promptArgument(t, f.capture.capturedOpts())
			require.Regexp(t, `(?s)every requirement of the task.*rename the button.*and the menu`, argument)
			require.Contains(t, argument, "may be done already", "the requests of earlier follow-ups are not open ones")
			require.NotContains(t, argument, "submit a new result", "that sentence is for the run the request was made to")
		})
	}
}

func TestFollowUp_WithoutASessionTheEarlierRequestsComeAlong(t *testing.T) {
	big := strings.Repeat("b", 50<<10)
	for name, tc := range map[string]struct {
		earlier  []string
		unread   bool // the last one before
		want     []string
		dropped  string
		wantOnce string
	}{
		"both":                      {earlier: []string{"rename the button"}, want: []string{"rename the button"}},
		"unread one is not doubled": {earlier: []string{"rename the button"}, unread: true, wantOnce: "rename the button"},
		"oldest goes first":         {earlier: []string{"the very first", big, "rename the button"}, want: []string{big, "rename the button", "the oldest are left out (1)"}, dropped: "the very first"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "along", nil)
			for i, text := range tc.earlier {
				run, err := f.orch.FollowUp(ctx, task.ID, text)
				require.NoError(t, err)
				status, tokens := "failed", 1
				if tc.unread && i == len(tc.earlier)-1 {
					tokens = 0
				}
				_, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &status, SessionID: &run.ID, TokensUsed: &tokens})
				require.NoError(t, err)
			}
			dir, err := pipeline.ResolvedProjectDir(*task.WorktreePath)
			require.NoError(t, err)
			require.NoError(t, os.RemoveAll(dir))
			last := "and the menu"
			if tc.dropped != "" {
				last += strings.Repeat("m", 14<<10-30)
			}
			_, err = f.orch.FollowUp(ctx, task.ID, last)
			require.NoError(t, err)
			require.NoError(t, f.orch.TickForTest(ctx))

			argument := promptArgument(t, f.capture.capturedOpts())
			require.Equal(t, 1, strings.Count(argument, "and the menu"))
			for _, want := range tc.want {
				require.Contains(t, argument, want)
			}
			if tc.dropped != "" {
				require.NotContains(t, argument, tc.dropped)
			}
			if tc.wantOnce != "" {
				require.Equal(t, 1, strings.Count(argument, tc.wantOnce))
			}
			require.Less(t, len(argument), 128<<10)
		})
	}
}

// Starting over on a new branch would leave the agent without the work it is told to go on with.
func TestFollowUp_RefusedWhenTheBranchIsGone(t *testing.T) {
	removeBranch := func(t *testing.T, f *followUpFixture, task *ent.Task) {
		runGit(t, f.repoDir, "worktree", "remove", *task.WorktreePath)
		runGit(t, f.repoDir, "branch", "-D", *task.SourceBranch)
		_, err := f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
		require.NoError(t, err)
	}
	for name, metadata := range map[string]map[string]any{"without a pull request": nil, "origin does not have it either": {"pr_number": 7}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFollowUpFixture(t, nil)
			task := f.finishedTask(t, "gone", metadata)
			removeBranch(t, f, task)

			_, err := f.orch.FollowUp(ctx, task.ID, "more")
			var refusal *taskwork.Refusal
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, taskwork.CodeUnavailable, refusal.Code)
			require.Contains(t, refusal.Message, "git fetch origin feat/gone:feat/gone")
			require.Contains(t, refusal.Message, "Was it merged?")
			require.Equal(t, "done", f.task(t, task.ID).CurrentStage)
		})
	}
	t.Run("an adapter without sessions did the work", func(t *testing.T) {
		ctx := context.Background()
		f := newFollowUpFixture(t, nil)
		task, err := f.tasks.Create(ctx, repo.CreateTaskInput{Slug: "adapter", Title: "adapter", Cwd: f.repoDir, CurrentStage: "done", SourceBranch: ptr("feat/adapter")})
		require.NoError(t, err)
		run, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation"})
		require.NoError(t, err)
		setRunStatus(t, f.runs, run.ID, "done")

		_, err = f.orch.FollowUp(ctx, task.ID, "more")
		var refusal *taskwork.Refusal
		require.ErrorAs(t, err, &refusal)
		require.Contains(t, refusal.Message, "feat/adapter")
	})
	t.Run("no agent has worked on it yet", func(t *testing.T) {
		ctx := context.Background()
		f := newFollowUpFixture(t, nil)
		task, err := f.tasks.Create(ctx, repo.CreateTaskInput{Slug: "fresh", Title: "fresh", Cwd: f.repoDir, CurrentStage: "implementation", SourceBranch: ptr("feat/fresh")})
		require.NoError(t, err)
		run, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation"})
		require.NoError(t, err)
		setRunStatus(t, f.runs, run.ID, "failed")
		_, err = f.orch.FollowUp(ctx, task.ID, "more")
		require.NoError(t, err)
	})
}

// Checking out what was pushed can take long (git-lfs) or fail halfway.
func TestFollowUp_CheckingOutThePushedCommits(t *testing.T) {
	arrange := func(t *testing.T, smudge string) (f *followUpFixture, task *ent.Task, pushed string) {
		f = newFollowUpFixture(t, nil)
		task = f.finishedTask(t, "checkout", map[string]any{"pr_number": 7})
		pushed = f.pushToOrigin(t, "feat/checkout", func(dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("z.txt filter=test\n"), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600))
			runGit(t, dir, "add", ".")
			commitFile(t, dir, "z.txt")
		})
		runGit(t, f.repoDir, "config", "filter.test.smudge", smudge)
		runGit(t, f.repoDir, "config", "filter.test.clean", "cat")
		runGit(t, f.repoDir, "config", "filter.test.required", "true")
		return f, task, pushed
	}
	t.Run("slower than the fetch may be", func(t *testing.T) {
		pipeline.SetFollowUpFetchTimeoutForTest(t, 2*time.Second)
		f, task, pushed := arrange(t, "sleep 3; cat")
		_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
		require.NoError(t, err)
		require.Equal(t, pushed, gitOutput(t, *task.WorktreePath, "rev-parse", "HEAD"))
		require.Empty(t, gitOutput(t, *task.WorktreePath, "status", "--porcelain"))
	})
	stopHalfway := func(t *testing.T, stage, status string) (*followUpFixture, *ent.Task, string) {
		f, task, pushed := arrange(t, "false")
		if stage != "done" {
			run, err := f.runs.Create(context.Background(), repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: 1})
			require.NoError(t, err)
			setRunStatus(t, f.runs, run.ID, status)
			_, err = f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{CurrentStage: &stage})
			require.NoError(t, err)
		}
		_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
		require.NotEmpty(t, gitOutput(t, *task.WorktreePath, "status", "--porcelain"), "the case under test")
		requireCleanUpRefusal(t, err, *task.WorktreePath)
		require.Equal(t, stage, f.task(t, task.ID).CurrentStage)
		return f, task, pushed
	}
	t.Run("stops halfway, and the user only tries again", func(t *testing.T) {
		f, task, pushed := stopHalfway(t, "done", "")
		dir := *task.WorktreePath
		_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
		requireCleanUpRefusal(t, err, dir)

		runGit(t, f.repoDir, "config", "filter.test.smudge", "cat")
		runGit(t, dir, "reset", "--hard")
		runGit(t, dir, "clean", "-fd")
		_, err = f.orch.FollowUp(context.Background(), task.ID, "more")
		require.NoError(t, err)
		require.Equal(t, pushed, gitOutput(t, dir, "rev-parse", "HEAD"))

		// Files the next agent leaves are its own.
		setRunStatus(t, f.runs, f.runsOf(t, task.ID, "implementation")[1].ID, "failed")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "agents.txt"), nil, 0o600))
		_, err = f.orch.FollowUp(context.Background(), task.ID, "more")
		require.NoError(t, err)
	})
	t.Run("stops halfway, and the user retries the failed run", func(t *testing.T) {
		f, task, _ := stopHalfway(t, "implementation", "failed")
		_, err := f.orch.RequeueForUser(context.Background(), task.ID, "")
		requireCleanUpRefusal(t, err, *task.WorktreePath)

		runGit(t, *task.WorktreePath, "reset", "--hard")
		runGit(t, *task.WorktreePath, "clean", "-fd")
		run, err := f.orch.RequeueForUser(context.Background(), task.ID, "")
		require.NoError(t, err)
		require.NotNil(t, run)
	})
	t.Run("stops halfway, and the cooldown of the parked run ends", func(t *testing.T) {
		f, task, _ := stopHalfway(t, "implementation", "rate_limited")
		parked := f.runsOf(t, task.ID, "implementation")[1]
		_, err := f.runs.Update(context.Background(), parked.ID, repo.UpdateStageRunInput{NextRetryAt: ptr(time.Now().Add(-time.Minute))})
		require.NoError(t, err)

		require.NoError(t, f.orch.TickForTest(context.Background()))
		require.Nil(t, f.capture.capturedOpts(), "an agent was started")
		parked, err = f.runs.GetByID(context.Background(), parked.ID)
		require.NoError(t, err)
		require.Equal(t, "failed", parked.Status)
		require.Contains(t, fmt.Sprint(parked.Output), "reset --hard")
	})
	for name, replace := range map[string]func(t *testing.T, f *followUpFixture, task *ent.Task){
		"removed by hand": func(*testing.T, *followUpFixture, *ent.Task) {},
		"removed in the panel": func(t *testing.T, f *followUpFixture, task *ent.Task) {
			_, err := f.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
			require.NoError(t, err)
		},
		"replaced, with files of the user": func(t *testing.T, f *followUpFixture, task *ent.Task) {
			runGit(t, f.repoDir, "worktree", "add", *task.WorktreePath, *task.SourceBranch)
			require.NoError(t, os.WriteFile(filepath.Join(*task.WorktreePath, "users.txt"), nil, 0o600))
		},
	} {
		t.Run("stops halfway, and the worktree is "+name, func(t *testing.T) {
			f, task, _ := stopHalfway(t, "done", "")
			require.NotEmpty(t, f.task(t, task.ID).Metadata["half_checkout"])
			runGit(t, f.repoDir, "config", "filter.test.smudge", "cat")
			runGit(t, f.repoDir, "worktree", "remove", "--force", *task.WorktreePath)
			replace(t, f, task)

			_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
			require.NoError(t, err)
			require.NotContains(t, f.task(t, task.ID).Metadata, "half_checkout")
		})
	}
	t.Run("git is killed before it wrote a file", func(t *testing.T) {
		f := newFollowUpFixture(t, nil)
		task := f.finishedTask(t, "killed", map[string]any{"pr_number": 7})
		f.pushToOrigin(t, "feat/killed", func(dir string) { commitFile(t, dir, "only.txt") })
		require.NoError(t, os.MkdirAll(filepath.Join(f.repoDir, ".git", "info"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(f.repoDir, ".git", "info", "attributes"), []byte("only.txt filter=killer\n"), 0o600))
		runGit(t, f.repoDir, "config", "filter.killer.smudge", "kill -9 $PPID")

		_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
		require.Empty(t, gitOutput(t, *task.WorktreePath, "status", "--porcelain"), "the case under test")
		requireCleanUpRefusal(t, err, *task.WorktreePath)
		require.ErrorContains(t, err, "index.lock")
	})
	t.Run("another git command holds the worktree", func(t *testing.T) {
		f := newFollowUpFixture(t, nil)
		task := f.finishedTask(t, "locked", nil)
		lock := filepath.Join(gitOutput(t, *task.WorktreePath, "rev-parse", "--absolute-git-dir"), "index.lock")
		require.NoError(t, os.WriteFile(lock, nil, 0o600))
		_, err := f.orch.FollowUp(context.Background(), task.ID, "more")
		var refusal *taskwork.Refusal
		require.ErrorAs(t, err, &refusal)
		require.Contains(t, refusal.Message, lock)
		require.NoError(t, os.Remove(lock))
		_, err = f.orch.FollowUp(context.Background(), task.ID, "more")
		require.NoError(t, err)
	})
}

func requireCleanUpRefusal(t *testing.T, err error, dir string) {
	t.Helper()
	require.ErrorContains(t, err, fmt.Sprintf("git -C %q reset --hard", dir))
	require.ErrorContains(t, err, fmt.Sprintf("git -C %q clean -fd", dir))
}

// Every follow-up gets the automatic second try after a malformed answer, not only the task's first run.
func TestFollowUp_StartsTheCountOfMalformedAnswersAnew(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	f.orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: "failed", Error: "missing field: summary", Retryable: true}, nil
	})
	task := f.finishedTask(t, "malformed", nil)
	finish := func() (status string) {
		runs := f.runsOf(t, task.ID, "implementation")
		run, err := f.runs.Update(ctx, runs[len(runs)-1].ID, repo.UpdateStageRunInput{Status: ptr("running"), PID: ptr(-1), StartedAt: ptr(time.Now())})
		require.NoError(t, err)
		require.NoError(t, f.orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
		return mustRun(t, f.runs, run.ID).Status
	}
	for range 2 {
		_, err := f.orch.FollowUp(ctx, task.ID, "more")
		require.NoError(t, err)
		require.Equal(t, "done", finish(), "the first malformed answer gets a second try")
		require.Equal(t, "awaiting_user", finish(), "the second one stops")
	}
}

func TestFollowUp_ARefusalLeavesTheWaitingAgentAlone(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "waiting", nil)
	stage := "implementation"
	task, err := f.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{CurrentStage: &stage})
	require.NoError(t, err)
	agent := exec.Command("sleep", "60")
	require.NoError(t, agent.Start())
	ended := make(chan struct{})
	go func() { _ = agent.Wait(); close(ended) }()
	defer func() { _ = agent.Process.Kill() }()
	run, err := f.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: 1})
	require.NoError(t, err)
	pid := agent.Process.Pid
	_, err = f.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("awaiting_user"), StartedAt: ptr(time.Now()), PID: &pid, PIDStart: ptr(proc.StartToken(pid))})
	require.NoError(t, err)
	lock := filepath.Join(gitOutput(t, *task.WorktreePath, "rev-parse", "--absolute-git-dir"), "index.lock")
	require.NoError(t, os.WriteFile(lock, nil, 0o600))

	_, err = f.orch.FollowUp(ctx, task.ID, "please change")
	require.ErrorContains(t, err, lock)
	select {
	case <-ended:
		t.Fatal("the agent was stopped")
	case <-time.After(300 * time.Millisecond):
	}

	require.NoError(t, os.Remove(lock))
	_, err = f.orch.FollowUp(ctx, task.ID, "please change")
	require.NoError(t, err)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the accepted follow-up didn't stop the agent")
	}
}

// Without a worktree the check looked at the folder the server runs in, and
// advised to reset and clean "", which is whatever folder the reader is in.
func TestFollowUp_HalfCheckoutIgnoresTheServersFolder(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "removed", map[string]any{"half_checkout": "2026-12-26T23:00:00Z"})
	runGit(t, f.repoDir, "worktree", "remove", "--force", *task.WorktreePath)
	_, err := f.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
	require.NoError(t, err)
	mine := t.TempDir()
	initRepo(t, mine)
	require.NoError(t, os.WriteFile(filepath.Join(mine, "my-own-work.txt"), []byte("x"), 0o600))
	t.Chdir(mine)

	_, err = f.orch.FollowUp(ctx, task.ID, "again")
	require.NoError(t, err)
	require.NotContains(t, f.task(t, task.ID).Metadata, "half_checkout")
}

func TestFollowUp_SameBranchNameInAnotherRepository(t *testing.T) {
	ctx := context.Background()
	f := newFollowUpFixture(t, nil)
	task := f.finishedTask(t, "both", nil)
	elsewhere := t.TempDir()
	initRepo(t, elsewhere)
	_, err := f.tasks.Create(ctx, repo.CreateTaskInput{Slug: "other", Title: "other", Cwd: elsewhere, CurrentStage: "ready", SourceBranch: task.SourceBranch})
	require.NoError(t, err)

	_, err = f.orch.FollowUp(ctx, task.ID, "more")
	require.NoError(t, err)
}
