package taskwork_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, name string) string {
	t.Helper()
	write(t, dir, name, name)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", name)
	return git(t, dir, "rev-parse", "HEAD")
}

// newTask is a finished task with one commit in a worktree Kontor made.
func newTask(t *testing.T) (task *ent.Task, base, head string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-b", "main")
	base = commit(t, repo, "first.txt")
	wt := filepath.Join(t.TempDir(), "wt")
	if out, err := worktree.NewRunner().AddWithNewBranch(context.Background(), repo, "feat/task", wt, "1"); err != nil {
		t.Fatalf("add worktree: %s: %v", out, err)
	}
	head = commit(t, wt, "work.txt")
	return &ent.Task{ID: "1", Slug: "task", Kind: "pipeline", CurrentStage: "done", Cwd: repo, WorktreePath: &wt}, base, head
}

func resolve(t *testing.T, task *ent.Task) *taskwork.Work {
	t.Helper()
	w, err := taskwork.Resolve(context.Background(), task)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return w
}

func removeWorktree(t *testing.T, task *ent.Task) {
	t.Helper()
	git(t, task.Cwd, "worktree", "remove", "--force", *task.WorktreePath)
}

func files(t *testing.T, repo, from, to string) string {
	t.Helper()
	return git(t, repo, "diff", "--name-only", from, to)
}

func TestResolve_Worktree(t *testing.T) {
	task, base, head := newTask(t)
	wt := *task.WorktreePath
	write(t, wt, "work.txt", "changed")
	write(t, wt, "dir/ü -x.txt", "new")
	write(t, wt, "node_modules/p.js", "new")
	write(t, wt, "web/node_modules/q/r.js", "new")
	index := git(t, wt, "rev-parse", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}

	w := resolve(t, task)
	if w.Dir != wt || !w.HasWorktree || w.Branch != "feat/task" || !w.CreatedByKontor || w.Target != "main" || w.BaseSHA != base || w.HeadSHA != head {
		t.Errorf("work = %+v", w)
	}
	if want := []string{"work.txt", "dir/ü -x.txt"}; !slices.Equal(w.Dirty, want) || w.DirtyCount != 2 {
		t.Errorf("dirty = %q (%d), want %q", w.Dirty, w.DirtyCount, want)
	}
	if got := git(t, wt, "-c", "core.quotePath=false", "diff", "--name-only", base, w.Revision); got != "dir/ü -x.txt\nwork.txt" {
		t.Errorf("revision changes %q", got)
	}
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the real index was written")
	}
}

func TestResolve_TrackedFileUnderNodeModulesIsDirty(t *testing.T) {
	task, _, _ := newTask(t)
	wt := *task.WorktreePath
	commit(t, wt, "node_modules/patched.js")
	write(t, wt, "node_modules/patched.js", "changed")
	if w := resolve(t, task); !slices.Equal(w.Dirty, []string{"node_modules/patched.js"}) || w.DirtyCount != 1 {
		t.Errorf("dirty = %q (%d)", w.Dirty, w.DirtyCount)
	}
}

func TestResolve_DirtyListIsCapped(t *testing.T) {
	task, _, _ := newTask(t)
	for i := range 201 {
		write(t, *task.WorktreePath, filepath.Join("many", string(rune('a'+i%26))+strings.Repeat("x", i)), "")
	}
	if w := resolve(t, task); len(w.Dirty) != 200 || w.DirtyCount != 201 {
		t.Errorf("dirty = %d paths, count %d", len(w.Dirty), w.DirtyCount)
	}
}

func TestResolve_WorktreeGone(t *testing.T) {
	task, base, head := newTask(t)
	removeWorktree(t, task)
	w := resolve(t, task)
	if w.HasWorktree || w.Dir != task.Cwd || w.BaseSHA != base || w.HeadSHA != head || w.DirtyCount != 0 {
		t.Errorf("work = %+v", w)
	}
	if got := files(t, task.Cwd, w.BaseSHA, w.Revision); got != "work.txt" {
		t.Errorf("changed files = %q", got)
	}
}

func TestResolve_OtherOrNoBranchInWorktree(t *testing.T) {
	task, _, _ := newTask(t)
	git(t, *task.WorktreePath, "checkout", "-b", "other")
	if w := resolve(t, task); w.Branch != "other" || w.CreatedByKontor || w.Target != "main" {
		t.Errorf("other branch: %+v", w)
	}
	git(t, *task.WorktreePath, "checkout", "--detach")
	if w := resolve(t, task); w.Branch != "" || w.CreatedByKontor || w.Target != "main" || w.BaseSHA == "" {
		t.Errorf("detached: %+v", w)
	}
}

// Kontor may delete only a branch it has made itself; gh-merge-base says where
// a branch was forked, but gh and the user set it as well.
func TestResolve_CreatedByKontor(t *testing.T) {
	t.Run("made by Kontor", func(t *testing.T) {
		task, _, _ := newTask(t)
		if !resolve(t, task).CreatedByKontor {
			t.Error("the record was not read")
		}
	})
	t.Run("only gh-merge-base", func(t *testing.T) {
		task, _, _ := newTask(t)
		git(t, task.Cwd, "branch", "mine")
		git(t, task.Cwd, "config", "branch.mine.gh-merge-base", "main")
		mine := "mine"
		task.SourceBranch, task.WorktreePath = &mine, nil
		if w := resolve(t, task); w.CreatedByKontor || w.Target != "main" {
			t.Errorf("work = %+v, want target main and not Kontor's", w)
		}
	})
	t.Run("made for another task", func(t *testing.T) {
		task, _, _ := newTask(t)
		removeWorktree(t, task)
		source := "feat/task"
		onIt := &ent.Task{ID: "2", Slug: "second", Kind: "pipeline", CurrentStage: "done", Cwd: task.Cwd, SourceBranch: &source}
		sameSlug := *task
		sameSlug.ID = "3"
		for _, other := range []*ent.Task{onIt, &sameSlug} {
			if resolve(t, other).CreatedByKontor {
				t.Errorf("task %s may delete the branch of task %s", other.ID, task.ID)
			}
		}
		if !resolve(t, task).CreatedByKontor {
			t.Error("the first task lost its branch")
		}
	})
	t.Run("forked from a detached HEAD", func(t *testing.T) {
		task, _, _ := newTask(t)
		git(t, task.Cwd, "checkout", "--detach")
		wt := filepath.Join(t.TempDir(), "wt")
		if out, err := worktree.NewRunner().AddWithNewBranch(context.Background(), task.Cwd, "feat/detached", wt, task.ID); err != nil {
			t.Fatalf("add worktree: %s: %v", out, err)
		}
		task.Slug, task.WorktreePath = "detached", &wt
		if w := resolve(t, task); !w.CreatedByKontor || w.Target != "" {
			t.Errorf("work = %+v, want Kontor's and no target", w)
		}
	})
}

func TestResolve_Target(t *testing.T) {
	task, base, _ := newTask(t)
	repo := task.Cwd

	t.Run("commits on the target are not part of the change", func(t *testing.T) {
		commit(t, repo, "later.txt")
		if w := resolve(t, task); w.BaseSHA != base {
			t.Errorf("base = %s, want %s", w.BaseSHA, base)
		}
	})
	t.Run("the task's own target wins", func(t *testing.T) {
		git(t, repo, "branch", "release", base)
		release := "release"
		own := *task
		own.TargetBranch = &release
		if w := resolve(t, &own); w.Target != "release" || w.BaseSHA != base {
			t.Errorf("work = %+v", w)
		}
	})
	t.Run("local target behind origin: the nearer base wins", func(t *testing.T) {
		ahead := commit(t, repo, "on-origin.txt")
		git(t, repo, "update-ref", "refs/remotes/origin/main", ahead)
		git(t, repo, "reset", "--hard", base)
		git(t, *task.WorktreePath, "merge", "--no-edit", ahead)
		if w := resolve(t, task); w.BaseSHA != ahead {
			t.Errorf("base = %s, want origin's %s", w.BaseSHA, ahead)
		}
	})
	t.Run("origin's default branch without a fork record", func(t *testing.T) {
		git(t, repo, "config", "--unset", "branch.feat/task.gh-merge-base")
		git(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
		if w := resolve(t, task); w.Target != "main" {
			t.Errorf("work = %+v", w)
		}
		git(t, repo, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
		if w := resolve(t, task); w.Target != "" || w.BaseSHA != "" {
			t.Errorf("unknown target: %+v", w)
		}
	})
}

func landing(kind, base, head, ref string) map[string]any {
	return map[string]any{"landing": map[string]any{
		"kind": kind, "branch": "feat/task", "target": "main", "baseSha": base, "headSha": head,
		"recoveryRef": ref, "at": time.Now().Format(time.RFC3339),
	}}
}

func TestResolve_Landed(t *testing.T) {
	t.Run("merged, branch kept and then deleted", func(t *testing.T) {
		task, base, head := newTask(t)
		removeWorktree(t, task)
		git(t, task.Cwd, "merge", "--no-ff", "--no-edit", "feat/task")
		task.Metadata = landing(taskwork.KindMerged, base, head, "")
		check := func() {
			t.Helper()
			w := resolve(t, task)
			if w.Branch != "feat/task" || w.Target != "main" || w.BaseSHA != base || w.HeadSHA != head {
				t.Errorf("work = %+v", w)
			}
			if got := files(t, task.Cwd, w.BaseSHA, w.Revision); got != "work.txt" {
				t.Errorf("changed files = %q", got)
			}
		}
		check()
		git(t, task.Cwd, "branch", "-d", "feat/task")
		check()
	})
	t.Run("discarded: the recovery commit is shown", func(t *testing.T) {
		task, base, head := newTask(t)
		ref := "refs/kontor/discarded/task-1"
		git(t, task.Cwd, "update-ref", ref, commit(t, *task.WorktreePath, "uncommitted.txt"))
		removeWorktree(t, task)
		git(t, task.Cwd, "branch", "-D", "feat/task")
		task.Metadata = landing(taskwork.KindDiscarded, base, head, ref)
		w := resolve(t, task)
		if w.HeadSHA != head {
			t.Errorf("head = %s, want %s", w.HeadSHA, head)
		}
		if got := files(t, task.Cwd, w.BaseSHA, w.Revision); got != "uncommitted.txt\nwork.txt" {
			t.Errorf("changed files = %q", got)
		}
	})
}

func TestResolve_NoWork(t *testing.T) {
	task, _, _ := newTask(t)
	removeWorktree(t, task)
	task.WorktreePath = nil
	job := *task
	job.Kind = "job"
	noBranch := *task
	noBranch.Slug = "other"
	noRepo := *task
	noRepo.Cwd = t.TempDir()
	for name, task := range map[string]*ent.Task{"job": &job, "no branch": &noBranch, "no repository": &noRepo} {
		if w, err := taskwork.Resolve(context.Background(), task); !errors.Is(err, taskwork.ErrNoWork) {
			t.Errorf("%s: got %+v, %v, want ErrNoWork", name, w, err)
		}
	}
}

func TestResolve_TargetThatNoLongerExists(t *testing.T) {
	task, base, _ := newTask(t)
	git(t, task.Cwd, "update-ref", "refs/remotes/origin/main", base)
	git(t, task.Cwd, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	git(t, task.Cwd, "config", "branch.feat/task.gh-merge-base", "deleted")
	if w := resolve(t, task); w.Target != "main" || w.BaseSHA != base {
		t.Errorf("dead fork record: target %q, base %q, want main", w.Target, w.BaseSHA)
	}
	// A choice of the user is not replaced silently.
	chosen := "typo"
	task.TargetBranch = &chosen
	if w := resolve(t, task); w.Target != "typo" || w.BaseSHA != "" {
		t.Errorf("chosen target: target %q, base %q, want typo without a base", w.Target, w.BaseSHA)
	}
}

func TestResolve_FailingGitIsAnErrorNotClean(t *testing.T) {
	task, _, _ := newTask(t)
	index := git(t, *task.WorktreePath, "rev-parse", "--git-path", "index")
	if err := os.WriteFile(index, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w, err := taskwork.Resolve(context.Background(), task); err == nil || errors.Is(err, taskwork.ErrNoWork) {
		t.Errorf("got %+v, %v, want git's error", w, err)
	}
}

func TestOutcome_RestoreCommandWorks(t *testing.T) {
	for _, branchKept := range []bool{false, true} {
		task, base, head := newTask(t)
		ref := "refs/kontor/discarded/task-1"
		git(t, task.Cwd, "update-ref", ref, head)
		removeWorktree(t, task)
		if !branchKept {
			git(t, task.Cwd, "branch", "-D", "feat/task")
		}
		task.Metadata = landing(taskwork.KindDiscarded, base, head, ref)
		command := taskwork.LandingOf(task).Outcome(context.Background(), task.Cwd).RestoreCommand
		if command == nil {
			t.Fatal("no command")
		}
		args := strings.Fields(*command)
		git(t, task.Cwd, args[1:]...)
		if got := git(t, task.Cwd, "rev-parse", args[2]); got != head {
			t.Errorf("%s restored %s, want %s", *command, got, head)
		}
	}
	merged := &ent.Task{Metadata: landing(taskwork.KindMerged, "", strings.Repeat("a", 40), "")}
	if c := taskwork.LandingOf(merged).Outcome(context.Background(), t.TempDir()).RestoreCommand; c != nil {
		t.Errorf("merged: command %q, want none", *c)
	}
}

func TestLandingOf_RefusesValuesThatAreNotKontors(t *testing.T) {
	sha := strings.Repeat("a", 40)
	good := func() map[string]any {
		return landing(taskwork.KindDiscarded, sha, sha, "refs/kontor/discarded/task-1")
	}
	if l := taskwork.LandingOf(&ent.Task{Metadata: good()}); l == nil || l.Outcome(context.Background(), t.TempDir()).RecoveryRef == nil {
		t.Fatalf("valid landing = %+v", l)
	}
	// As the server holds it before the database has turned it into a map.
	if l := taskwork.LandingOf(&ent.Task{Metadata: map[string]any{"landing": taskwork.Landing{Kind: taskwork.KindMerged, Branch: "b", Target: "main", HeadSHA: sha}}}); l == nil {
		t.Error("stored struct was not read")
	}
	for key, value := range map[string]any{
		"kind": "lost", "branch": "--upload-pack=x", "target": "a\u202eb", "headSha": "HEAD", "baseSha": "--output=x",
		"mergeSha": 7, "recoveryRef": "refs/heads/main; rm -rf ~", "at": "yesterday",
	} {
		meta := good()
		meta["landing"].(map[string]any)[key] = value
		if l := taskwork.LandingOf(&ent.Task{Metadata: meta}); l != nil {
			t.Errorf("%s = %v was accepted: %+v", key, value, l)
		}
	}
}
