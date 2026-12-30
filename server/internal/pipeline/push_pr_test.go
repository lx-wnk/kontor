package pipeline_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// makeFinalizationOrchestrator builds an orchestrator with the given
// OrchestratorOptions overrides applied on top of the minimal repo set every
// orchestrator requires.
func makeFinalizationOrchestrator(t *testing.T, configure func(*pipeline.OrchestratorOptions)) *pipeline.PipelineOrchestrator {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	opts := pipeline.OrchestratorOptions{
		TaskRepo:       repo.NewTaskRepo(bundle.Client),
		StageRunRepo:   repo.NewStageRunRepo(bundle.Client),
		PermissionRepo: repo.NewPermissionRepo(bundle.Client),
		AuditRepo:      repo.NewAuditEventRepo(bundle.Client),
		ConfigRepo:     repo.NewPipelineConfigRepo(bundle.Client),
	}
	if configure != nil {
		configure(&opts)
	}
	orch, err := pipeline.NewOrchestrator(opts)
	require.NoError(t, err)
	return orch
}

func worktreeTask() *ent.Task {
	return &ent.Task{
		ID:           "task-1",
		Slug:         "my-task",
		Title:        "add foo",
		WorktreePath: ptr("/tmp/wt-my-task"),
		SourceBranch: ptr("feat/my-task"),
	}
}

func finalizationRun() *ent.StageRun {
	return &ent.StageRun{ID: "run-1", Stage: "finalization"}
}

func failIfCalled(t *testing.T, name string) {
	t.Helper()
	t.Fatalf("%s must not be called", name)
}

func TestDecideFinalization_CleanPushed_CreatesPR(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string { return "" }
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			return 42, "https://github.com/lx-wnk/kontor/pull/42", nil
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{"summary": "done"})

	done, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
	require.Equal(t, 42, done.MetadataPatch["pr_number"])
	require.Equal(t, "https://github.com/lx-wnk/kontor/pull/42", done.MetadataPatch["pr_url"])
}

func TestDecideFinalization_Dirty_Fails(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string { return "uncommitted files (1): go.work.sum" }
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			failIfCalled(t, "CreatePRFn")
			return 0, "", nil
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	fail, ok := transition.(pipeline.FailTransition)
	require.True(t, ok, "expected FailTransition, got %T", transition)
	require.Contains(t, fail.Reason, "unpushed work: uncommitted files (1): go.work.sum")
}

func TestDecideFinalization_UnpushedPushSucceeds_CreatesPR(t *testing.T) {
	ctx := context.Background()
	pushCalled := false
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.PushFn = func(ctx context.Context, task *ent.Task) error {
			pushCalled = true
			return nil
		}
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string { return "" }
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			return 7, "https://github.com/lx-wnk/kontor/pull/7", nil
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	require.True(t, pushCalled, "PushFn must be called when push is allowed")
	done, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
	require.Equal(t, 7, done.MetadataPatch["pr_number"])
}

func TestDecideFinalization_UnpushedPushFails(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.PushFn = func(ctx context.Context, task *ent.Task) error {
			return errors.New("remote rejected")
		}
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			failIfCalled(t, "CreatePRFn")
			return 0, "", nil
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	fail, ok := transition.(pipeline.FailTransition)
	require.True(t, ok, "expected FailTransition, got %T", transition)
	require.Contains(t, fail.Reason, "git push failed")
	require.Contains(t, fail.Reason, "remote rejected")
}

func TestDecideFinalization_PushDisabled_DoneWithoutChecks(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = false
		o.PushFn = func(ctx context.Context, task *ent.Task) error {
			failIfCalled(t, "PushFn")
			return nil
		}
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string {
			failIfCalled(t, "UnpushedWorkFn")
			return "uncommitted files (1): go.work.sum"
		}
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			failIfCalled(t, "CreatePRFn")
			return 0, "", nil
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	done, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
	require.Nil(t, done.MetadataPatch)
}

func TestDecideFinalization_PRCreateFails_DoneWithWarning(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string { return "" }
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			return 0, "", errors.New("gh: not logged in")
		}
	})

	transition := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	done, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
	require.Contains(t, done.MetadataPatch["pr_error"], "not logged in")
	require.NotContains(t, done.MetadataPatch, "pr_url")
}

func TestDecideFinalization_ExistingPRIdempotent(t *testing.T) {
	ctx := context.Background()
	calls := 0
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string { return "" }
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			calls++
			return 9, "https://github.com/lx-wnk/kontor/pull/9", nil
		}
	})

	first := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})
	second := orch.DecideCompletedTransitionForTest(ctx, worktreeTask(), finalizationRun(), map[string]any{})

	for _, transition := range []pipeline.StageTransition{first, second} {
		done, ok := transition.(pipeline.DoneTransition)
		require.True(t, ok, "expected DoneTransition, got %T", transition)
		require.Equal(t, 9, done.MetadataPatch["pr_number"])
	}
	// The pipeline always calls CreatePRFn on each finalization; idempotency
	// lives inside ProductionCreatePRFn (findExistingPR), not the pipeline itself.
	require.Equal(t, 2, calls, "pipeline delegates both calls; ProductionCreatePRFn owns the idempotency guard")
}

func TestDecideFinalization_NoWorktree_Passthrough(t *testing.T) {
	ctx := context.Background()
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.UnpushedWorkFn = func(ctx context.Context, task *ent.Task) string {
			failIfCalled(t, "UnpushedWorkFn")
			return ""
		}
		o.PushFn = func(ctx context.Context, task *ent.Task) error {
			failIfCalled(t, "PushFn")
			return nil
		}
		o.CreatePRFn = func(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
			failIfCalled(t, "CreatePRFn")
			return 0, "", nil
		}
	})

	task := &ent.Task{ID: "task-2", Slug: "no-worktree-task", Title: "add bar"}
	transition := orch.DecideCompletedTransitionForTest(ctx, task, finalizationRun(), map[string]any{"summary": "done"})

	done, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
	require.Nil(t, done.MetadataPatch)
}

func TestResolveBase(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	repoDir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repoDir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q", "-b", "develop")
	git("commit", "-q", "--allow-empty", "-m", "init")

	own := "feat/x"
	task := &ent.Task{Slug: "x", Cwd: repoDir, SourceBranch: &own}
	wt, branch, err := pipeline.EnsureTaskWorktree(ctx, task, filepath.Join(t.TempDir(), "wt"))
	require.NoError(t, err)
	require.Equal(t, own, branch)

	t.Run("no origin HEAD falls back to the branch the worktree was forked from", func(t *testing.T) {
		require.Equal(t, "develop", pipeline.ResolveBaseForTest(ctx, wt, branch, task))
	})
	t.Run("a worktree without a recorded fork leaves the base to gh, never the own branch", func(t *testing.T) {
		require.Empty(t, pipeline.ResolveBaseForTest(ctx, repoDir, "feat/older", &ent.Task{SourceBranch: ptr("feat/older")}))
	})
	t.Run("origin HEAD names the default branch", func(t *testing.T) {
		git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		require.Equal(t, "trunk", pipeline.ResolveBaseForTest(ctx, wt, branch, task))
	})
	t.Run("the task's target branch wins", func(t *testing.T) {
		withTarget := *task
		withTarget.TargetBranch = ptr("release/2")
		require.Equal(t, "release/2", pipeline.ResolveBaseForTest(ctx, wt, branch, &withTarget))
	})
	t.Run("a target branch equal to the own branch is skipped", func(t *testing.T) {
		withTarget := *task
		withTarget.TargetBranch = &own
		require.Equal(t, "trunk", pipeline.ResolveBaseForTest(ctx, wt, branch, &withTarget))
	})
}

func TestBuildPRBody_Format(t *testing.T) {
	task := &ent.Task{ID: "task-3", Slug: "my-task", Title: "add foo"}
	finOutput := map[string]any{
		"summary":   "Implemented foo end to end.",
		"testPlan":  []any{"run pnpm test", "open the app and click foo"},
		"openTodos": []any{"wire the retry button"},
	}
	selfReviewOutput := map[string]any{
		"findings": []any{
			map[string]any{"severity": "high", "description": "no input validation", "file": "foo.go"},
			map[string]any{"severity": "low", "description": "minor naming nit", "file": "foo.go"},
		},
	}

	body := pipeline.BuildPRBodyForTest(task, finOutput, selfReviewOutput, false)

	require.Contains(t, body, "- [ ] run pnpm test")
	require.Contains(t, body, "- [ ] open the app and click foo")
	require.Contains(t, body, "wire the retry button")
	require.Contains(t, body, "[high] no input validation (foo.go)")
	require.NotContains(t, body, "minor naming nit", "low-severity findings must not appear in Known Issues")
	require.Contains(t, body, "Kontor task: `my-task`")
	require.Contains(t, body, "Generated with")
}

// TestProductionCreatePRFn_ReusesExistingPR exercises the findExistingPR
// code path inside ProductionCreatePRFn using a PATH-injected fake gh
// binary. The fake returns an existing open PR for pr list and fails for any
// other subcommand, so the test asserts that pr create is never reached.
func TestProductionCreatePRFn_ReusesExistingPR(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake sh script not supported on windows")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "list" ]; then
  echo '[{"number":7,"url":"https://github.com/lx-wnk/kontor/pull/7"}]'
  exit 0
fi
echo "unexpected gh call: $*" >&2
exit 1
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	number, url, err := pipeline.ProductionCreatePRFn(
		context.Background(), dir, "feat/my-task", "develop", "feat: my task", "body", true,
	)
	require.NoError(t, err)
	require.Equal(t, 7, number)
	require.Equal(t, "https://github.com/lx-wnk/kontor/pull/7", url)
}

func TestDeriveConventionalTitle(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  string
	}{
		{"already prefixed feat", "feat: add foo", "feat: add foo"},
		{"already prefixed with scope", "fix(api): handle nil", "fix(api): handle nil"},
		{"unprefixed gets feat", "add foo", "feat: add foo"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := &ent.Task{Title: tc.title}
			require.Equal(t, tc.want, pipeline.DeriveConventionalTitleForTest(task))
		})
	}
}

func TestDecideFinalization_ReleasesSpawnArtefactsBeforeDirtyCheck(t *testing.T) {
	released := false
	orch := makeFinalizationOrchestrator(t, func(o *pipeline.OrchestratorOptions) {
		o.AllowGitPush = true
		o.UnpushedWorkFn = func(context.Context, *ent.Task) string {
			if released {
				return ""
			}
			return "uncommitted files (1): go.work.sum"
		}
	})
	orch.RegisterSpawnCleanupForTest("run-1", func() { released = true })

	transition := orch.DecideCompletedTransitionForTest(context.Background(), worktreeTask(), finalizationRun(), map[string]any{})

	_, ok := transition.(pipeline.DoneTransition)
	require.True(t, ok, "expected DoneTransition, got %T", transition)
}

func TestApplyDone_MergesPatchIntoStoredMetadataNotSnapshot(t *testing.T) {
	ctx := context.Background()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo:       taskRepo,
		StageRunRepo:   srRepo,
		PermissionRepo: repo.NewPermissionRepo(bundle.Client),
		AuditRepo:      repo.NewAuditEventRepo(bundle.Client),
		ConfigRepo:     repo.NewPipelineConfigRepo(bundle.Client),
	})
	require.NoError(t, err)

	task, err := taskRepo.Create(ctx, repo.CreateTaskInput{
		Slug: "done-merge", Title: "Done Merge", Cwd: t.TempDir(), CurrentStage: "finalization",
		Priority: "medium", MaxIterations: 3, Metadata: map[string]any{"written_meanwhile": "yes"},
	})
	require.NoError(t, err)
	sr, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "finalization", SessionName: "done-merge-0"})
	require.NoError(t, err)
	stale := *task
	stale.Metadata = nil

	_, err = orch.ApplyTransitionForTest(ctx, &stale, sr, pipeline.DoneTransition{MetadataPatch: map[string]any{"pr_number": 3}})
	require.NoError(t, err)

	updated, err := taskRepo.GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "yes", updated.Metadata["written_meanwhile"])
	require.InDelta(t, 3, updated.Metadata["pr_number"], 0)
}

// asyncFinalizationFixture seeds a worktree task whose finalization run has
// completed, wired with the given push stub and a counting PR stub.
func asyncFinalizationFixture(t *testing.T, pushFn func(context.Context, *ent.Task) error, prCalls *atomic.Int32) (*pipeline.PipelineOrchestrator, repo.TaskRepo, repo.StageRunRepo, *ent.Task, *ent.StageRun) {
	t.Helper()
	ctx := context.Background()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo:         taskRepo,
		StageRunRepo:     srRepo,
		PermissionRepo:   repo.NewPermissionRepo(bundle.Client),
		AuditRepo:        repo.NewAuditEventRepo(bundle.Client),
		ConfigRepo:       repo.NewPipelineConfigRepo(bundle.Client),
		AllowGitPush:     true,
		RemoveWorktreeFn: func(context.Context, *ent.Task, bool) error { return nil },
		PushFn:           pushFn,
		UnpushedWorkFn:   func(context.Context, *ent.Task) string { return "" },
		CreatePRFn: func(context.Context, string, string, string, string, string, bool) (int, string, error) {
			prCalls.Add(1)
			return 7, "https://github.com/lx-wnk/kontor/pull/7", nil
		},
	})
	require.NoError(t, err)
	orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: "completed", Output: map[string]any{}}, nil
	})

	task, run := makeRunningStageRunAtStage(t, ctx, taskRepo, srRepo, "async-push", "finalization")
	task, err = taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{WorktreePath: ptr(t.TempDir())})
	require.NoError(t, err)
	return orch, taskRepo, srRepo, task, run
}

func TestFinalizationPush_TickReturnsWhilePushBlocksAndStartsItOnce(t *testing.T) {
	ctx := context.Background()
	release := make(chan struct{})
	var pushes, prs atomic.Int32
	orch, taskRepo, _, task, run := asyncFinalizationFixture(t, func(context.Context, *ent.Task) error {
		pushes.Add(1)
		<-release
		return nil
	}, &prs)

	returned := make(chan error, 1)
	go func() { returned <- orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}) }()
	select {
	case err := <-returned:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("tick blocked on the push")
	}
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
	require.True(t, orch.FinalizationPushInFlightForTest(task.ID))

	close(release)
	require.Eventually(t, func() bool { return !orch.FinalizationPushInFlightForTest(task.ID) }, 2*time.Second, 5*time.Millisecond)

	updated, err := taskRepo.GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "done", updated.CurrentStage)
	require.Equal(t, int32(1), pushes.Load(), "a second tick must not start a second push")
	require.Equal(t, int32(1), prs.Load())
}

func TestFinalizationPush_CancelDuringPush_StaysCancelledWithoutPR(t *testing.T) {
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	var prs atomic.Int32
	orch, taskRepo, srRepo, task, run := asyncFinalizationFixture(t, func(context.Context, *ent.Task) error {
		close(started)
		<-release
		return nil
	}, &prs)

	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
	<-started
	cancelled := "cancelled"
	_, err := taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{CurrentStage: &cancelled})
	require.NoError(t, err)
	orch.NotifyTaskTerminated(ctx, task.ID, cancelled)
	close(release)
	require.Eventually(t, func() bool { return !orch.FinalizationPushInFlightForTest(task.ID) }, 2*time.Second, 5*time.Millisecond)

	updated, err := taskRepo.GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", updated.CurrentStage)
	updatedRun, err := srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", updatedRun.Status)
	require.Equal(t, int32(0), prs.Load(), "a cancelled task must not get a PR")
}

func TestApplyDone_RefusesTerminalTask(t *testing.T) {
	ctx := context.Background()
	var prs atomic.Int32
	orch, taskRepo, _, task, run := asyncFinalizationFixture(t, nil, &prs)
	cancelled := "cancelled"
	_, err := taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{CurrentStage: &cancelled})
	require.NoError(t, err)

	_, err = orch.ApplyTransitionForTest(ctx, task, run, pipeline.DoneTransition{})
	require.Error(t, err)

	updated, err := taskRepo.GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", updated.CurrentStage)
}

func TestBuildPRBody_KeepsTheTextOfAMailOut(t *testing.T) {
	own, mail := "Do it.", "Kontor made this task by itself from a mail in work.\n\nprivate"
	task := &ent.Task{Title: "add foo", Description: &own}
	if body := pipeline.BuildPRBodyForTest(task, nil, nil, false); !strings.Contains(body, own) {
		t.Errorf("the user's own description is missing:\n%s", body)
	}
	task.Description = &mail
	if body := pipeline.BuildPRBodyForTest(task, nil, nil, false); strings.Contains(body, "private") || !strings.Contains(body, "add foo") {
		t.Errorf("mail text in the pull request:\n%s", body)
	}
}
