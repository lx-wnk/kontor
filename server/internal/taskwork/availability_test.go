package taskwork_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

func addOrigin(t *testing.T, task *ent.Task) {
	t.Helper()
	git(t, task.Cwd, "config", "remote.origin.url", "https://example.com/r.git")
}

func TestAvailability(t *testing.T) {
	const (
		followUp = 1 << iota
		merge
		pullRequest
		discard
	)
	tests := []struct {
		name    string
		busy    bool
		arrange func(t *testing.T, task *ent.Task, base, head string)
		enabled int
		// reason per disabled action, as a part of the sentence
		merge, pullRequest, discard, followUp string
	}{
		{name: "all possible", arrange: func(*testing.T, *ent.Task, string, string) {}, enabled: followUp | merge | pullRequest | discard},
		{name: "busy", busy: true, arrange: func(*testing.T, *ent.Task, string, string) {},
			followUp: "Stop it or wait", merge: "Stop it or wait", pullRequest: "Stop it or wait", discard: "Stop it or wait"},
		{name: "cancelled", arrange: func(_ *testing.T, task *ent.Task, _, _ string) { task.CurrentStage = "cancelled" },
			enabled: discard, followUp: "cancelled", merge: "cancelled", pullRequest: "cancelled"},
		{name: "stopped in self review", arrange: func(_ *testing.T, task *ent.Task, _, _ string) { task.CurrentStage = "self_review" },
			enabled: followUp, merge: "not finished", pullRequest: "not finished", discard: "not finished"},
		{name: "never started", arrange: func(_ *testing.T, task *ent.Task, _, _ string) { task.CurrentStage = "backlog" },
			followUp: "once an agent has worked", merge: "not finished", pullRequest: "not finished", discard: "not finished"},
		{name: "job", arrange: func(_ *testing.T, task *ent.Task, _, _ string) { task.Kind = "job" },
			followUp: "single agent run", merge: "single agent run", pullRequest: "single agent run", discard: "single agent run"},
		{name: "no work", arrange: func(_ *testing.T, task *ent.Task, _, _ string) { task.Slug, task.WorktreePath = "other", nil },
			enabled: followUp, merge: "no branch of its own", pullRequest: "no branch of its own", discard: "no branch of its own"},
		{name: "merged", arrange: func(_ *testing.T, task *ent.Task, base, head string) {
			task.Metadata = landing(taskwork.KindMerged, base, head, "")
		}, enabled: followUp, merge: "merged into main", pullRequest: "merged into main", discard: "merged into main"},
		{name: "discarded", arrange: func(t *testing.T, task *ent.Task, base, head string) {
			removeWorktree(t, task)
			git(t, task.Cwd, "branch", "-D", "feat/task")
			task.Metadata = landing(taskwork.KindDiscarded, base, head, "refs/kontor/discarded/task-1")
		}, followUp: "run: git branch feat/task refs/kontor/discarded/task-1", merge: "git branch", pullRequest: "git branch", discard: "git branch"},
		{name: "discarded, branch kept", arrange: func(t *testing.T, task *ent.Task, base, head string) {
			removeWorktree(t, task)
			task.Metadata = landing(taskwork.KindDiscarded, base, head, "refs/kontor/discarded/task-1")
		}, followUp: "git branch feat/task-restored refs/", merge: "git branch", pullRequest: "git branch", discard: "git branch"},
		{name: "uncommitted file", arrange: func(t *testing.T, task *ent.Task, _, _ string) { write(t, *task.WorktreePath, "new.txt", "1") },
			enabled: followUp | discard, merge: "has 1 uncommitted file.", pullRequest: "has 1 uncommitted file."},
		{name: "installed packages", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			write(t, *task.WorktreePath, "node_modules/p.js", "1")
		}, enabled: followUp | merge | pullRequest | discard},
		{name: "worktree on another branch", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, *task.WorktreePath, "checkout", "-b", "other")
		}, enabled: followUp, merge: "on other, not on the task's branch feat/task", pullRequest: "on other", discard: "on other"},
		{name: "worktree detached", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, *task.WorktreePath, "checkout", "--detach")
		}, enabled: followUp, merge: "not on a branch", pullRequest: "not on a branch", discard: "not on a branch"},
		{name: "pull request with the latest commit", arrange: func(t *testing.T, task *ent.Task, _, head string) {
			task.Metadata = map[string]any{"pr_number": float64(3)}
			git(t, task.Cwd, "update-ref", "refs/remotes/origin/feat/task", head)
		}, enabled: followUp | discard, merge: "has a pull request", pullRequest: "already has the latest commit"},
		{name: "pull request behind", arrange: func(t *testing.T, task *ent.Task, base, _ string) {
			task.Metadata = map[string]any{"pr_number": float64(3)}
			git(t, task.Cwd, "update-ref", "refs/remotes/origin/feat/task", base)
		}, enabled: followUp | pullRequest | discard, merge: "has a pull request"},
		{name: "no origin", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, task.Cwd, "config", "--unset", "remote.origin.url")
		}, enabled: followUp | merge | discard, pullRequest: "no remote named origin"},
		{name: "nothing new", arrange: func(t *testing.T, task *ent.Task, base, _ string) {
			git(t, *task.WorktreePath, "reset", "--hard", base)
		}, enabled: followUp | merge | discard, pullRequest: "no commits that main does not have"},
		{name: "unknown target", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, task.Cwd, "config", "--unset", "branch.feat/task.gh-merge-base")
		}, enabled: followUp | discard, merge: "git config branch.feat/task.gh-merge-base <branch>", pullRequest: "git remote set-head origin --auto"},
		{name: "unknown target of a branch the shell would run", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			odd := "x;touch${IFS}pwned"
			task.SourceBranch = &odd
			git(t, *task.WorktreePath, "branch", "-m", odd)
			git(t, task.Cwd, "config", "--unset", "branch."+odd+".gh-merge-base")
		}, enabled: followUp | discard, merge: "run git config 'branch.x;touch${IFS}pwned.gh-merge-base' <branch>", pullRequest: "no other branch"},
		{name: "on the default branch", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, task.Cwd, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/feat/task")
		}, enabled: followUp | merge | discard, pullRequest: "feat/task is the default branch of origin"},
		{name: "target without common history", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			orphan := "orphan"
			task.TargetBranch = &orphan
			git(t, task.Cwd, "checkout", "--orphan", orphan)
			git(t, task.Cwd, "commit", "-m", "orphan")
		}, enabled: followUp | pullRequest | discard, merge: "no common history"},
		{name: "target that does not exist", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			typo := "typo"
			task.TargetBranch = &typo
		}, enabled: followUp | pullRequest | discard, merge: "The target branch typo does not exist."},
		{name: "project folder on another branch", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			git(t, task.Cwd, "checkout", "-b", "mine")
		}, enabled: followUp | pullRequest | discard, merge: "repo to main first"},
		{name: "changes in the project folder", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			write(t, task.Cwd, "first.txt", "mine")
		}, enabled: followUp | pullRequest | discard, merge: "has 1 uncommitted change."},
		{name: "ignored submodule moved in the project folder", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			addSubmodule(t, task.Cwd)
		}, enabled: followUp | pullRequest | discard, merge: "has 1 uncommitted change."},
		{name: "changes inside a submodule of the project folder", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			lib := addSubmodule(t, task.Cwd)
			git(t, task.Cwd, "update-index", "--cacheinfo", "160000,"+git(t, lib, "rev-parse", "HEAD")+",lib")
			git(t, task.Cwd, "commit", "-m", "move submodule")
			write(t, lib, "build.out", "untracked")
			git(t, task.Cwd, "config", "submodule.lib.ignore", "dirty")
		}, enabled: followUp | merge | pullRequest | discard},
		{name: "untracked file in the project folder", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			write(t, task.Cwd, "mine.txt", "mine")
		}, enabled: followUp | merge | pullRequest | discard},
		{name: "merge open in the project folder", arrange: func(t *testing.T, task *ent.Task, base, _ string) {
			write(t, task.Cwd, ".git/MERGE_HEAD", base+"\n")
		}, enabled: followUp | pullRequest | discard, merge: "A merge is in progress"},
		{name: "nested repository", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			nested := filepath.Join(*task.WorktreePath, "sub", "nested")
			write(t, nested, "f.txt", "1")
			git(t, nested, "init")
			git(t, nested, "add", "-A")
			git(t, nested, "commit", "-m", "x")
		}, enabled: followUp, merge: "uncommitted", pullRequest: "uncommitted", discard: "another git repository in sub/nested."},
		{name: "nested repository without commits", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			nested := filepath.Join(*task.WorktreePath, "nested")
			write(t, nested, "f.txt", "1")
			git(t, nested, "init")
		}, enabled: followUp, merge: "uncommitted", pullRequest: "uncommitted", discard: "another git repository in nested."},
		{name: "nested repository committed as a pointer", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			nested := filepath.Join(*task.WorktreePath, "nested")
			write(t, nested, "f.txt", "1")
			git(t, nested, "init")
			git(t, nested, "add", "-A")
			git(t, nested, "commit", "-m", "x")
			git(t, *task.WorktreePath, "add", "-A")
			git(t, *task.WorktreePath, "commit", "-m", "pointer")
		}, enabled: followUp, merge: "point to another git repository in nested, which", pullRequest: "point to another git repository in nested, which", discard: "another git repository in nested."},
		{name: "pointer already in the target", arrange: func(t *testing.T, task *ent.Task, base, _ string) {
			git(t, *task.WorktreePath, "update-index", "--add", "--cacheinfo", "160000,"+base+",old")
			git(t, *task.WorktreePath, "commit", "-m", "pointer")
			git(t, task.Cwd, "merge", "--ff-only", "feat/task")
			commit(t, *task.WorktreePath, "more.txt")
			if err := os.Mkdir(filepath.Join(*task.WorktreePath, "old"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, enabled: followUp | merge | pullRequest | discard},
		{name: "declared submodule", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			lib := addSubmodule(t, *task.WorktreePath)
			git(t, *task.WorktreePath, "update-index", "--cacheinfo", "160000,"+git(t, lib, "rev-parse", "HEAD")+",lib")
			git(t, *task.WorktreePath, "commit", "-m", "move submodule")
		}, enabled: followUp | merge | pullRequest, discard: "another git repository in lib."},
		{name: "worktree folder without .git", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			if err := os.Remove(filepath.Join(*task.WorktreePath, ".git")); err != nil {
				t.Fatal(err)
			}
		}, enabled: followUp, merge: "/wt is still there, but it is no longer a git worktree", pullRequest: "/wt is still there", discard: "/wt is still there"},
		{name: "worktree git no longer knows", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			if err := os.RemoveAll(filepath.Join(task.Cwd, ".git", "worktrees")); err != nil {
				t.Fatal(err)
			}
		}, enabled: followUp, merge: "/wt is still there", pullRequest: "/wt is still there", discard: "/wt is still there"},
		{name: "worktree and branch gone", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			removeWorktree(t, task)
			git(t, task.Cwd, "branch", "-D", "feat/task")
			source := "feat/task"
			task.SourceBranch, task.WorktreePath = &source, nil
		}, enabled: followUp, merge: "The branch feat/task does not exist", pullRequest: "The branch feat/task does not exist", discard: "The branch feat/task does not exist"},
		{name: "worktree gone", arrange: func(t *testing.T, task *ent.Task, _, _ string) { removeWorktree(t, task) },
			enabled: followUp | merge | pullRequest | discard},
		{name: "worktree folder deleted by hand", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			if err := os.RemoveAll(*task.WorktreePath); err != nil {
				t.Fatal(err)
			}
		}, enabled: followUp | merge | pullRequest | discard},
		{name: "worktree gone, branch not Kontor's", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			removeWorktree(t, task)
			git(t, task.Cwd, "config", "--unset", "branch.feat/task.kontor-created")
		}, enabled: followUp | merge | pullRequest, discard: "not created by Kontor"},
		{name: "worktree gone, branch checked out", arrange: func(t *testing.T, task *ent.Task, _, _ string) {
			removeWorktree(t, task)
			git(t, task.Cwd, "checkout", "feat/task")
		}, enabled: followUp | pullRequest, merge: "repo to main first", discard: "is checked out in"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task, base, head := newTask(t)
			addOrigin(t, task)
			tc.arrange(t, task, base, head)
			w, err := taskwork.Resolve(context.Background(), task)
			if err != nil && !errors.Is(err, taskwork.ErrNoWork) {
				t.Fatalf("Resolve: %v", err)
			}
			got := taskwork.Availability(context.Background(), task, w, tc.busy, nil)
			for _, a := range []struct {
				name   string
				bit    int
				action taskwork.Action
				reason string
			}{
				{"followUp", followUp, got.FollowUp, tc.followUp},
				{"merge", merge, got.Merge, tc.merge},
				{"pullRequest", pullRequest, got.PullRequest, tc.pullRequest},
				{"discard", discard, got.Discard, tc.discard},
			} {
				want := tc.enabled&a.bit != 0
				if a.action.Enabled != want || want != (a.action.Reason == "") || !strings.Contains(a.action.Reason, a.reason) || (!want && a.reason == "") {
					t.Errorf("%s = %+v, want enabled %v with reason %q", a.name, a.action, want, a.reason)
				}
			}
		})
	}
}

func TestCheck_CodesAndFiles(t *testing.T) {
	task, _, _ := newTask(t)
	addOrigin(t, task)
	check := func() taskwork.Blockers {
		return taskwork.Check(context.Background(), task, resolve(t, task), false, nil)
	}
	expect := func(r *taskwork.Refusal, code string, files ...string) {
		t.Helper()
		if r == nil || r.Code != code || !slices.Equal(r.Files, files) {
			t.Errorf("refusal = %+v, want %s %q", r, code, files)
		}
	}

	write(t, task.Cwd, "first.txt", "mine")
	expect(check().Merge, taskwork.CodeDirtyCheckout, "first.txt")
	git(t, task.Cwd, "checkout", "-f", "-b", "mine")
	expect(check().Merge, taskwork.CodeWrongBranch)
	write(t, *task.WorktreePath, "new.txt", "1")
	expect(check().PullRequest, taskwork.CodeDirtyWorktree, "new.txt")
	if err := os.Remove(filepath.Join(*task.WorktreePath, "new.txt")); err != nil {
		t.Fatal(err)
	}
	git(t, *task.WorktreePath, "init", "nested")
	expect(check().Discard, taskwork.CodeNestedRepo, "nested")
	expect(taskwork.Check(context.Background(), task, nil, true, nil).FollowUp, taskwork.CodeBusy)
}
