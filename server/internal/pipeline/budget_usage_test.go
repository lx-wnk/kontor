package pipeline_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// budgetSession writes a session log for cwd: 40 responses of 100k input tokens
// (0.50 USD each), every one as two lines, with enough text that the last 32 KB
// hold only a few of them.
func budgetSession(t *testing.T, cwd, sessionID string, start time.Time) {
	t.Helper()
	dir, err := pipeline.ResolvedProjectDir(cwd)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	var b strings.Builder
	for i := range 40 {
		line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5","content":[{"type":"text","text":%q}],"usage":{"input_tokens":100000}}}`+"\n",
			start.Add(time.Duration(i)*time.Second).UTC().Format(time.RFC3339Nano), i, strings.Repeat("x", 4000))
		b.WriteString(line + line)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, sessionID+".jsonl"), []byte(b.String()), 0o600))
}

func setupBudgetRun(t *testing.T, name string, budgetCents int) (context.Context, *pipeline.PipelineOrchestrator, repo.StageRunRepo, *ent.StageRun) {
	t.Helper()
	ctx := context.Background()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	orch, taskRepo, srRepo := makeOrchestratorWithSRRepo(t)
	task, run := makeRunningStageRunAtStage(t, ctx, taskRepo, srRepo, name, "implementation")
	cwd := t.TempDir()
	_, err := taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{CostBudgetCents: &budgetCents, WorktreePath: &cwd})
	require.NoError(t, err)
	sid := "sess-" + name
	run, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{SessionID: &sid})
	require.NoError(t, err)
	budgetSession(t, cwd, sid, run.CreatedAt.Add(time.Second))
	return ctx, orch, srRepo, run
}

func detect(kind string) func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
	return func(*ent.StageRun, string, pipeline.CompletionDeps) (pipeline.CompletionResult, error) {
		return pipeline.CompletionResult{Kind: kind, Output: map[string]any{}}, nil
	}
}

// The run itself spent 20 USD; nothing before it did.
func TestBudget_StopsTheRunningRunByItsFullUsage(t *testing.T) {
	ctx, orch, srRepo, run := setupBudgetRun(t, "over", 1999)
	orch.SetCompletionDetector(detect("still_running"))
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))

	got, err := srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	require.Equal(t, "cost budget exceeded: 2000 cents spent, limit 1999 cents", got.Output["error"])
	require.Equal(t, 2000, got.CostCents)
	require.Equal(t, 4_000_000, got.TokensUsed)
}

func TestBudget_AtTheLimitKeepsRunning(t *testing.T) {
	ctx, orch, srRepo, run := setupBudgetRun(t, "within", 2000)
	orch.SetCompletionDetector(detect("still_running"))
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))

	got, err := srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "running", got.Status)
	require.Equal(t, 2000, got.CostCents)
}

// A resumed session stays attached to the first run, so the second run must find
// it and count only what it added itself.
func TestBudget_ResumedSessionIsSplitBetweenItsRuns(t *testing.T) {
	ctx, orch, srRepo, first := setupBudgetRun(t, "resumed", 100_000)
	orch.SetCompletionDetector(detect("still_running"))
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{first}))
	_, err := srRepo.Update(ctx, first.ID, repo.UpdateStageRunInput{Status: strPtr("done")})
	require.NoError(t, err)

	second, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: first.TaskID, Stage: "implementation", Iteration: 1})
	require.NoError(t, err)
	pid, now := -1, time.Now()
	second, err = srRepo.Update(ctx, second.ID, repo.UpdateStageRunInput{Status: strPtr("running"), PID: &pid, StartedAt: &now})
	require.NoError(t, err)
	// The log's 40 responses are one second apart, the first of them a second after the first run.
	second.CreatedAt = first.CreatedAt.Add(30*time.Second + 500*time.Millisecond)
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{second}))

	got, err := srRepo.GetByID(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, 500, got.CostCents, "10 responses of 0.50 USD")
	sum, err := srRepo.SumCostCents(ctx, first.TaskID)
	require.NoError(t, err)
	require.Equal(t, int64(2500), sum)
}
