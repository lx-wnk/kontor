package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/memory"
)

// TestProjectKnowledge has a project "shop" with a task in a worktree, and a second
// project the task has no business in.
func TestProjectKnowledge(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	ctx, client := context.Background(), bundle.Client
	projects, folders, tasks, runs := repo.NewProjectRepo(client), repo.NewProjectFolderRepo(client), repo.NewTaskRepo(client), repo.NewStageRunRepo(client)
	capabilities, grants := repo.NewCapabilityRepo(client), repo.NewGrantRepo(client)
	repo.SeedCapabilities(ctx, capabilities)

	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	shop, wt, other := filepath.Join(base, "shop"), filepath.Join(base, "wt"), filepath.Join(base, "other")
	write := func(dir, name, text string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", shop, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write(shop, "docs/plan.md", "plan on main")
	write(shop, ".gitignore", "outputs/")
	write(other, "docs/secret.md", "of another project")
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-qm", "one")
	git("worktree", "add", "-q", "-b", "feat/a", wt)
	write(wt, "docs/plan.md", "plan of the task")
	write(shop, "outputs/report.md", "the report")

	newProject := func(slug, dir string) string {
		p, err := projects.Create(ctx, slug, slug, nil, nil, nil, nil, nil, nil)
		require.NoError(t, err)
		_, err = folders.Create(ctx, p.ID, dir, nil, true)
		require.NoError(t, err)
		return p.ID
	}
	shopID := newProject("shop", shop)
	newProject("other", other)
	task, err := tasks.Create(ctx, repo.CreateTaskInput{Slug: "a", Title: "a", Cwd: shop, WorktreePath: &wt, ProjectID: &shopID, CurrentStage: "implementation", Priority: "medium", MaxIterations: 3})
	require.NoError(t, err)
	run, err := runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation"})
	require.NoError(t, err)

	registry := mcp.ToolRegistry{}
	RegisterKnowledgeTools(registry, KnowledgeDeps{
		Projects: projects, Tasks: tasks,
		Gate:   memory.Gate{Capabilities: capabilities, Grants: grants, GrantUsage: repo.NewGrantUsageRepo(client, bundle.WriteClient)},
		Caller: mcp.CallerResolver{StageRuns: runs, Tasks: tasks},
	})
	const search, read = "project_knowledge_search", "project_knowledge_read"
	refused := func(ctx context.Context, tool string, args map[string]any, why string) {
		t.Helper()
		_, err := registry[tool].Handler(ctx, args)
		require.ErrorContains(t, err, why)
	}

	agent := stageRunCtx(run.ID)
	out := invokeCoordTool(t, registry, agent, read, map[string]any{"path": "docs/plan.md"})
	require.Equal(t, "plan of the task", out["content"], "a task reads its own worktree")
	require.Equal(t, "feat/a", out["branch"])
	out = invokeCoordTool(t, registry, agent, read, map[string]any{"path": "outputs/report.md"})
	require.Equal(t, "the report", out["content"], "an ignored folder is missing in the worktree, not here")
	out = invokeCoordTool(t, registry, agent, read, map[string]any{"path": "docs/plan.md", "branch": "main", "project": "shop"})
	require.Equal(t, "plan on main", out["content"])
	out = invokeCoordTool(t, registry, agent, search, map[string]any{"query": "task plan"})
	require.Len(t, out["hits"], 1)
	out = invokeCoordTool(t, registry, agent, search, map[string]any{})
	require.Len(t, out["files"], 2)

	refused(agent, read, map[string]any{"path": "docs/secret.md", "project": "other"}, "only read project shop")
	refused(agent, read, map[string]any{"path": "docs/secret.md", "folder": other}, "not a folder of this project")
	refused(agent, read, map[string]any{"path": "../other/docs/secret.md"}, "does not exist")
	refused(agent, read, map[string]any{"path": "docs/plan.md", "branch": "nope"}, "there are: main, feat/a")
	refused(stageRunCtx("gone"), search, map[string]any{}, "access denied")

	refused(userCtx(), search, map[string]any{}, "project is required")
	refused(userCtx(), search, map[string]any{"project": "shop"}, "memory.read")
	_, err = grants.Create(ctx, repo.CreateGrantInput{
		CapabilityName: repo.CapabilityMemoryRead, Context: repo.GrantContextFor(string(repo.ScopeProject), shop),
		Pattern: "*", Mode: repo.GrantModeAllow, GrantedBy: "test",
	})
	require.NoError(t, err)
	out = invokeCoordTool(t, registry, userCtx(), read, map[string]any{"project": shopID, "path": "docs/plan.md"})
	require.Equal(t, "plan on main", out["content"])
	refused(userCtx(), search, map[string]any{"project": "other"}, "memory.read")
}
