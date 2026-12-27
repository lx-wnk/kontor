package tasks_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

func changesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func changesWrite(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

type changesFixture struct {
	t      *testing.T
	client *ent.Client
	router http.Handler
	repo   string
	home   string
}

func newChangesFixture(t *testing.T) *changesFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	client, router := newTestHandlerWithRepos(t)
	f := &changesFixture{t: t, client: client, router: router, home: home, repo: filepath.Join(home, "repo")}
	changesWrite(t, f.repo, "first.txt", "1\n")
	changesGit(t, f.repo, "init", "-b", "main")
	changesGit(t, f.repo, "add", "-A")
	changesGit(t, f.repo, "commit", "-m", "first")
	return f
}

// task creates a task; with a worktree it has one commit and one uncommitted file.
func (f *changesFixture) task(slug, stage, kind string, withWorktree bool) (*ent.Task, string) {
	f.t.Helper()
	taskRepo := repo.NewTaskRepo(f.client)
	task, err := taskRepo.Create(testCtx(f.t), repo.CreateTaskInput{Slug: slug, Title: slug, Cwd: f.repo, MaxIterations: 5, Priority: "normal", CurrentStage: stage, Kind: kind})
	require.NoError(f.t, err)
	wt := filepath.Join(f.home, "wt", slug)
	if withWorktree {
		out, err := worktree.NewRunner().AddWithNewBranch(testCtx(f.t), f.repo, "feat/"+slug, wt, task.ID)
		require.NoError(f.t, err, out)
		changesWrite(f.t, wt, "work.txt", "work\n")
		changesGit(f.t, wt, "add", "-A")
		changesGit(f.t, wt, "commit", "-m", "work")
		changesWrite(f.t, wt, "new.txt", "new\n")
		task, err = taskRepo.Update(testCtx(f.t), task.ID, repo.UpdateTaskInput{WorktreePath: &wt})
		require.NoError(f.t, err)
	}
	return task, wt
}

func (f *changesFixture) run(task *ent.Task, stage, status string) {
	f.t.Helper()
	runs := repo.NewStageRunRepo(f.client)
	run, err := runs.Create(testCtx(f.t), repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: 1})
	require.NoError(f.t, err)
	_, err = runs.Update(testCtx(f.t), run.ID, repo.UpdateStageRunInput{Status: &status})
	require.NoError(f.t, err)
}

func (f *changesFixture) get(path string, want int) map[string]any {
	f.t.Helper()
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, withAuth(f.t, httptest.NewRequest(http.MethodGet, path, nil)))
	require.Equal(f.t, want, w.Code, w.Body.String())
	var body map[string]any
	require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), &body))
	return body
}

func changedPaths(body map[string]any) []string {
	paths := []string{}
	for _, f := range body["files"].([]any) {
		paths = append(paths, f.(map[string]any)["path"].(string))
	}
	return paths
}

func TestGetChanges(t *testing.T) {
	f := newChangesFixture(t)
	task, wt := f.task("shown", "done", "pipeline", true)

	body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
	assertKeys(t, body, []string{"available", "reason", "branch", "target", "hasWorktree", "branchIsKontors", "base", "head", "revision",
		"commits", "files", "truncated", "dirty", "dirtyCount", "actions", "outcome"}, nil)
	require.Equal(t, true, body["available"], body["reason"])
	require.Equal(t, "feat/shown", body["branch"])
	require.Equal(t, "main", body["target"])
	require.Equal(t, true, body["branchIsKontors"])
	require.Equal(t, changesGit(t, wt, "rev-parse", "HEAD"), body["head"])
	require.Equal(t, []string{"new.txt", "work.txt"}, changedPaths(body))
	require.Equal(t, []any{"new.txt"}, body["dirty"])
	require.Equal(t, "work", body["commits"].([]any)[0].(map[string]any)["subject"])
	require.Equal(t, map[string]any{"path": "new.txt", "oldPath": nil, "status": "added", "additions": 1.0, "deletions": 0.0, "binary": false}, body["files"].([]any)[0])
	require.Equal(t, true, body["actions"].(map[string]any)["followUp"].(map[string]any)["enabled"])
	require.Contains(t, body["actions"].(map[string]any)["merge"].(map[string]any)["reason"], "1 uncommitted file")
	require.Nil(t, body["outcome"])

	// What the client sends: the base, and the revision as rev.
	q := url.Values{"path": {"new.txt"}, "base": {body["base"].(string)}, "rev": {body["revision"].(string)}}
	file := f.get("/api/tasks/"+task.ID+"/changes/file?"+q.Encode(), http.StatusOK)
	require.Contains(t, file["patch"], "+new\n")
	require.Equal(t, false, file["tooLarge"])

	for name, change := range map[string][2]string{
		"option as rev": {"rev", "--output=x"}, "ref as rev": {"rev", "HEAD"}, "no base": {"base", ""},
		"path outside": {"path", "../x"}, "absolute path": {"path", "/etc/passwd"}, "no path": {"path", ""},
		"old path outside": {"oldPath", "../x"}, "NUL in path": {"path", "a\x00b"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := url.Values{}
			for k, v := range q {
				bad[k] = v
			}
			bad.Set(change[0], change[1])
			f.get("/api/tasks/"+task.ID+"/changes/file?"+bad.Encode(), http.StatusBadRequest)
		})
	}
	for _, dir := range []string{f.repo, wt} {
		require.NoFileExists(t, filepath.Join(dir, "x"))
	}
	f.get("/api/tasks/none/changes", http.StatusNotFound)
}

// Older versions put the file into the worktree, and an agent may have committed it.
func TestGetChanges_ShowsTheSettingsFileOfAnOlderVersion(t *testing.T) {
	f := newChangesFixture(t)
	for _, status := range []string{"running", "awaiting_user", "failed"} {
		for _, committed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, committed=%t", status, committed), func(t *testing.T) {
				task, wt := f.task(fmt.Sprintf("%s-%t", strings.ReplaceAll(status, "_", "-"), committed), "implementation", "pipeline", true)
				f.run(task, "implementation", status)
				changesWrite(t, wt, ".claude/settings.json", `{"_dashboardManaged": true}`)
				count := 2.0
				if committed {
					changesGit(t, wt, "add", ".claude")
					changesGit(t, wt, "commit", "-m", "all")
					count = 1
				}
				body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
				require.Equal(t, []string{".claude/settings.json", "new.txt", "work.txt"}, changedPaths(body))
				require.Equal(t, count, body["dirtyCount"])
				busy := strings.Contains(body["actions"].(map[string]any)["followUp"].(map[string]any)["reason"].(string), "Stop it or wait")
				require.Equal(t, status == "running", busy)
			})
		}
	}
}

func TestGetChanges_RunOfAnEarlierStageIsStillOpen(t *testing.T) {
	f := newChangesFixture(t)
	task, _ := f.task("cancelled", "cancelled", "pipeline", true)
	f.run(task, "implementation", "running")

	discard := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)["actions"].(map[string]any)["discard"].(map[string]any)
	require.Equal(t, false, discard["enabled"])
	require.Contains(t, discard["reason"], "An agent is working")
}

func TestGetChanges_NotAvailable(t *testing.T) {
	f := newChangesFixture(t)
	check := func(task *ent.Task, reason string) {
		t.Helper()
		body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
		require.Equal(t, false, body["available"])
		require.Contains(t, body["reason"], reason)
		require.Equal(t, []any{}, body["files"])
		require.IsType(t, []any{}, body["commits"])
	}

	job, _ := f.task("job", "done", "job", false)
	f.run(job, "job", "done")
	check(job, "worked directly in "+f.repo)

	fresh, _ := f.task("fresh", "backlog", "pipeline", false)
	check(fresh, "No agent has worked")

	gone, wt := f.task("gone", "done", "pipeline", true)
	f.run(gone, "finalization", "done")
	changesGit(t, f.repo, "worktree", "remove", "--force", wt)
	changesGit(t, f.repo, "branch", "-D", "feat/gone")
	check(gone, "The branch feat/gone does not exist")

	source := "feat/deleted"
	deleted, _ := f.task("deleted", "done", "pipeline", false)
	_, err := repo.NewTaskRepo(f.client).Update(testCtx(t), deleted.ID, repo.UpdateTaskInput{SourceBranch: &source})
	require.NoError(t, err)
	f.run(deleted, "finalization", "completed")
	check(deleted, "The branch feat/deleted does not exist")

	nested, wt := f.task("nested", "done", "pipeline", true)
	changesGit(t, wt, "init", "inner")
	check(nested, "git repository without commits")
}

func TestGetChanges_UnknownTarget(t *testing.T) {
	f := newChangesFixture(t)
	task, _ := f.task("untargeted", "done", "pipeline", true)
	changesGit(t, f.repo, "config", "--unset", "branch.feat/untargeted.gh-merge-base")
	body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
	require.Nil(t, body["target"])
	require.Nil(t, body["base"])
	require.Equal(t, []string{"new.txt"}, changedPaths(body))
	// The client sends the head in place of the missing base.
	q := url.Values{"path": {"new.txt"}, "base": {body["head"].(string)}, "rev": {body["revision"].(string)}}
	require.Contains(t, f.get("/api/tasks/"+task.ID+"/changes/file?"+q.Encode(), http.StatusOK)["patch"], "+new\n")
}

func TestGetChanges_TargetDoesNotExist(t *testing.T) {
	f := newChangesFixture(t)
	task, _ := f.task("typo", "done", "pipeline", true)
	typo := "typo"
	_, err := repo.NewTaskRepo(f.client).Update(testCtx(t), task.ID, repo.UpdateTaskInput{TargetBranch: &typo})
	require.NoError(t, err)

	body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
	require.Equal(t, true, body["available"])
	require.Equal(t, "typo", body["target"])
	require.Nil(t, body["base"])
	require.Equal(t, "The target branch typo does not exist. Only uncommitted changes are shown.", body["reason"])
}

func TestGetChanges_Discarded(t *testing.T) {
	f := newChangesFixture(t)
	task, wt := f.task("away", "done", "pipeline", true)
	head := changesGit(t, wt, "rev-parse", "HEAD")
	changesGit(t, f.repo, "update-ref", "refs/kontor/discarded/away-1", head)
	changesGit(t, f.repo, "worktree", "remove", "--force", wt)
	changesGit(t, f.repo, "branch", "-D", "feat/away")
	_, err := repo.NewTaskRepo(f.client).Update(testCtx(t), task.ID, repo.UpdateTaskInput{ClearWorktreePath: true, Metadata: map[string]any{"landing": map[string]any{
		"kind": "discarded", "branch": "feat/away", "target": "main", "baseSha": changesGit(t, f.repo, "rev-parse", "main"), "headSha": head,
		"recoveryRef": "refs/kontor/discarded/away-1", "at": "2026-12-26T10:00:00Z",
	}}})
	require.NoError(t, err)
	body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
	require.Equal(t, []string{"work.txt"}, changedPaths(body))
	require.Equal(t, map[string]any{"kind": "discarded", "branch": "feat/away", "target": "main", "at": "2026-12-26T10:00:00Z",
		"recoveryRef": "refs/kontor/discarded/away-1", "restoreCommand": "git branch feat/away refs/kontor/discarded/away-1"}, body["outcome"])
}

func TestGetChanges_OutsideHome(t *testing.T) {
	f := newChangesFixture(t)
	task, _ := f.task("outside", "done", "pipeline", true)

	// The project on a second disk, the worktree in the home directory: git runs in the worktree.
	t.Setenv("HOME", filepath.Join(f.home, "wt"))
	body := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)
	require.Equal(t, true, body["available"])

	t.Setenv("HOME", t.TempDir())
	id := strings.Repeat("a", 40)
	f.get("/api/tasks/"+task.ID+"/changes", http.StatusForbidden)
	f.get("/api/tasks/"+task.ID+"/changes/file?path=a&base="+id+"&rev="+id, http.StatusForbidden)
}

func TestGetChanges_AnotherTaskUsesTheBranch(t *testing.T) {
	f := newChangesFixture(t)
	task, _ := f.task("first", "done", "pipeline", true)
	taskRepo, branch := repo.NewTaskRepo(f.client), "feat/first"
	other, err := taskRepo.Create(testCtx(t), repo.CreateTaskInput{Slug: "second", Title: "second", Cwd: f.repo, CurrentStage: "implementation", SourceBranch: &branch})
	require.NoError(t, err)

	actions := f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)["actions"].(map[string]any)
	require.Equal(t, map[string]any{"enabled": false, "reason": `The task "second" uses the branch feat/first too. Wait until it has finished, or cancel it.`}, actions["followUp"])
	require.Equal(t, "The worktree has 1 uncommitted file. Commit or remove them first.", actions["merge"].(map[string]any)["reason"], "the other task can't have the branch as long as it is checked out here")
	require.Equal(t, true, actions["discard"].(map[string]any)["enabled"])

	done := "done"
	_, err = taskRepo.Update(testCtx(t), other.ID, repo.UpdateTaskInput{CurrentStage: &done})
	require.NoError(t, err)
	actions = f.get("/api/tasks/"+task.ID+"/changes", http.StatusOK)["actions"].(map[string]any)
	require.Equal(t, true, actions["followUp"].(map[string]any)["enabled"])
}

func TestGetChanges_SaysWhatGitSaid(t *testing.T) {
	f := newChangesFixture(t)
	task, wt := f.task("broken", "done", "pipeline", true)
	base, head := changesGit(t, wt, "rev-parse", "HEAD~1"), changesGit(t, wt, "rev-parse", "HEAD")
	blob := changesGit(t, wt, "rev-parse", "HEAD:work.txt")
	require.NoError(t, os.Remove(filepath.Join(f.repo, ".git/objects", blob[:2], blob[2:])))
	changesWrite(t, wt, "work.txt", "other\n") // git would read the file instead of the object
	body := f.get("/api/tasks/"+task.ID+"/changes/file?path=work.txt&base="+base+"&rev="+head, http.StatusInternalServerError)
	require.Contains(t, body["error"], "Kontor could not read this task's work: ")
	require.Contains(t, body["error"], blob)

	index := changesGit(t, wt, "rev-parse", "--path-format=absolute", "--git-path", "index")
	require.NoError(t, os.WriteFile(index, []byte("garbage, longer than the header of an index"), 0o600))
	body = f.get("/api/tasks/"+task.ID+"/changes", http.StatusInternalServerError)
	require.Contains(t, body["error"], "Kontor could not read this task's work: ")
	require.Contains(t, body["error"], "index file")
}
