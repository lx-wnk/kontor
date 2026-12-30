package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/refine"
	"github.com/lx-wnk/kontor/server/internal/services"
	"github.com/stretchr/testify/require"
)

// seedBacklogTask creates a task in the backlog stage with a backlog stage run.
func seedBacklogTask(t *testing.T, ctx context.Context, taskRepo repo.TaskRepo, srRepo repo.StageRunRepo) *ent.Task {
	t.Helper()
	task, err := taskRepo.Create(ctx, repo.CreateTaskInput{
		Slug:          "refine-mcp-test-" + t.Name(),
		Title:         "Refine MCP Test",
		Cwd:           t.TempDir(),
		MaxIterations: 3,
		Priority:      "normal",
		CurrentStage:  "backlog",
	})
	require.NoError(t, err)

	run, err := srRepo.Create(ctx, repo.CreateStageRunInput{
		TaskID:    task.ID,
		Stage:     "backlog",
		Iteration: 0,
	})
	require.NoError(t, err)
	running := "running"
	_, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &running})
	require.NoError(t, err)

	return task
}

func TestRegisterRefineTools_AllToolsPresent(t *testing.T) {
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{})
	for _, name := range []string{"get_refine_status", "get_refine_draft", "approve_spec", "refine_task", "inject_concept"} {
		require.Contains(t, registry, name, "expected tool %q to be registered", name)
	}
}

func TestGetRefineStatus_IdleWhenNoRun(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	runner := refine.NewRunner(turnsRepo, nil)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{Runner: runner})

	tool := registry["get_refine_status"]
	require.NotNil(t, tool)

	result, err := tool.Handler(context.Background(), map[string]any{"task_id": "no-such-task"})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Equal(t, "none", payload["status"])
}

func TestApproveSpec_AdvancesTaskPastBacklog(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	// Record that Advance was called.
	advanced := false
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:     turnsRepo,
		Tasks:     taskRepo,
		StageRuns: srRepo,
		Advance: func(_ context.Context, taskID string) error {
			if taskID == task.ID {
				advanced = true
			}
			return nil
		},
	})

	tool := registry["approve_spec"]
	require.NotNil(t, tool)

	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)
	require.NotEmpty(t, result.Content)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.NotNil(t, payload["task"], "expected task in response")

	// Confirm sentinel turn was persisted.
	turns, err := turnsRepo.ListForTask(ctx, task.ID, 0)
	require.NoError(t, err)
	var found bool
	for _, tr := range turns {
		if tr.Phase != nil && *tr.Phase == "confirmed" {
			found = true
		}
	}
	require.True(t, found, "expected a confirmed sentinel turn")
	require.True(t, advanced, "expected Advance to be called")

	// Backlog stage run should be marked done.
	sr, err := srRepo.GetLatestByTaskAndStage(ctx, task.ID, "backlog")
	require.NoError(t, err)
	require.NotNil(t, sr)
	require.Equal(t, "done", sr.Status)
}

func TestRefineTask_StoresUserTurnAndRunsRefinement(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	// Stub spawner that returns a canned assistant line.
	stubSpawn := func(_ context.Context, _ refine.SpawnConfig, _ *ent.Spawner) (<-chan string, error) {
		ch := make(chan string, 1)
		ch <- "assistant reply"
		close(ch)
		return ch, nil
	}
	runner := refine.NewRunner(turnsRepo, stubSpawn)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:  turnsRepo,
		Tasks:  taskRepo,
		Runner: runner,
	})

	tool := registry["refine_task"]
	require.NotNil(t, tool)

	result, err := tool.Handler(ctx, map[string]any{
		"task_id": task.ID,
		"message": "please clarify the scope",
	})
	require.NoError(t, err)
	require.NotEmpty(t, result.Content)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Equal(t, "draft_ready", payload["status"])
	require.Contains(t, payload["response"], "assistant reply")

	// Both user and assistant turns should be persisted.
	turns, err := turnsRepo.ListForTask(ctx, task.ID, 0)
	require.NoError(t, err)
	var userCount, assistantCount int
	for _, tr := range turns {
		switch string(tr.Role) {
		case "user":
			userCount++
		case "assistant":
			assistantCount++
		}
	}
	require.GreaterOrEqual(t, userCount, 1, "expected at least one user turn")
	require.GreaterOrEqual(t, assistantCount, 1, "expected at least one assistant turn")
}

func TestInjectConcept_DraftReadyThenApproveSpecPersistsMetadata(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	runner := refine.NewRunner(turnsRepo, nil)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:     turnsRepo,
		Tasks:     taskRepo,
		StageRuns: srRepo,
		Runner:    runner,
		Advance:   func(_ context.Context, _ string) error { return nil },
	})

	inject := registry["inject_concept"]
	require.NotNil(t, inject)
	res, err := inject.Handler(ctx, map[string]any{
		"task_id": task.ID,
		"concept": map[string]any{
			"spec":         "Add a foo endpoint",
			"plan":         "1. handler 2. test",
			"refinedTitle": "Foo endpoint",
		},
	})
	require.NoError(t, err)
	var injectResp map[string]any
	require.NoError(t, json.Unmarshal([]byte(res.Content[0].Text), &injectResp))
	require.Equal(t, "draft_ready", injectResp["status"])
	status, _ := runner.State(task.ID)
	require.Equal(t, "draft_ready", status)

	approve := registry["approve_spec"]
	_, err = approve.Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	updated, err := taskRepo.GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "Add a foo endpoint", updated.Metadata["spec"], "injected spec must reach task metadata, not empty {}")
}

func TestApproveSpec_BroadcastsTaskUpdated(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	var calls int
	var gotEventType, gotTaskID string
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:     turnsRepo,
		Tasks:     taskRepo,
		StageRuns: srRepo,
		Advance:   func(_ context.Context, _ string) error { return nil },
		Revoke:    func(_ context.Context, _ string) error { return nil },
		Broadcast: func(_ context.Context, eventType, taskID string) {
			calls++
			gotEventType = eventType
			gotTaskID = taskID
		},
	})

	_, err = registry["approve_spec"].Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	require.Equal(t, 1, calls, "Broadcast must be called exactly once")
	require.Equal(t, "task_updated", gotEventType)
	require.Equal(t, task.ID, gotTaskID)
}

// --- get_refine_draft tests ---

func TestGetRefineDraft_DraftReadyWithConcept(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	// Inject a concept via inject_concept to get draft_ready state.
	runner := refine.NewRunner(turnsRepo, nil)
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:  turnsRepo,
		Tasks:  taskRepo,
		Runner: runner,
	})

	inject := registry["inject_concept"]
	_, err = inject.Handler(ctx, map[string]any{
		"task_id": task.ID,
		"concept": map[string]any{
			"spec":         "Add a foo endpoint",
			"plan":         []any{"1. handler", "2. test"},
			"refinedTitle": "Foo endpoint",
			"sourceBranch": "feat/foo",
		},
	})
	require.NoError(t, err)

	tool := registry["get_refine_draft"]
	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Equal(t, "draft_ready", payload["status"])
	require.NotNil(t, payload["concept"])

	concept := payload["concept"].(map[string]any)
	require.Equal(t, "Add a foo endpoint", concept["spec"])
	require.Equal(t, "Foo endpoint", concept["refinedTitle"])
	require.Equal(t, "feat/foo", concept["sourceBranch"])

	// turns should be absent by default.
	require.Nil(t, payload["turns"])
}

// getDraftConcept stores storedJSON as the task's fenced concept turn and returns
// the concept get_refine_draft reports for it.
func getDraftConcept(t *testing.T, storedJSON string) map[string]any {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	_, err = turnsRepo.Create(ctx, repo.CreateTurnInput{
		TaskID:  task.ID,
		Role:    "assistant",
		Content: "Final concept:\n```json\n" + storedJSON + "\n```",
	})
	require.NoError(t, err)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo, Runner: refine.NewRunner(turnsRepo, nil),
	})
	result, err := registry["get_refine_draft"].Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	var payload struct {
		Concept map[string]any `json:"concept"`
	}
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	return payload.Concept
}

func TestGetRefineDraft_ConceptEqualsStoredRawJSON(t *testing.T) {
	stored := `{
		"refinedTitle": "Foo endpoint",
		"spec": "Add a foo endpoint",
		"plan": ["1. handler", "2. test"],
		"toolRequests": [{"tool": "Bash", "pattern": "go test:*"}],
		"sourceBranch": "feat/foo",
		"targetBranch": "main",
		"futureKey": {"nested": [1, 2.5, null, true]}
	}`

	var want map[string]any
	require.NoError(t, json.Unmarshal([]byte(stored), &want))

	require.Equal(t, want, getDraftConcept(t, stored))
}

func TestGetRefineDraft_ConceptRoutingKeysShowEffectiveValues(t *testing.T) {
	concept := getDraftConcept(t, `{
		"spec": "keep me",
		"refinedTitle": "  Foo endpoint  ",
		"sourceBranch": "   ",
		"targetBranch": 5
	}`)

	require.Equal(t, map[string]any{"spec": "keep me", "refinedTitle": "Foo endpoint"}, concept)
}

func TestGetRefineDraft_NoConceptBlock(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	// Create a turn without any json block.
	_, err = turnsRepo.Create(ctx, repo.CreateTurnInput{
		TaskID:  task.ID,
		Role:    "assistant",
		Content: "I am thinking about the implementation but have not finalized yet.",
	})
	require.NoError(t, err)

	runner := refine.NewRunner(turnsRepo, nil)
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:  turnsRepo,
		Tasks:  taskRepo,
		Runner: runner,
	})

	tool := registry["get_refine_draft"]
	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Nil(t, payload["concept"])
	require.Equal(t, "no parseable json concept block in assistant turns", payload["concept_reason"])
}

func TestGetRefineDraft_UnknownTask(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	taskRepo := repo.NewTaskRepo(bundle.Client)
	runner := refine.NewRunner(turnsRepo, nil)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:  turnsRepo,
		Tasks:  taskRepo,
		Runner: runner,
	})

	tool := registry["get_refine_draft"]
	_, err = tool.Handler(context.Background(), map[string]any{"task_id": "no-such-id"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "task not found")
}

func TestGetRefineDraft_IncludeTurnsFalse(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	_, err = turnsRepo.Create(ctx, repo.CreateTurnInput{
		TaskID: task.ID, Role: "user", Content: "hello",
	})
	require.NoError(t, err)

	runner := refine.NewRunner(turnsRepo, nil)
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo, Runner: runner,
	})

	tool := registry["get_refine_draft"]
	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID, "include_turns": false})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Nil(t, payload["turns"], "turns must be absent when include_turns=false")
}

func TestGetRefineDraft_IncludeTurnsTrue(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	_, err = turnsRepo.Create(ctx, repo.CreateTurnInput{
		TaskID: task.ID, Role: "user", Content: "hello",
	})
	require.NoError(t, err)
	_, err = turnsRepo.Create(ctx, repo.CreateTurnInput{
		TaskID: task.ID, Role: "assistant", Content: "hi back",
	})
	require.NoError(t, err)

	runner := refine.NewRunner(turnsRepo, nil)
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo, Runner: runner,
	})

	tool := registry["get_refine_draft"]
	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID, "include_turns": true})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.NotNil(t, payload["turns"], "turns must be present when include_turns=true")

	turns := payload["turns"].([]any)
	require.Len(t, turns, 2)
	first := turns[0].(map[string]any)
	require.Equal(t, "user", first["role"])
	require.Equal(t, "hello", first["content"])
	require.NotEmpty(t, first["created_at"])
}

func TestGetRefineDraft_NeverRefinedTask(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)

	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	runner := refine.NewRunner(turnsRepo, nil)
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo, Runner: runner,
	})

	tool := registry["get_refine_draft"]
	result, err := tool.Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Nil(t, payload["concept"])
	require.Equal(t, "no refinement turns", payload["concept_reason"])
	require.NotEmpty(t, payload["status"])
}

func TestGetRefineDraft_ScopeIsTasksRead(t *testing.T) {
	require.Equal(t, "tasks:read", mcp.ToolScopeMap["get_refine_draft"])
}

func TestApproveSpec_MCPTool_RecordsAuditEvent(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	auditRepo := repo.NewAuditEventRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	ctx = mcp.ContextWithAuth(ctx, &mcp.MCPAuthInfo{KeyID: "key-spec-abc"})

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:     turnsRepo,
		Tasks:     taskRepo,
		StageRuns: srRepo,
		Advance:   func(_ context.Context, _ string) error { return nil },
		Audit:     auditRepo,
	})

	_, err = registry["approve_spec"].Handler(ctx, map[string]any{"task_id": task.ID})
	require.NoError(t, err)

	events, err := auditRepo.ListForTask(ctx, task.ID)
	require.NoError(t, err)
	require.Len(t, events, 1, "exactly one audit event expected")
	require.Equal(t, repo.AuditActionSpecApproved, events[0].Action)
	require.Equal(t, "mcp", events[0].Metadata["source"])
	require.Equal(t, "user", events[0].Metadata["actor"])
	require.Equal(t, "key-spec-abc", events[0].Metadata["apiKeyId"])
}

func TestInjectConcept_BroadcastsTaskUpdated(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	srRepo := repo.NewStageRunRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, srRepo)

	var calls int
	var gotEventType, gotTaskID string
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns:     turnsRepo,
		Tasks:     taskRepo,
		StageRuns: srRepo,
		Runner:    refine.NewRunner(turnsRepo, nil),
		Broadcast: func(_ context.Context, eventType, taskID string) {
			calls++
			gotEventType = eventType
			gotTaskID = taskID
		},
	})

	_, err = registry["inject_concept"].Handler(ctx, map[string]any{
		"task_id": task.ID,
		"concept": map[string]any{"spec": "Add a foo endpoint"},
	})
	require.NoError(t, err)

	require.Equal(t, 1, calls, "Broadcast must be called exactly once")
	require.Equal(t, "task_updated", gotEventType)
	require.Equal(t, task.ID, gotTaskID)
}

func TestRefineTask_AnswersBeforeASlowRunEnds(t *testing.T) {
	old := refineWait
	refineWait = 20 * time.Millisecond
	t.Cleanup(func() { refineWait = old })

	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, repo.NewStageRunRepo(bundle.Client))

	stream := make(chan string)
	runner := refine.NewRunner(turnsRepo, func(context.Context, refine.SpawnConfig, *ent.Spawner) (<-chan string, error) {
		return stream, nil
	})
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{Turns: turnsRepo, Tasks: taskRepo, Runner: runner})

	result, err := registry["refine_task"].Handler(ctx, map[string]any{"task_id": task.ID, "message": "go"})
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &payload))
	require.Equal(t, "refining", payload["status"])
	require.Contains(t, payload["next"], "get_refine_status")

	_, err = registry["approve_spec"].Handler(ctx, map[string]any{"task_id": task.ID})
	require.ErrorContains(t, err, "refinement is still running")

	stream <- "late reply"
	close(stream)
	require.Eventually(t, func() bool { return !runner.IsRunning(task.ID) }, 5*time.Second, 5*time.Millisecond)
	turns, err := turnsRepo.ListForTask(ctx, task.ID, 0)
	require.NoError(t, err)
	require.Len(t, turns, 2)
	require.Equal(t, "late reply", turns[1].Content)
}

func TestRefineTask_RejectsATaskThatLeftTheBacklog(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, repo.NewStageRunRepo(bundle.Client))
	stage := "implementation"
	_, err = taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{CurrentStage: &stage})
	require.NoError(t, err)

	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo,
		Runner: refine.NewRunner(turnsRepo, func(context.Context, refine.SpawnConfig, *ent.Spawner) (<-chan string, error) {
			t.Error("no run may start")
			return nil, context.Canceled
		}),
	})
	_, err = registry["refine_task"].Handler(ctx, map[string]any{"task_id": task.ID, "message": "go"})
	require.ErrorContains(t, err, "implementation")
	turns, err := turnsRepo.ListForTask(ctx, task.ID, 0)
	require.NoError(t, err)
	require.Empty(t, turns)
}

func TestRefineTask_UsesTheResolvedSpawner(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	ctx := context.Background()
	taskRepo := repo.NewTaskRepo(bundle.Client)
	turnsRepo := repo.NewRefinementTurnRepo(bundle.Client)
	task := seedBacklogTask(t, ctx, taskRepo, repo.NewStageRunRepo(bundle.Client))

	want := &ent.Spawner{ID: "configured"}
	var got *ent.Spawner
	var resolveErr error
	registry := mcp.ToolRegistry{}
	RegisterRefineTools(registry, RefineDeps{
		Turns: turnsRepo, Tasks: taskRepo,
		Runner: refine.NewRunner(turnsRepo, func(_ context.Context, _ refine.SpawnConfig, sp *ent.Spawner) (<-chan string, error) {
			got = sp
			ch := make(chan string, 1)
			ch <- "reply"
			close(ch)
			return ch, nil
		}),
		ResolveSpawner: func(_ context.Context, taskID string) (*ent.Spawner, services.SpawnerSource, error) {
			require.Equal(t, task.ID, taskID)
			return want, services.SpawnerSourceDefault, resolveErr
		},
	})
	args := map[string]any{"task_id": task.ID, "message": "go"}

	resolveErr = errors.New("spawner gone")
	_, err = registry["refine_task"].Handler(ctx, args)
	require.ErrorContains(t, err, "spawner gone")
	turns, err := turnsRepo.ListForTask(ctx, task.ID, 0)
	require.NoError(t, err)
	require.Empty(t, turns)

	resolveErr = nil
	_, err = registry["refine_task"].Handler(ctx, args)
	require.NoError(t, err)
	require.Same(t, want, got)
}
