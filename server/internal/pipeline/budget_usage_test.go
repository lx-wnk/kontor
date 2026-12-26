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
	"github.com/lx-wnk/kontor/server/internal/proc"
)

// budgetSession writes a session log for cwd: 40 responses of 100k input tokens
// (0.50 USD each), every one as two lines, with enough text that the last 32 KB
// hold only a few of them.
func budgetSession(t *testing.T, cwd, sessionID, model string, start time.Time) string {
	t.Helper()
	dir, err := pipeline.ResolvedProjectDir(cwd)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	var b strings.Builder
	for i := range 40 {
		line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":%q,"content":[{"type":"text","text":%q}],"usage":{"input_tokens":100000}}}`+"\n",
			start.Add(time.Duration(i)*time.Second).UTC().Format(time.RFC3339Nano), i, model, strings.Repeat("x", 4000))
		b.WriteString(line + line)
	}
	path := filepath.Join(dir, sessionID+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
	return path
}

func setupBudgetRun(t *testing.T, name string, budgetCents int) (context.Context, *pipeline.PipelineOrchestrator, repo.StageRunRepo, *ent.StageRun) {
	t.Helper()
	ctx, orch, srRepo, run, _ := setupRun(t, name, "claude-opus-5", repo.UpdateTaskInput{CostBudgetCents: &budgetCents})
	return ctx, orch, srRepo, run
}

func setupRun(t *testing.T, name, model string, budget repo.UpdateTaskInput) (context.Context, *pipeline.PipelineOrchestrator, repo.StageRunRepo, *ent.StageRun, string) {
	t.Helper()
	ctx := context.Background()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	orch, taskRepo, srRepo := makeOrchestratorWithSRRepo(t)
	task, run := makeRunningStageRunAtStage(t, ctx, taskRepo, srRepo, name, "implementation")
	cwd := t.TempDir()
	budget.WorktreePath = &cwd
	_, err := taskRepo.Update(ctx, task.ID, budget)
	require.NoError(t, err)
	sid := "sess-" + name
	run, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{SessionID: &sid})
	require.NoError(t, err)
	path := budgetSession(t, cwd, sid, model, run.CreatedAt.Add(time.Second))
	return ctx, orch, srRepo, run, path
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
	require.Equal(t, "cost budget exceeded: 2000 cents spent, limit 1999 cents. Raise the budget over the API or MCP before you retry, or the next run is stopped too.", got.Output["error"])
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

func TestBudget_CountsSubagents(t *testing.T) {
	limit := 2499
	ctx, orch, srRepo, run, path := setupRun(t, "sub", "claude-opus-5", repo.UpdateTaskInput{CostBudgetCents: &limit})
	dir := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":"sub","role":"assistant","model":"claude-opus-5","usage":{"input_tokens":1000000}}}`+"\n",
		run.CreatedAt.Add(time.Minute).UTC().Format(time.RFC3339Nano))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "agent-1.jsonl"), []byte(line), 0o600))
	orch.SetCompletionDetector(detect("still_running"))
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))

	got, err := srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	require.Contains(t, got.Output["error"], "cost budget exceeded: 2500 cents spent, limit 2499 cents.")
}

// A budget that cannot be checked must not look as if it held.
func TestBudget_ModelWithoutAPrice(t *testing.T) {
	limit, tokens := 100_000, 5_000_000
	for _, tc := range []struct {
		name, status string
		budget       repo.UpdateTaskInput
		reason       any
	}{
		{"cost budget", "failed", repo.UpdateTaskInput{CostBudgetCents: &limit, TokenBudget: &tokens}, "cost budget cannot be checked: no known price for claude-future-9. Remove the budget over the API or MCP, or choose another model, before you retry."},
		{"token budget only", "running", repo.UpdateTaskInput{TokenBudget: &tokens}, nil},
		{"no budget", "running", repo.UpdateTaskInput{}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, orch, srRepo, run, _ := setupRun(t, "unpriced", "claude-future-9", tc.budget)
			orch.SetCompletionDetector(detect("still_running"))
			for range 2 { // the second tick finds the usage unchanged
				require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{run}))
				got, err := srRepo.GetByID(ctx, run.ID)
				require.NoError(t, err)
				require.Equal(t, tc.status, got.Status)
				require.Equal(t, tc.reason, got.Output["error"])
				require.Equal(t, 4_000_000, got.TokensUsed)
				run = got
			}
		})
	}
}

// Both runs record the resumed session; the second counts only what it added itself.
func TestBudget_ResumedSessionIsSplitBetweenItsRuns(t *testing.T) {
	ctx, orch, srRepo, first := setupBudgetRun(t, "resumed", 100_000)
	orch.SetCompletionDetector(detect("still_running"))
	require.NoError(t, orch.FinalizeCompletedAsyncRunsForTest(ctx, []*ent.StageRun{first}))
	_, err := srRepo.Update(ctx, first.ID, repo.UpdateStageRunInput{Status: strPtr("done")})
	require.NoError(t, err)

	second, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: first.TaskID, Stage: "implementation", Iteration: 1})
	require.NoError(t, err)
	pid, now := -1, time.Now()
	second, err = srRepo.Update(ctx, second.ID, repo.UpdateStageRunInput{Status: strPtr("running"), PID: &pid, StartedAt: &now, SessionID: first.SessionID})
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

// An agent goes on working after it filed a permission request, or exits; its
// usage counts either way.
func TestBudget_HoldsWhileARunWaitsForTheUser(t *testing.T) {
	for _, tc := range []struct {
		name   string
		alive  bool
		limit  int
		status string
		reason string
	}{
		{"working, over", true, 1999, "failed", "cost budget exceeded: 2000 cents spent"},
		{"working, within", true, 2000, "awaiting_user", ""},
		{"exited, over", false, 1999, "failed", "cost budget exceeded: 2000 cents spent"},
		{"exited, within", false, 2000, "failed", "agent exited while permissions pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, orch, srRepo, run := setupBudgetRun(t, "waiting", tc.limit)
			pid := 999999999
			if tc.alive {
				pid = startAgentProcess(t, agentScript)
			}
			recordPID(t, srRepo, run.ID, pid, ptr(proc.StartToken(pid)), time.Now())
			run, err := srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: strPtr("awaiting_user")})
			require.NoError(t, err)
			permRepo := orch.PermissionRepoForTest()
			_, err = permRepo.CreatePermissionRequest(ctx, repo.CreatePermissionRequestInput{StageRunID: run.ID, Tool: "Bash"})
			require.NoError(t, err)

			require.NoError(t, orch.SweepAwaitingUserRunsForTest(ctx, []*ent.StageRun{run}))

			got, err := srRepo.GetByID(ctx, run.ID)
			require.NoError(t, err)
			require.Equal(t, tc.status, got.Status)
			require.Equal(t, 2000, got.CostCents)
			// An answer to a request left open would start the agent again, past the budget.
			open, err := permRepo.ListPendingForTask(ctx, run.TaskID, []string{run.ID})
			require.NoError(t, err)
			require.Equal(t, strings.HasPrefix(tc.reason, "cost budget"), len(open) == 0)
			if tc.reason != "" {
				require.Contains(t, got.Output["error"], tc.reason)
			}
			require.Equal(t, tc.status == "awaiting_user", proc.IsPidAlive(pid))
		})
	}
}

// The user's answer can end the run after the tick listed it; its successor goes on in the same session.
func TestBudget_LeavesARunAloneThatEndedAfterTheTickListedIt(t *testing.T) {
	ctx, orch, srRepo, run := setupBudgetRun(t, "stale", 1999)
	recordPID(t, srRepo, run.ID, 999999999, nil, time.Now())
	listed, err := srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: strPtr("awaiting_user")})
	require.NoError(t, err)
	_, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: strPtr("failed"), CostCents: ptr(1500)})
	require.NoError(t, err)

	require.NoError(t, orch.SweepAwaitingUserRunsForTest(ctx, []*ent.StageRun{listed}))

	got, err := srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, 1500, got.CostCents)
}

// What an agent used since the last tick is not lost when it is stopped.
func TestTokenUsage_IsBookedWhenAnAgentIsStopped(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		stop   func(context.Context, *pipeline.PipelineOrchestrator, *ent.StageRun) error
	}{
		"cancel": {"running", func(ctx context.Context, o *pipeline.PipelineOrchestrator, run *ent.StageRun) error {
			o.NotifyTaskTerminated(ctx, run.TaskID, "cancelled")
			return nil
		}},
		"grant": {"awaiting_user", func(ctx context.Context, o *pipeline.PipelineOrchestrator, run *ent.StageRun) error {
			_, err := o.RequeueForUser(ctx, run.TaskID, "")
			return err
		}},
		"revert": {"running", func(ctx context.Context, o *pipeline.PipelineOrchestrator, run *ent.StageRun) error {
			return o.KillRunningStage(ctx, run.TaskID)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, orch, srRepo, run := setupBudgetRun(t, "stopped", 100_000)
			// An earlier run of the same session keeps its own share.
			earlier, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: run.TaskID, Stage: "plan_review"})
			require.NoError(t, err)
			_, err = srRepo.Update(ctx, earlier.ID, repo.UpdateStageRunInput{Status: strPtr("failed"), PID: ptr(999999999), SessionID: run.SessionID, CostCents: ptr(7)})
			require.NoError(t, err)
			pid := startAgentProcess(t, agentScript)
			recordPID(t, srRepo, run.ID, pid, ptr(proc.StartToken(pid)), time.Now())
			run, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &tc.status})
			require.NoError(t, err)

			require.NoError(t, tc.stop(ctx, orch, run))

			requireStopped(t, pid)
			got, err := srRepo.GetByID(ctx, run.ID)
			require.NoError(t, err)
			require.Equal(t, 2000, got.CostCents)
			require.Equal(t, 4_000_000, got.TokensUsed)
			earlier, err = srRepo.GetByID(ctx, earlier.ID)
			require.NoError(t, err)
			require.Equal(t, 7, earlier.CostCents)
		})
	}
}
