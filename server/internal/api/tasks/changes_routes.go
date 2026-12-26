package tasks

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// agentSettingsPath is the file Kontor puts into a worktree for the length of a run.
const agentSettingsPath = ".claude/settings.json"

// taskChanges is hand-kept in parity with TaskChanges in
// src/features/pipeline/taskWork.ts.
type taskChanges struct {
	Available       bool                   `json:"available"`
	Reason          string                 `json:"reason"`
	Branch          string                 `json:"branch"`
	Target          *string                `json:"target"`
	HasWorktree     bool                   `json:"hasWorktree"`
	BranchIsKontors bool                   `json:"branchIsKontors"`
	Base            *string                `json:"base"`
	Head            string                 `json:"head"`
	Revision        string                 `json:"revision"`
	Commits         []taskwork.Commit      `json:"commits"`
	Files           []taskwork.ChangedFile `json:"files"`
	Truncated       bool                   `json:"truncated"`
	Dirty           []string               `json:"dirty"`
	DirtyCount      int                    `json:"dirtyCount"`
	Actions         taskwork.Actions       `json:"actions"`
	Outcome         *taskwork.Outcome      `json:"outcome"`
}

// taskForGit loads the task and refuses one whose folders lie outside the home directory.
func (h *Handler) taskForGit(r *http.Request) (*ent.Task, error) {
	task, err := h.taskRepo.GetByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, apierr.ErrNotFound
		}
		return nil, fmt.Errorf("get task: %w", err)
	}
	// Outside a repository git reads nothing, and the reply says so.
	dir, err := taskwork.Dir(r.Context(), task)
	if errors.Is(err, taskwork.ErrNoWork) {
		dir = task.Cwd
	} else if err != nil {
		return nil, fmt.Errorf("find task folder: %w", err)
	}
	if err := confineToHome(dir); err != nil {
		return nil, err
	}
	return task, nil
}

// getChanges answers GET /api/tasks/{id}/changes.
func (h *Handler) getChanges(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	task, err := h.taskForGit(r)
	if err != nil {
		return err
	}
	runs, err := h.srRepo.ListForTask(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	// All runs: after a cancel the one still open belongs to an earlier stage. The
	// final push needs no check of its own: its run stays "running" until it is over.
	busy := hasRunIn(runs, "pending", "running")

	work, err := taskwork.Resolve(ctx, task)
	if err != nil && !errors.Is(err, taskwork.ErrNoWork) {
		return fmt.Errorf("changes: %w", err)
	}
	res := taskChanges{
		Commits: []taskwork.Commit{}, Files: []taskwork.ChangedFile{}, Dirty: []string{},
		Actions: taskwork.Availability(ctx, task, work, busy),
		Outcome: taskwork.LandingOf(task).Outcome(ctx, task.Cwd),
	}
	if work == nil {
		res.Reason = noWorkReason(task, len(runs) > 0)
		return jsonReply(w, http.StatusOK, res)
	}

	res.Branch, res.HasWorktree, res.BranchIsKontors = work.Branch, work.HasWorktree, work.CreatedByKontor
	res.Target, res.Base = nonEmpty(work.Target), nonEmpty(work.BaseSHA)
	res.Head, res.Revision = work.HeadSHA, work.Revision
	if work.HasWorktree {
		res.Dirty, res.DirtyCount = work.Dirty, work.DirtyCount
	}
	if res.Commits, err = work.Commits(ctx); err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	if work.Revision == "" {
		res.Reason = "The worktree contains a git repository without commits, which git can't compare. Commit something in it or move it elsewhere."
		return jsonReply(w, http.StatusOK, res)
	}
	if res.Files, res.Truncated, err = work.Files(ctx); err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	res.Available = true
	if res.Reason, err = work.NoBaseReason(ctx); err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	if res.Reason != "" {
		res.Reason += " Only uncommitted changes are shown."
	}

	if (busy || hasRunIn(runs, "awaiting_user")) && work.HasWorktree &&
		pipeline.ShouldCleanSettingsFile(filepath.Join(work.Dir, agentSettingsPath)) {
		res.Files = slices.DeleteFunc(res.Files, func(f taskwork.ChangedFile) bool { return f.Path == agentSettingsPath })
		if i := slices.Index(res.Dirty, agentSettingsPath); i >= 0 {
			res.Dirty = slices.Delete(res.Dirty, i, i+1)
			res.DirtyCount--
		}
	}
	return jsonReply(w, http.StatusOK, res)
}

func hasRunIn(runs []*ent.StageRun, statuses ...string) bool {
	return slices.ContainsFunc(runs, func(run *ent.StageRun) bool { return slices.Contains(statuses, run.Status) })
}

func noWorkReason(task *ent.Task, hasRun bool) string {
	branch := taskwork.OwnBranch(task)
	switch {
	case taskwork.LandingOf(task) != nil:
		return "The commits of this task are no longer in the repository."
	case !hasRun:
		return "No agent has worked on this task yet."
	case branch != "":
		return fmt.Sprintf("The branch %s does not exist, so Kontor can't show what this task changed.", branch)
	default:
		return fmt.Sprintf("This task worked directly in %s, so Kontor can't tell its changes from yours.", task.Cwd)
	}
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// getChangedFile answers GET /api/tasks/{id}/changes/file.
func (h *Handler) getChangedFile(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	path, oldPath, base, rev := q.Get("path"), q.Get("oldPath"), q.Get("base"), q.Get("rev")
	if !taskwork.IsObjectID(base) || !taskwork.IsObjectID(rev) {
		return apierr.NewAppError(http.StatusBadRequest, "base and rev must be full object IDs")
	}
	if !isRepoPath(path) || (oldPath != "" && !isRepoPath(oldPath)) {
		return apierr.NewAppError(http.StatusBadRequest, "path must be a file inside the repository")
	}
	task, err := h.taskForGit(r)
	if err != nil {
		return err
	}
	dir, err := taskwork.Dir(r.Context(), task)
	if err != nil {
		return apierr.NewAppError(http.StatusNotFound, "this task has no repository")
	}
	patch, tooLarge, err := taskwork.Patch(r.Context(), dir, base, rev, path, oldPath)
	if err != nil {
		return fmt.Errorf("changes_file: %w", err)
	}
	return jsonReply(w, http.StatusOK, map[string]any{"patch": patch, "tooLarge": tooLarge})
}

func isRepoPath(path string) bool {
	return filepath.IsLocal(path) && !strings.ContainsRune(path, 0)
}
