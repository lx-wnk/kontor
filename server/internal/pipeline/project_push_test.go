package pipeline_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

func TestProjectOverridesGitAllowPush(t *testing.T) {
	yes, no := true, false
	for name, tc := range map[string]struct {
		global   bool
		own      *bool
		lookup   error
		metadata map[string]any
		want     bool
	}{
		"follows the setting, on":    {global: true, want: true},
		"follows the setting, off":   {},
		"on although the setting is": {own: &yes, want: true},
		"off although the setting":   {global: true, own: &no},
		"the task asks for it":       {own: &no, metadata: map[string]any{"allowGitPush": true}, want: true},
		"unknown is no":              {global: true, lookup: errors.New("database is locked")},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			bundle, err := db.Open(":memory:")
			require.NoError(t, err)
			t.Cleanup(func() { _ = bundle.Client.Close() })
			project, err := repo.NewProjectRepo(bundle.Client).Create(ctx, "P", "p", nil, nil, nil, nil, nil, nil, nil)
			require.NoError(t, err)
			tasks, runs := repo.NewTaskRepo(bundle.Client), repo.NewStageRunRepo(bundle.Client)
			agentMay, prs := false, 0
			orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
				TaskRepo:       tasks,
				StageRunRepo:   runs,
				PermissionRepo: repo.NewPermissionRepo(bundle.Client),
				AuditRepo:      repo.NewAuditEventRepo(bundle.Client),
				ConfigRepo:     repo.NewPipelineConfigRepo(bundle.Client),
				AllowGitPush:   tc.global,
				ProjectPushFn: func(_ context.Context, id string) (*bool, error) {
					require.Equal(t, project.ID, id)
					return tc.own, tc.lookup
				},
				SpawnFn: func(opts pipeline.SpawnAgentOptions) (pipeline.SpawnResult, error) {
					agentMay = pipeline.IsGitPushAllowed(opts.Task, opts.AllowGitPush)
					return pipeline.SpawnResult{PID: -1}, nil
				},
				CreatePRFn: func(context.Context, string, string, string, string, string, bool) (int, string, error) {
					prs++
					return 7, "https://github.com/lx-wnk/kontor/pull/7", nil
				},
			})
			require.NoError(t, err)
			orch.SetCompletionDetector(func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
				return pipeline.CompletionResult{Kind: "completed", Output: map[string]any{}}, nil
			})
			dir := t.TempDir()
			task, err := tasks.Create(ctx, repo.CreateTaskInput{
				Slug: "push", Title: "push", Cwd: dir, WorktreePath: &dir, CurrentStage: "finalization",
				Priority: "medium", MaxIterations: 3, ProjectID: &project.ID, Metadata: tc.metadata,
			})
			require.NoError(t, err)

			_, err = orch.ProgressTask(ctx, task.ID, nil)
			require.NoError(t, err)
			require.Equal(t, tc.want, agentMay)

			run, err := runs.GetLatestByTaskAndStage(ctx, task.ID, "finalization")
			require.NoError(t, err)
			require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
			require.Eventually(t, func() bool { return !orch.FinalizationPushInFlightForTest(task.ID) }, 5*time.Second, 5*time.Millisecond)
			require.Equal(t, tc.want, prs == 1)
			task, err = tasks.GetByID(ctx, task.ID)
			require.NoError(t, err)
			require.Equal(t, tc.lookup == nil, task.CurrentStage == "done", "a failed lookup is tried again, not taken for a no")
		})
	}
}

func TestFollowPullRequests_ProjectDecides(t *testing.T) {
	yes := true
	var lookup error
	f := newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.FollowPullRequests = func() bool { return true }
		o.ProjectPushFn = func(context.Context, string) (*bool, error) { return &yes, lookup }
	})
	prSays{runs: []map[string]any{checkRun(1, "lint", "completed", "failure")}}.install(t)
	task := f.finishedTask(t, "project", followed(nil))
	project := "p1"
	_, err := f.tasks.Update(t.Context(), task.ID, repo.UpdateTaskInput{ProjectID: &project})
	require.NoError(t, err)

	lookup = errors.New("database is locked")
	f.orch.FollowPullRequestsForTest(t.Context())
	require.Equal(t, "done", f.task(t, task.ID).CurrentStage)
	require.NotNil(t, followOf(f.task(t, task.ID)), "a failed lookup must not end the following")

	lookup = nil
	f.orch.FollowPullRequestsForTest(t.Context())
	require.Equal(t, "implementation", f.task(t, task.ID).CurrentStage)
}
