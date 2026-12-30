package pipeline_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/projectcheck"
)

func TestRunProjectCheck(t *testing.T) {
	t.Setenv("KONTOR_SOMETHING", "of the server")
	for _, tc := range []struct{ name, command, status, detail, output string }{
		{"passes", `printf '\033[32mok\033[0m\n'; pwd >/dev/null`, projectcheck.StatusPassed, "", "ok"},
		{"fails with both streams", "echo out; echo err >&2; exit 3", projectcheck.StatusFailed, "exit code 3", "out\nerr"},
		{"cannot be found", "no-such-command-here 2>/dev/null", projectcheck.StatusError, "exit code 127", ""},
		{"gets nothing of the server", `echo "[$KONTOR_SOMETHING]"`, projectcheck.StatusPassed, "", "[]"},
		{"masks secrets", "echo ghp_" + strings.Repeat("a", 36), projectcheck.StatusPassed, "", "[REDACTED]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, detail, output := pipeline.RunProjectCheckForTest(t.Context(), t.TempDir(), tc.command, 0)
			require.Equal(t, tc.status, status)
			require.Contains(t, detail, tc.detail)
			require.Equal(t, tc.output, output)
		})
	}

	status, _, _ := pipeline.RunProjectCheckForTest(t.Context(), filepath.Join(t.TempDir(), "gone"), "true", 0)
	require.Equal(t, projectcheck.StatusError, status, "a missing folder says nothing about the work")

	_, _, output := pipeline.RunProjectCheckForTest(t.Context(), t.TempDir(), "yes | head -c 100000; echo end; exit 1", 0)
	require.Len(t, output, 16<<10)
	require.True(t, strings.HasSuffix(output, "end"))
}

func TestRunProjectCheck_TimeLimitEndsWhatItStarted(t *testing.T) {
	dir := t.TempDir()
	status, detail, output := pipeline.RunProjectCheckForTest(t.Context(), dir, "sleep 60 & echo $! > child; echo started; wait", 300*time.Millisecond)
	require.Equal(t, projectcheck.StatusFailed, status)
	require.Contains(t, detail, "time limit")
	require.Equal(t, "started", output)
	requireGone(t, filepath.Join(dir, "child"))
}

// requireGone waits until the process whose pid is in file has ended.
func requireGone(t *testing.T, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		return syscall.Kill(pid, 0) != nil || (err == nil && strings.Contains(string(stat), ") Z "))
	}, 3*time.Second, 10*time.Millisecond)
}

type checkFixture struct {
	orch     *pipeline.PipelineOrchestrator
	tasks    repo.TaskRepo
	runs     repo.StageRunRepo
	task     *ent.Task
	command  string
	start    string
	pictures repo.TaskScreenshotRepo
	lookup   error
	prompts  []string
	dir      string
}

// newCheckFixture has a task in implementation whose agent ends at once with a
// result, in a project whose check is command.
func newCheckFixture(t *testing.T, command string) *checkFixture {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	f := &checkFixture{command: command, dir: t.TempDir(), tasks: repo.NewTaskRepo(bundle.Client), runs: repo.NewStageRunRepo(bundle.Client), pictures: repo.NewTaskScreenshotRepo(bundle.Client)}
	project, err := repo.NewProjectRepo(bundle.Client).Create(t.Context(), "P", "p", nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	f.orch, err = pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo:          f.tasks,
		StageRunRepo:      f.runs,
		PermissionRepo:    repo.NewPermissionRepo(bundle.Client),
		AuditRepo:         repo.NewAuditEventRepo(bundle.Client),
		ConfigRepo:        repo.NewPipelineConfigRepo(bundle.Client),
		ProjectCommandsFn: func(context.Context, string) (string, string, error) { return f.command, f.start, f.lookup },
		Screenshots:       f.pictures,
		SpawnFn: func(opts pipeline.SpawnAgentOptions) (pipeline.SpawnResult, error) {
			f.prompts = append(f.prompts, opts.Prompt)
			return pipeline.SpawnResult{PID: -1}, nil
		},
	})
	require.NoError(t, err)
	f.orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: "completed", Output: map[string]any{"summary": "all tests pass"}}, nil
	})
	f.task, err = f.tasks.Create(t.Context(), repo.CreateTaskInput{
		Slug: "check", Title: "check", Cwd: f.dir, CurrentStage: "implementation", Priority: "medium", MaxIterations: 9, ProjectID: &project.ID,
	})
	require.NoError(t, err)
	_, err = f.orch.ProgressTask(t.Context(), f.task.ID, nil)
	require.NoError(t, err)
	return f
}

// finish lets the tick see the ended agent and waits for the check.
func (f *checkFixture) finish(t *testing.T) *ent.StageRun {
	t.Helper()
	run := f.latest(t)
	require.Equal(t, "running", run.Status)
	require.NoError(t, f.orch.FinalizeCompletedAsyncRunsForTest(t.Context(), []*ent.StageRun{run}))
	require.Eventually(t, func() bool { return !f.orch.FinalizationPushInFlightForTest(f.task.ID) }, 20*time.Second, 5*time.Millisecond)
	run, err := f.runs.GetByID(t.Context(), run.ID)
	require.NoError(t, err)
	return run
}

func (f *checkFixture) latest(t *testing.T) *ent.StageRun {
	t.Helper()
	run, err := f.runs.GetLatestByTaskAndStage(t.Context(), f.task.ID, "implementation")
	require.NoError(t, err)
	return run
}

func (f *checkFixture) stage(t *testing.T) string {
	t.Helper()
	task, err := f.tasks.GetByID(t.Context(), f.task.ID)
	require.NoError(t, err)
	return task.CurrentStage
}

func TestProjectCheck_PassedGoesToReview(t *testing.T) {
	f := newCheckFixture(t, "echo fine")
	require.Contains(t, f.prompts[0], "Kontor runs this command itself")
	run := f.finish(t)
	require.Equal(t, "done", run.Status)
	require.Equal(t, "all tests pass", run.Output["summary"])
	require.Equal(t, projectcheck.StatusPassed, run.CheckResult.Status)
	require.Equal(t, "fine", run.CheckResult.Output)
	require.NotNil(t, run.CheckResult.EndedAt)
	require.Equal(t, "self_review", f.stage(t))

	_, err := f.orch.ProgressTask(t.Context(), f.task.ID, nil)
	require.NoError(t, err)
	require.Contains(t, f.prompts[1], "Kontor ran the project's check command itself after the implementation, and it passed")
}

func TestProjectCheck_FailedGoesBackThenAsksTheUser(t *testing.T) {
	f := newCheckFixture(t, "echo 'want 1, got 2'; exit 1")
	for round := range 2 {
		run := f.finish(t)
		require.Equal(t, "done", run.Status)
		require.Equal(t, projectcheck.StatusFailed, run.CheckResult.Status)
		require.Equal(t, "implementation", f.stage(t))
		_, err := f.orch.ProgressTask(t.Context(), f.task.ID, nil)
		require.NoError(t, err)
		require.Equal(t, round+1, f.latest(t).Iteration)
		require.Contains(t, f.prompts[round+1], "want 1, got 2\nEND CHECK OUTPUT ")
	}
	run := f.finish(t)
	require.Equal(t, "awaiting_user", run.Status)
	require.Equal(t, "The project check fails after 3 attempt(s): exit code 1", *run.WaitReason)

	// The user's own retry starts the count again.
	_, err := f.orch.RequeueForUser(t.Context(), f.task.ID, "try it differently")
	require.NoError(t, err)
	_, err = f.orch.ProgressTask(t.Context(), f.task.ID, nil)
	require.NoError(t, err)
	require.Contains(t, f.prompts[3], "want 1, got 2")
	require.Equal(t, "done", f.finish(t).Status)
	require.Equal(t, "implementation", f.stage(t))
}

func TestProjectCheck_ThatCannotRunAsksTheUser(t *testing.T) {
	run := newCheckFixture(t, "no-such-command-here").finish(t)
	require.Equal(t, "awaiting_user", run.Status)
	require.Equal(t, projectcheck.StatusError, run.CheckResult.Status)
	require.Contains(t, *run.WaitReason, "Kontor could not run the project check")
}

func TestProjectCheck_WithoutCommandOrWithFailedLookup(t *testing.T) {
	f := newCheckFixture(t, "")
	require.NotContains(t, f.prompts[0], "Project Check")
	f.lookup = errors.New("database is locked")
	require.Equal(t, "running", f.finish(t).Status, "the next tick asks again instead of skipping the check")
	f.lookup = nil
	run := f.finish(t)
	require.Nil(t, run.CheckResult)
	require.Equal(t, "self_review", f.stage(t))
}

func TestProjectCheck_IsStoppedWithTheTask(t *testing.T) {
	for name, stop := range map[string]func(*checkFixture) error{
		"cancel": func(f *checkFixture) error { return f.orch.StopTask(context.Background(), f.task.ID) },
		"revert": func(f *checkFixture) error { return f.orch.KillRunningStage(context.Background(), f.task.ID) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newCheckFixture(t, "echo $$ > pid; sleep 60; true")
			run := f.latest(t)
			require.NoError(t, f.orch.FinalizeCompletedAsyncRunsForTest(t.Context(), []*ent.StageRun{run}))
			pidFile := filepath.Join(f.dir, "pid")
			require.Eventually(t, func() bool { raw, _ := os.ReadFile(pidFile); return len(raw) > 1 }, 5*time.Second, 5*time.Millisecond)
			require.Equal(t, projectcheck.StatusRunning, f.latest(t).CheckResult.Status)

			// Its agent has ended, but nothing may start another one meanwhile.
			_, err := f.orch.ProgressTask(t.Context(), f.task.ID, nil)
			require.NoError(t, err)
			require.Len(t, f.prompts, 1)

			require.NoError(t, stop(f))
			requireGone(t, pidFile)
			require.False(t, f.orch.FinalizationPushInFlightForTest(f.task.ID))
			require.Equal(t, map[string]string{"cancel": "cancelled", "revert": "failed"}[name], f.latest(t).Status)
		})
	}
}

func TestProjectCheck_RunsAgainAfterARestart(t *testing.T) {
	f := newCheckFixture(t, "true")
	run := f.latest(t)
	_, err := f.runs.Update(t.Context(), run.ID, repo.UpdateStageRunInput{
		CheckResult: &projectcheck.Result{Status: projectcheck.StatusRunning, Command: "true", StartedAt: time.Now()},
	})
	require.NoError(t, err)
	f.orch.RecoverForTest(t.Context())
	_, err = f.orch.ProgressTask(t.Context(), f.task.ID, nil)
	require.NoError(t, err)
	require.Len(t, f.prompts, 1, "the agent had finished; only the check is repeated")
	require.Equal(t, projectcheck.StatusPassed, f.finish(t).CheckResult.Status)
	require.Equal(t, "self_review", f.stage(t))
}
