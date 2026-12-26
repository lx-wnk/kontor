package taskwork_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// list renders the changed files as "status path +additions -deletions".
func list(t *testing.T, w *taskwork.Work) []string {
	t.Helper()
	files, truncated, err := w.Files(context.Background())
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	if truncated {
		t.Error("list is truncated")
	}
	out := []string{}
	for _, f := range files {
		line := fmt.Sprintf("%s %s +%d -%d", f.Status, f.Path, f.Additions, f.Deletions)
		if f.OldPath != nil {
			line += " from " + *f.OldPath
		}
		if f.Binary {
			line += " binary"
		}
		out = append(out, line)
	}
	return out
}

func patch(t *testing.T, w *taskwork.Work, path, oldPath string) string {
	t.Helper()
	out, tooLarge, err := taskwork.Patch(context.Background(), w.Dir, w.BaseSHA, w.Revision, path, oldPath)
	if err != nil || tooLarge {
		t.Fatalf("Patch(%q): tooLarge %v, %v", path, tooLarge, err)
	}
	return out
}

// newRichTask has one change of every kind, committed and not.
func newRichTask(t *testing.T) *ent.Task {
	t.Helper()
	task, _, _ := newTask(t)
	repo, wt := task.Cwd, *task.WorktreePath
	for name, content := range map[string]string{
		".gitignore": "*.log\n", "gone.txt": "a\n", "old name.txt": "1\n2\n3\n4\n5\n", "keep.txt": "a\nb\n",
	} {
		write(t, repo, name, content)
	}
	write(t, repo, "dist/t.js", "built\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "more files")
	git(t, wt, "merge", "--no-edit", "main")

	git(t, wt, "mv", "old name.txt", "neuer Name ü.txt")
	git(t, wt, "rm", "gone.txt")
	git(t, wt, "commit", "-m", "rename and delete")
	write(t, wt, "keep.txt", "a\nc\nd\n")
	write(t, wt, "-x", "1\n")
	write(t, wt, "bild.bin", "\x00\x01")
	write(t, wt, "debug.log", "ignored")
	write(t, wt, "node_modules/p.js", "untracked")
	return task
}

var richFiles = []string{
	"added -x +1 -0", "added bild.bin +0 -0 binary", "deleted gone.txt +0 -1", "modified keep.txt +2 -1",
	"renamed neuer Name ü.txt +0 -0 from old name.txt", "added work.txt +1 -0",
}

func TestFiles_EveryKindOfChange(t *testing.T) {
	task := newRichTask(t)
	wt := *task.WorktreePath
	// Settings of the user must not reach the output, nor may their programs run.
	ran := filepath.Join(t.TempDir(), "ran")
	for key, value := range map[string]string{
		"diff.external": "touch " + ran, "diff.renames": "false", "diff.noprefix": "true", "color.ui": "always",
		"diff.txt.textconv": "touch " + ran + ";cat", "diff.relative": "true",
	} {
		git(t, task.Cwd, "config", key, value)
	}
	write(t, task.Cwd, ".git/info/attributes", "*.txt diff=txt\n")
	indexPath := git(t, wt, "rev-parse", "--git-path", "index")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	status := git(t, wt, "--no-optional-locks", "status", "--porcelain")

	w := resolve(t, task)
	if got := list(t, w); !slices.Equal(got, richFiles) {
		t.Errorf("files =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(richFiles, "\n"))
	}
	for path, want := range map[string]string{
		"keep.txt": "--- a/keep.txt\n+++ b/keep.txt\n@@ -1,2 +1,3 @@\n a\n-b\n+c\n+d\n",
		"-x":       "+++ b/-x\n@@ -0,0 +1 @@\n+1\n",
		"bild.bin": "Binary files /dev/null and b/bild.bin differ",
		"gone.txt": "+++ /dev/null",
	} {
		if got := patch(t, w, path, ""); !strings.Contains(got, want) {
			t.Errorf("patch of %s =\n%s\nwant it to contain\n%s", path, got, want)
		}
	}
	if got := patch(t, w, "neuer Name ü.txt", "old name.txt"); !strings.Contains(got, "rename from old name.txt\nrename to neuer Name ü.txt\n") {
		t.Errorf("patch of the renamed file =\n%s", got)
	}

	if _, err := os.Stat(ran); err == nil {
		t.Error("a configured diff program was run")
	}
	after, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(index) != string(after) || status != git(t, wt, "--no-optional-locks", "status", "--porcelain") {
		t.Error("index or status changed")
	}
}

func TestFiles_SameDiffWithoutWorktreeAndAfterTheMerge(t *testing.T) {
	task := newRichTask(t)
	git(t, *task.WorktreePath, "add", "-A", "--", ":!node_modules")
	git(t, *task.WorktreePath, "commit", "-m", "rest")
	w := resolve(t, task)
	check := func(when string) {
		t.Helper()
		if got := list(t, resolve(t, task)); !slices.Equal(got, richFiles) {
			t.Errorf("%s: files = %q", when, got)
		}
	}
	check("committed")
	commit(t, task.Cwd, "on-main.txt")
	check("target moved on")
	removeWorktree(t, task)
	check("worktree gone")
	task.Metadata = landing(taskwork.KindMerged, w.BaseSHA, w.HeadSHA, "")
	git(t, task.Cwd, "merge", "--no-ff", "--no-edit", "feat/task")
	git(t, task.Cwd, "branch", "-D", "feat/task")
	check("merged and branch deleted")
	// The project folder may lie below the root of the repository.
	task.Cwd = filepath.Join(task.Cwd, "dist")
	check("from a subfolder")
	if got := patch(t, resolve(t, task), "keep.txt", ""); !strings.Contains(got, "+c") {
		t.Errorf("patch from a subfolder = %q", got)
	}
}

// addSubmodule commits a submodule in dir that git is told to ignore, and
// returns the submodule's folder with a second commit checked out in it.
func addSubmodule(t *testing.T, dir string) string {
	t.Helper()
	lib := filepath.Join(dir, "lib")
	write(t, lib, "lib.txt", "1")
	git(t, lib, "init", "-b", "main")
	commit(t, lib, "one.txt")
	write(t, dir, ".gitmodules", "[submodule \"lib\"]\n\tpath = lib\n\turl = ../lib\n\tignore = all\n")
	git(t, dir, "add", "-A")
	git(t, dir, "add", "-f", "lib")
	git(t, dir, "commit", "-m", "add submodule")
	commit(t, lib, "two.txt")
	return lib
}

func TestFiles_ShowsASubmoduleGitIsToldToIgnore(t *testing.T) {
	task, _, _ := newTask(t)
	wt := *task.WorktreePath
	lib := addSubmodule(t, wt)
	git(t, task.Cwd, "update-ref", "refs/heads/main", git(t, wt, "rev-parse", "HEAD"))
	git(t, wt, "update-index", "--cacheinfo", "160000,"+git(t, lib, "rev-parse", "HEAD")+",lib")
	git(t, wt, "commit", "-m", "move submodule")
	w := resolve(t, task)
	if got := list(t, w); !slices.Equal(got, []string{"modified lib +1 -1"}) {
		t.Errorf("files = %q", got)
	}
	if got := patch(t, w, "lib", ""); !strings.Contains(got, "+Subproject commit") {
		t.Errorf("patch = %q", got)
	}
}

func TestChanges_UnknownTargetShowsOnlyUncommitted(t *testing.T) {
	task, _, _ := newTask(t)
	git(t, task.Cwd, "config", "--unset", "branch.feat/task.gh-merge-base")
	write(t, *task.WorktreePath, "new.txt", "1")
	w := resolve(t, task)
	if got := list(t, w); !slices.Equal(got, []string{"added new.txt +1 -0"}) {
		t.Errorf("files = %q", got)
	}
	// Without a base the client names the head commit instead.
	write(t, *task.WorktreePath, "work.txt", "work.txt\nmore\n")
	w = resolve(t, task)
	got, _, err := taskwork.Patch(context.Background(), w.Dir, w.HeadSHA, w.Revision, "work.txt", "")
	if err != nil || !strings.Contains(got, "+more") {
		t.Errorf("patch against the head = %q, %v", got, err)
	}
	if commits, err := w.Commits(context.Background()); err != nil || len(commits) != 0 {
		t.Errorf("commits = %v, %v, want none", commits, err)
	}
}

func TestChanges_Limits(t *testing.T) {
	task, _, _ := newTask(t)
	wt := *task.WorktreePath
	for i := range 101 {
		git(t, wt, "commit", "--allow-empty", "-m", fmt.Sprintf("commit %d", i))
	}
	for i := range 2001 {
		write(t, wt, fmt.Sprintf("many/%04d", i), "")
	}
	write(t, wt, "big.txt", strings.Repeat("0123456789\n", 60_000))
	w := resolve(t, task)
	files, truncated, err := w.Files(context.Background())
	if err != nil || len(files) != 2000 || !truncated {
		t.Errorf("files = %d, truncated %v, %v", len(files), truncated, err)
	}
	commits, err := w.Commits(context.Background())
	if err != nil || len(commits) != 100 || commits[0].Subject != "commit 100" || commits[0].SHA != w.HeadSHA {
		t.Errorf("commits = %d, first %+v, %v", len(commits), commits[0], err)
	}
	if out, tooLarge, err := taskwork.Patch(context.Background(), wt, w.BaseSHA, w.Revision, "big.txt", ""); err != nil || !tooLarge || out != "" {
		t.Errorf("big patch: %d bytes, tooLarge %v, %v", len(out), tooLarge, err)
	}
}

func TestPatch_UnknownObjectsAndRevisions(t *testing.T) {
	task, base, head := newTask(t)
	if out, _, err := taskwork.Patch(context.Background(), task.Cwd, base, strings.Repeat("1", 40), "work.txt", ""); err != nil || out != "" {
		t.Errorf("unknown object: %q, %v, want an empty patch", out, err)
	}
	for _, rev := range []string{"HEAD", "--output=x", "", head[:12]} {
		if _, _, err := taskwork.Patch(context.Background(), task.Cwd, base, rev, "work.txt", ""); err == nil {
			t.Errorf("rev %q was accepted", rev)
		}
	}
	if _, err := taskwork.Dir(context.Background(), &ent.Task{Cwd: t.TempDir()}); !errors.Is(err, taskwork.ErrNoWork) {
		t.Errorf("Dir outside a repository: %v, want ErrNoWork", err)
	}
}
