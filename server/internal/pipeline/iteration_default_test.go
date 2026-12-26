package pipeline_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// Tasks created over MCP used to be stored with a limit of 0, which failed
// their first iteration.
func TestIterate_StoredZeroLimitMeansTheDefault(t *testing.T) {
	ctx := context.Background()
	c := openSharedBundle(t).Client
	taskRepo, srRepo := repo.NewTaskRepo(c), repo.NewStageRunRepo(c)
	orch, err := pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: taskRepo, StageRunRepo: srRepo, PermissionRepo: repo.NewPermissionRepo(c),
		AuditRepo: repo.NewAuditEventRepo(c), ConfigRepo: repo.NewPipelineConfigRepo(c), Client: db.WriteClient{Client: c},
	})
	require.NoError(t, err)
	task, err := taskRepo.Create(ctx, repo.CreateTaskInput{
		Slug: "zero-limit", Title: "Zero limit", Cwd: "/tmp", CurrentStage: "implementation", Priority: "medium",
	})
	require.NoError(t, err)
	zero := 0
	task, err = taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{MaxIterations: &zero})
	require.NoError(t, err)
	sr, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation", SessionName: "zero"})
	require.NoError(t, err)
	orch.SeedTaskLockForTest(task.ID)

	_, err = orch.ApplyTransitionForTest(ctx, task, sr, pipeline.IterateTransition{})
	require.NoError(t, err)
	sr, err = srRepo.GetByID(ctx, sr.ID)
	require.NoError(t, err)
	require.Equal(t, "done", sr.Status)
}
