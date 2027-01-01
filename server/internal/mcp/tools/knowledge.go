package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/knowledge"
	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/memory"
)

// KnowledgeDeps holds the dependencies of the project knowledge tools.
type KnowledgeDeps struct {
	Projects repo.ProjectRepo
	Tasks    repo.TaskRepo
	Gate     memory.Gate
	// Caller confines a stage-run key to the project of its own task.
	Caller mcp.CallerResolver
}

// RegisterKnowledgeTools registers the 2 project knowledge tools. Scope: memory:read.
func RegisterKnowledgeTools(registry mcp.ToolRegistry, d KnowledgeDeps) {
	target := func(extra map[string]any) map[string]any {
		extra["project"] = map[string]any{"type": "string", "description": "Project slug or id. Omit it inside a task: the task's own project is used"}
		extra["folder"] = map[string]any{"type": "string", "description": "One of the project's folders, as an absolute path (default: the project's default folder)"}
		extra["branch"] = map[string]any{"type": "string", "description": "Branch to read, checked out or not (default: the task's own worktree, else what is on disk in the project folder)"}
		return extra
	}
	registry.Register(&mcp.ToolDef{
		Name: "project_knowledge_search",
		Description: "Search the documents a project keeps beside its code (agent context, docs, outputs, notes, READMEs) as they are on one branch. " +
			"Finds documents that hold every word of the query. Without a query it lists them. " +
			"untracked marks a file that git does not hold, such as an ignored outputs folder: it may be missing in your worktree, but project_knowledge_read can read it.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": target(map[string]any{"query": map[string]any{"type": "string", "description": "Words to search for; omit to list all documents"}}),
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			v, out, err := d.open(ctx, args)
			if err != nil {
				return nil, mcp.Fail("project_knowledge_search: " + err.Error())
			}
			if query := strings.TrimSpace(mcp.OptionalString(args, "query")); query != "" {
				hits, truncated, err := v.Search(ctx, query)
				if err != nil {
					return nil, mcp.Fail("project_knowledge_search: " + err.Error())
				}
				out["hits"], out["truncated"] = hits, truncated || v.Truncated
			} else {
				out["files"], out["truncated"] = v.Files, v.Truncated
			}
			return mcp.OK(out)
		},
	})
	registry.Register(&mcp.ToolDef{
		Name:        "project_knowledge_read",
		Description: "Read one document project_knowledge_search found. Pass the same project, folder and branch.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": target(map[string]any{"path": map[string]any{"type": "string", "description": "Path as project_knowledge_search reports it"}}),
			"required":   []string{"path"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			name, err := mcp.StringArg(args, "path")
			if err != nil {
				return nil, err
			}
			v, out, err := d.open(ctx, args)
			if err != nil {
				return nil, mcp.Fail("project_knowledge_read: " + err.Error())
			}
			f, body, err := v.Read(ctx, name)
			if err != nil {
				return nil, mcp.Fail("project_knowledge_read: " + err.Error())
			}
			out["path"], out["untracked"], out["content"] = f.Path, f.Untracked, body
			return mcp.OK(out)
		},
	})
}

// open resolves the call to one state of one folder, and says in out which one it was.
func (d KnowledgeDeps) open(ctx context.Context, args map[string]any) (*knowledge.View, map[string]any, error) {
	taskID, err := d.Caller.TaskID(ctx)
	if err != nil {
		return nil, nil, mcp.Fail("access denied: " + err.Error())
	}
	var task *ent.Task
	if taskID != "" {
		if task, err = d.Tasks.GetByID(ctx, taskID); err != nil {
			return nil, nil, err
		}
	}
	project, err := d.project(ctx, mcp.OptionalString(args, "project"), task)
	if err != nil {
		return nil, nil, err
	}

	var folders []string
	if project != nil {
		for _, f := range project.Edges.Folders {
			folders = append(folders, f.Path)
		}
	}
	folder := mcp.OptionalString(args, "folder")
	worktree := ""
	switch {
	case task != nil && (folder == "" || folder == task.Cwd):
		folder = task.Cwd
		if task.WorktreePath != nil {
			worktree = *task.WorktreePath
		}
	case folder == "" && len(folders) > 0:
		folder = folders[0]
	case folder == "":
		return nil, nil, mcp.Fail("this project has no folder")
	default:
		if !slices.Contains(folders, folder) {
			return nil, nil, mcp.Fail("not a folder of this project; it has: " + strings.Join(folders, ", "))
		}
	}
	// A stage run reads its own project. Every other key needs the grant, or the user's
	// answer, for the folder it reads, as for the memory of a project.
	if task == nil {
		if err := d.Gate.Authorize(ctx, repo.CapabilityMemoryRead, "", repo.ProjectScope(folder)); err != nil {
			return nil, nil, fmt.Errorf("reading the documents of %s needs %s: %w", folder, repo.CapabilityMemoryRead, err)
		}
	}

	states, err := knowledge.States(ctx, folder)
	if err != nil {
		return nil, nil, err
	}
	state := states[0]
	if branch := mcp.OptionalString(args, "branch"); branch != "" {
		var ok bool
		if state, ok = knowledge.Find(states, branch); !ok {
			return nil, nil, mcp.Fail("no branch " + branch + "; there are: " + strings.Join(branchNames(states), ", "))
		}
	} else if worktree != "" {
		for _, s := range states {
			if s.Path != "" && within(worktree, s.Path) {
				state = s
			}
		}
	}
	v, err := knowledge.Open(ctx, folder, knowledge.PathsOf(project), state)
	if err != nil {
		return nil, nil, err
	}
	return v, map[string]any{"folder": folder, "branch": state.Branch, "folders": folders}, nil
}

// project returns the project a call is about, with its folders; nil for a task without one.
func (d KnowledgeDeps) project(ctx context.Context, ref string, task *ent.Task) (*ent.Project, error) {
	if task != nil {
		if task.ProjectID == nil {
			if ref != "" {
				return nil, mcp.Fail("access denied: this task belongs to no project, leave project out")
			}
			return nil, nil
		}
		p, err := d.Projects.GetWithFolders(ctx, *task.ProjectID)
		if err != nil {
			return nil, err
		}
		if ref != "" && ref != p.ID && ref != p.Slug {
			return nil, mcp.Fail("access denied: this credential may only read project " + p.Slug)
		}
		return p, nil
	}
	if ref == "" {
		return nil, mcp.Fail("project is required; list_projects lists them")
	}
	p, err := d.Projects.GetBySlug(ctx, ref)
	if ent.IsNotFound(err) {
		p, err = d.Projects.GetByID(ctx, ref)
	}
	if ent.IsNotFound(err) {
		return nil, mcp.Fail("no project " + ref + "; list_projects lists them")
	}
	if err != nil {
		return nil, err
	}
	return d.Projects.GetWithFolders(ctx, p.ID)
}

// branchNames names the branches to choose from, the newest ones if there are many.
func branchNames(states []knowledge.State) []string {
	var names []string
	for _, s := range states {
		if s.Branch != "" && len(names) < 30 {
			names = append(names, s.Branch)
		}
	}
	return names
}

// within reports whether dir is root or lies in it; git names a worktree without symbolic links.
func within(root, dir string) bool {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return strings.HasPrefix(dir+string(os.PathSeparator), filepath.Clean(root)+string(os.PathSeparator))
}
