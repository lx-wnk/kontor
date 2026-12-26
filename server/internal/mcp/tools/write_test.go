package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
)

func TestRegisterWriteTools_AllToolsPresent(t *testing.T) {
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, WriteDeps{})
	for _, name := range []string{
		"create_task",
		"update_task",
		"delete_task",
		"manage_task",
		"add_dependency",
		"remove_dependency",
		"create_project",
	} {
		if _, ok := registry[name]; !ok {
			t.Errorf("expected tool %q to be registered, but it was not", name)
		}
	}
}

// --- parsePermissionsArg ---

func TestParsePermissionsArg_AbsentKey(t *testing.T) {
	result, err := parsePermissionsArg(map[string]any{})
	require.NoError(t, err)
	require.Nil(t, result)
}

func TestParsePermissionsArg_NilValue(t *testing.T) {
	result, err := parsePermissionsArg(map[string]any{"permissions": nil})
	require.NoError(t, err)
	require.Nil(t, result)
}

func TestParsePermissionsArg_NotArray(t *testing.T) {
	_, err := parsePermissionsArg(map[string]any{"permissions": "string"})
	require.Error(t, err)
	require.ErrorContains(t, err, "must be an array")
}

func TestParsePermissionsArg_MissingTool(t *testing.T) {
	args := map[string]any{
		"permissions": []any{map[string]any{"pattern": "x"}},
	}
	_, err := parsePermissionsArg(args)
	require.Error(t, err)
	require.ErrorContains(t, err, "missing tool")
}

func TestParsePermissionsArg_ValidEntry(t *testing.T) {
	args := map[string]any{
		"permissions": []any{map[string]any{"tool": "Read", "pattern": "src/*.go"}},
	}
	result, err := parsePermissionsArg(args)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, "Read", result[0].Tool)
	require.NotNil(t, result[0].Pattern)
	require.Equal(t, "src/*.go", *result[0].Pattern)
}

func TestParsePermissionsArg_ExpiresAt(t *testing.T) {
	args := map[string]any{
		"permissions": []any{map[string]any{"tool": "Read", "expiresAt": "2099-01-01T00:00:00Z"}},
	}
	result, err := parsePermissionsArg(args)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.NotNil(t, result[0].ExpiresAt)
	require.Equal(t, "2099-01-01T00:00:00Z", *result[0].ExpiresAt)
}

// --- permInputsToGrantEntries ---

func TestPermInputsToGrantEntries_UnknownTool(t *testing.T) {
	_, err := permInputsToGrantEntries([]permissionInput{{Tool: "NotARealTool"}})
	require.Error(t, err)
	require.ErrorContains(t, err, "tool not in allow-list")
}

func TestPermInputsToGrantEntries_ValidTool(t *testing.T) {
	entries, err := permInputsToGrantEntries([]permissionInput{{Tool: "Read"}})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "Read", entries[0].Tool)
}

func TestPermInputsToGrantEntries_ValidToolWithPattern(t *testing.T) {
	entries, err := permInputsToGrantEntries([]permissionInput{{Tool: "Bash", Pattern: strPtr("pnpm test*")}})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.NotNil(t, entries[0].Pattern)
	require.Equal(t, "pnpm test*", *entries[0].Pattern)
}

func TestPermInputsToGrantEntries_InvalidExpiresAt(t *testing.T) {
	_, err := permInputsToGrantEntries([]permissionInput{{Tool: "Read", ExpiresAt: strPtr("not-a-date")}})
	require.Error(t, err)
	require.ErrorContains(t, err, "invalid expiresAt format")
}

func TestPermInputsToGrantEntries_ValidExpiresAt(t *testing.T) {
	entries, err := permInputsToGrantEntries([]permissionInput{{Tool: "Read", ExpiresAt: strPtr("2099-06-01T12:00:00Z")}})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.NotNil(t, entries[0].ExpiresAt)
}

func strPtr(s string) *string { return &s }

// --- create_task / update_task autonomy ---

func newWriteDepsForTest(t *testing.T) WriteDeps {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	client := bundle.Client
	return WriteDeps{
		TaskRepo:    repo.NewTaskRepo(client),
		PermRepo:    repo.NewPermissionRepo(client),
		AuditRepo:   repo.NewAuditEventRepo(client),
		ProjectRepo: repo.NewProjectRepo(client),
		SpawnerRepo: repo.NewSpawnerRepo(client),
	}
}

func TestDeleteTask_StopsTheAgentBeforeTheRowGoes(t *testing.T) {
	ctx := context.Background()
	deps := newWriteDepsForTest(t)
	task, err := deps.TaskRepo.Create(ctx, repo.CreateTaskInput{
		Slug: "mcp-delete-stops", Title: "t", Cwd: t.TempDir(), MaxIterations: 1, Priority: "medium", CurrentStage: "implementation",
	})
	require.NoError(t, err)
	var stopped []string
	deps.StopTask = func(ctx context.Context, id string) error {
		_, err := deps.TaskRepo.GetByID(ctx, id)
		stopped = append(stopped, id)
		return err
	}
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	_, err = registry["delete_task"].Handler(ctx, map[string]any{"id": task.ID})

	require.NoError(t, err)
	require.Equal(t, []string{task.ID}, stopped)
	_, err = deps.TaskRepo.GetByID(ctx, task.ID)
	require.Error(t, err)
}

// toolResultJSON unmarshals the first content block text from a ToolResult.
func toolResultJSON(t *testing.T, result *mcp.ToolResult) map[string]any {
	t.Helper()
	require.NotEmpty(t, result.Content)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(result.Content[0].Text), &m))
	return m
}

func invokeCreateTask(t *testing.T, registry mcp.ToolRegistry, args map[string]any) (map[string]any, error) {
	t.Helper()
	tool, ok := registry["create_task"]
	require.True(t, ok, "create_task not registered")
	result, err := tool.Handler(context.Background(), args)
	if err != nil {
		return nil, err
	}
	return toolResultJSON(t, result), nil
}

func invokeUpdateTask(t *testing.T, registry mcp.ToolRegistry, args map[string]any) (map[string]any, error) {
	t.Helper()
	tool, ok := registry["update_task"]
	require.True(t, ok, "update_task not registered")
	result, err := tool.Handler(context.Background(), args)
	if err != nil {
		return nil, err
	}
	return toolResultJSON(t, result), nil
}

func TestCreateTask_Autonomy_Persists(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":     "aut-mcp-full",
		"title":    "Full Autonomy MCP Task",
		"cwd":      "/tmp/aut-mcp-full",
		"autonomy": "full",
	})
	require.NoError(t, err)

	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap, "response must contain task")
	require.Equal(t, "full", taskMap["autonomy"], "autonomy must be persisted")
}

func TestCreateTask_Autonomy_InvalidValue_ReturnsError(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	_, err := invokeCreateTask(t, registry, map[string]any{
		"slug":     "aut-mcp-bad",
		"title":    "Bad Autonomy",
		"cwd":      "/tmp/aut-mcp-bad",
		"autonomy": "superuser",
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "invalid autonomy value")
}

// TestCreateTask_ExplicitPermissions_RecordsDecidedBy verifies that
// permissions granted explicitly at task creation record the calling API
// key's identity, not a role literal.
func TestCreateTask_ExplicitPermissions_RecordsDecidedBy(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	tool, ok := registry["create_task"]
	require.True(t, ok)

	authedCtx := mcp.ContextWithAuth(context.Background(), &mcp.MCPAuthInfo{KeyID: "key-create-789"})
	result, err := tool.Handler(authedCtx, map[string]any{
		"slug":        "explicit-perm-decided-by",
		"title":       "Explicit Perm Decided By",
		"cwd":         "/tmp/explicit-perm-decided-by",
		"permissions": []any{map[string]any{"tool": "Bash", "pattern": "echo hi"}},
	})
	require.NoError(t, err)
	out := toolResultJSON(t, result)
	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap)
	taskID, _ := taskMap["id"].(string)
	require.NotEmpty(t, taskID)

	grants, err := deps.PermRepo.ListTaskPermissions(context.Background(), taskID)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.NotNil(t, grants[0].DecidedBy)
	require.Equal(t, "key-create-789", *grants[0].DecidedBy)
	require.NotNil(t, grants[0].DecidedAt)
}

func TestCreateTask_DefaultsMaxIterations(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)
	for slug, tc := range map[string]struct {
		arg  any
		want int
	}{"absent": {nil, db.DefaultMaxIterations}, "zero": {0.0, db.DefaultMaxIterations}, "set": {3.0, 3}} {
		args := map[string]any{"slug": slug, "title": slug, "cwd": "/tmp"}
		if tc.arg != nil {
			args["maxIterations"] = tc.arg
		}
		_, err := registry["create_task"].Handler(context.Background(), args)
		require.NoError(t, err)
		task, err := deps.TaskRepo.GetBySlug(context.Background(), slug)
		require.NoError(t, err)
		require.Equal(t, tc.want, task.MaxIterations, slug)
	}
}

func TestCreateTask_StoresOnlyBudgetsThatWereSet(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)
	for slug, args := range map[string]map[string]any{"no-budget": {}, "cost-budget": {"costBudgetCents": 500.0}} {
		args["slug"], args["title"], args["cwd"] = slug, slug, "/tmp"
		_, err := registry["create_task"].Handler(context.Background(), args)
		require.NoError(t, err)
		task, err := deps.TaskRepo.GetBySlug(context.Background(), slug)
		require.NoError(t, err)
		require.Nil(t, task.TokenBudget)
		require.Equal(t, slug == "cost-budget", task.CostBudgetCents != nil)
	}
	for _, name := range []string{"create_task", "update_task", "manage_task"} {
		props := registry[name].InputSchema["properties"].(map[string]any)
		for _, budget := range []string{"tokenBudget", "costBudgetCents"} {
			require.Contains(t, props[budget].(map[string]any)["description"], "0", "%s.%s says how to switch it off", name, budget)
		}
	}
}

// TestManageTask_GrantPermissions_RecordsDecidedBy verifies the manage_task
// grant_permissions action records the calling API key's identity.
func TestManageTask_GrantPermissions_RecordsDecidedBy(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	task, err := deps.TaskRepo.Create(context.Background(), repo.CreateTaskInput{
		Slug:          "manage-grant-decided-by",
		Title:         "Manage Grant Decided By",
		Cwd:           t.TempDir(),
		MaxIterations: 3,
		Priority:      "normal",
		CurrentStage:  "implementation",
	})
	require.NoError(t, err)

	tool, ok := registry["manage_task"]
	require.True(t, ok)

	authedCtx := mcp.ContextWithAuth(context.Background(), &mcp.MCPAuthInfo{KeyID: "key-manage-321"})
	_, err = tool.Handler(authedCtx, map[string]any{
		"task_id":     task.ID,
		"action":      "grant_permissions",
		"permissions": []any{map[string]any{"tool": "Read"}},
	})
	require.NoError(t, err)

	grants, err := deps.PermRepo.ListTaskPermissions(context.Background(), task.ID)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.NotNil(t, grants[0].DecidedBy)
	require.Equal(t, "key-manage-321", *grants[0].DecidedBy)
	require.NotNil(t, grants[0].DecidedAt)
}

func TestUpdateTask_Autonomy_Persists(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	// Create task first.
	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":  "aut-mcp-upd",
		"title": "Update Autonomy MCP",
		"cwd":   "/tmp/aut-mcp-upd",
	})
	require.NoError(t, err)
	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap)
	id, _ := taskMap["id"].(string)
	require.NotEmpty(t, id)

	// Update autonomy.
	updated, err := invokeUpdateTask(t, registry, map[string]any{
		"id":       id,
		"autonomy": "manual",
	})
	require.NoError(t, err)
	require.Equal(t, "manual", updated["autonomy"], "autonomy must be updated")
}

func TestTaskMetadata_RejectsAllowGitPush(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	_, err := invokeCreateTask(t, registry, map[string]any{
		"slug":     "push-escalate",
		"title":    "Push Escalate",
		"cwd":      "/tmp/push-escalate",
		"metadata": map[string]any{"allowGitPush": true},
	})
	require.ErrorContains(t, err, "metadata key not allowed: allowGitPush")

	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":  "push-escalate-upd",
		"title": "Push Escalate Update",
		"cwd":   "/tmp/push-escalate-upd",
	})
	require.NoError(t, err)
	taskMap, _ := out["task"].(map[string]any)
	id, _ := taskMap["id"].(string)
	require.NotEmpty(t, id)

	_, err = invokeUpdateTask(t, registry, map[string]any{
		"id":       id,
		"metadata": map[string]any{"allowGitPush": true},
	})
	require.ErrorContains(t, err, "metadata key not allowed: allowGitPush")
}

// --- plan_mode ---

func TestCreateTask_PlanMode_TrueIsPersisted(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":     "pm-mcp-true",
		"title":    "Plan Mode Task",
		"cwd":      "/tmp/pm-mcp-true",
		"planMode": true,
	})
	require.NoError(t, err)

	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap, "response must contain task")
	require.Equal(t, true, taskMap["plan_mode"], "plan_mode must be persisted as true")
}

func TestCreateTask_PlanMode_DefaultIsFalse(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":  "pm-mcp-default",
		"title": "Default Plan Mode Task",
		"cwd":   "/tmp/pm-mcp-default",
	})
	require.NoError(t, err)

	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap, "response must contain task")
	// plan_mode=false is serialized with omitempty and absent from the JSON map.
	require.NotEqual(t, true, taskMap["plan_mode"], "plan_mode must default to false (absent in JSON)")
}

func TestUpdateTask_PlanMode_Persists(t *testing.T) {
	deps := newWriteDepsForTest(t)
	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	// Create task first (plan_mode=false by default).
	out, err := invokeCreateTask(t, registry, map[string]any{
		"slug":  "pm-mcp-upd",
		"title": "Update Plan Mode Task",
		"cwd":   "/tmp/pm-mcp-upd",
	})
	require.NoError(t, err)
	taskMap, _ := out["task"].(map[string]any)
	require.NotNil(t, taskMap)
	id, _ := taskMap["id"].(string)
	require.NotEmpty(t, id)

	// Update plan_mode to true.
	updated, err := invokeUpdateTask(t, registry, map[string]any{
		"id":       id,
		"planMode": true,
	})
	require.NoError(t, err)
	require.Equal(t, true, updated["plan_mode"], "plan_mode must be updated to true")
}

// --- broadcast contract ---

func TestCreateTask_BroadcastsTaskCreated(t *testing.T) {
	deps := newWriteDepsForTest(t)

	var calls int
	var gotEventType, gotTaskID string
	deps.Broadcast = func(ctx context.Context, eventType, taskID string) {
		calls++
		gotEventType = eventType
		gotTaskID = taskID
	}

	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	_, err := invokeCreateTask(t, registry, map[string]any{
		"slug":  "broadcast-create",
		"title": "Broadcast Create",
		"cwd":   t.TempDir(),
	})
	require.NoError(t, err)

	require.Equal(t, 1, calls, "Broadcast must be called exactly once")
	require.Equal(t, "task_created", gotEventType)
	require.NotEmpty(t, gotTaskID)
}

func TestUpdateTask_BroadcastsTaskUpdated(t *testing.T) {
	deps := newWriteDepsForTest(t)
	ctx := context.Background()

	task, err := deps.TaskRepo.Create(ctx, repo.CreateTaskInput{
		Slug:          "broadcast-update",
		Title:         "Broadcast Update",
		Cwd:           t.TempDir(),
		MaxIterations: 3,
		Priority:      "normal",
		CurrentStage:  "backlog",
	})
	require.NoError(t, err)

	var calls int
	var gotEventType, gotTaskID string
	deps.Broadcast = func(ctx context.Context, eventType, taskID string) {
		calls++
		gotEventType = eventType
		gotTaskID = taskID
	}

	registry := mcp.ToolRegistry{}
	RegisterWriteTools(registry, deps)

	_, err = invokeUpdateTask(t, registry, map[string]any{
		"id":    task.ID,
		"title": "New Title",
	})
	require.NoError(t, err)

	require.Equal(t, 1, calls, "Broadcast must be called exactly once")
	require.Equal(t, "task_updated", gotEventType)
	require.Equal(t, task.ID, gotTaskID)
}
