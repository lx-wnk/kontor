package checkpoint_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/checkpoint"
)

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	run("commit", "--allow-empty", "-m", "init")
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshot_CapturesTrackedAndUntracked(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "tracked.go", "package main")
	_ = exec.Command("git", "-C", dir, "add", "tracked.go").Run()
	_ = exec.Command("git", "-C", dir, "commit", "-m", "add tracked").Run()
	writeFile(t, dir, "untracked.txt", "hello untracked")

	res, err := checkpoint.Snapshot(context.Background(), dir, "task-1", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.TreeSHA == "" || res.CommitSHA == "" {
		t.Fatal("empty SHA")
	}
	out, _ := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", res.TreeSHA).Output()
	if !strings.Contains(string(out), "untracked.txt") {
		t.Fatalf("untracked.txt not in tree:\n%s", out)
	}
	if res.FilesChanged < 2 {
		t.Fatalf("expected >=2 files, got %d", res.FilesChanged)
	}
}

func TestSnapshot_NodeModulesSkipped(t *testing.T) {
	dir := initRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "node_modules/pkg/index.js", "module.exports={}")
	writeFile(t, dir, "real.go", "package main")

	res, err := checkpoint.Snapshot(context.Background(), dir, "task-nm", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", res.TreeSHA).Output()
	if strings.Contains(string(out), "node_modules") {
		t.Fatal("node_modules must not appear in checkpoint tree")
	}
}

func TestSnapshot_NestedNodeModulesSkipped(t *testing.T) {
	dir := initRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "packages", "x", "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "packages/x/node_modules/pkg/index.js", "module.exports={}")
	writeFile(t, dir, "packages/x/real.go", "package x")

	res, err := checkpoint.Snapshot(context.Background(), dir, "task-nnm", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", res.TreeSHA).Output()
	if strings.Contains(string(out), "node_modules") {
		t.Fatalf("nested node_modules must not appear in checkpoint tree:\n%s", out)
	}
	if !strings.Contains(string(out), "packages/x/real.go") {
		t.Fatalf("real source under packages/x must be captured:\n%s", out)
	}
}

func TestSnapshot_IdenticalTreeSkipped(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "a.go", "package main")

	res1, err := checkpoint.Snapshot(context.Background(), dir, "task-x", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	res2, err := checkpoint.Snapshot(context.Background(), dir, "task-x", 2, res1.TreeSHA)
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Skipped {
		t.Fatal("expected Skipped=true for identical tree")
	}
}

func TestRestore_ExactMatch(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "main.go", "package main\n\nfunc main(){}")
	writeFile(t, dir, "extra.txt", "untracked too")

	res, err := checkpoint.Snapshot(context.Background(), dir, "task-r", 1, "")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate agent damage: overwrite a file, add a new file, delete original.
	writeFile(t, dir, "main.go", "CORRUPTED")
	writeFile(t, dir, "new_file_after.go", "package x")
	_ = os.Remove(filepath.Join(dir, "extra.txt"))

	if err := checkpoint.Restore(context.Background(), dir, dir, res.TreeSHA); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if string(got) != "package main\n\nfunc main(){}" {
		t.Fatalf("main.go not restored: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "extra.txt")); err != nil {
		t.Fatal("extra.txt should be restored")
	}
	if _, err := os.Stat(filepath.Join(dir, "new_file_after.go")); err == nil {
		t.Fatal("new_file_after.go should be removed after restore")
	}
}

func TestDeleteCheckpointRefs(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "a.go", "package a")
	res, _ := checkpoint.Snapshot(context.Background(), dir, "task-del", 1, "")
	if res.Skipped {
		t.Fatal("expected non-skipped snapshot")
	}
	out, _ := exec.Command("git", "-C", dir, "for-each-ref", "refs/checkpoints/task-del/").Output()
	if !strings.Contains(string(out), "task-del") {
		t.Fatal("ref not found before delete")
	}
	if err := checkpoint.DeleteCheckpointRefs(context.Background(), dir, "task-del"); err != nil {
		t.Fatal(err)
	}
	out2, _ := exec.Command("git", "-C", dir, "for-each-ref", "refs/checkpoints/task-del/").Output()
	if strings.Contains(string(out2), "task-del") {
		t.Fatal("ref should be gone after delete")
	}
}

// A snapshot leaves out untracked files under dist/ and node_modules/, so a
// revert must neither lose the tracked ones there nor remove the untracked.
func TestRestore_KeepsFilesUnderSkippedFolders(t *testing.T) {
	dir := initRepo(t)
	writeDeep(t, dir, ".gitignore", "*.cfg\n")
	writeDeep(t, dir, "dist/t.js", "tracked")
	writeDeep(t, dir, "local.cfg", "tracked although ignored")
	writeDeep(t, dir, "main.go", "1")
	git(t, dir, "add", "-A")
	git(t, dir, "add", "-f", "local.cfg")
	git(t, dir, "commit", "-m", "files")
	writeDeep(t, dir, "dist/u.js", "untracked")
	writeDeep(t, dir, "a/node_modules/p.js", "untracked")

	snapshot, err := checkpoint.Snapshot(context.Background(), dir, "task-d", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	// As snapshots were written before they started from the index.
	old := git(t, dir, "rev-parse", "HEAD:main.go")
	oldTree := gitIn(t, dir, "100644 blob "+old+"\tmain.go\n", "mktree")

	for name, tree := range map[string]string{"snapshot": snapshot.TreeSHA, "snapshot of an earlier version": oldTree} {
		t.Run(name, func(t *testing.T) {
			writeDeep(t, dir, "main.go", "2")
			writeDeep(t, dir, "neü.go", "new")
			if tree != oldTree {
				writeDeep(t, dir, "dist/t.js", "changed")
			}
			if err := checkpoint.Restore(context.Background(), dir, dir, tree); err != nil {
				t.Fatal(err)
			}
			for file, want := range map[string]string{
				"main.go": "1", "dist/t.js": "tracked", "dist/u.js": "untracked",
				"a/node_modules/p.js": "untracked", "local.cfg": "tracked although ignored",
			} {
				if got, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(got) != want {
					t.Errorf("%s = %q, %v, want %q", file, got, err, want)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "neü.go")); err == nil {
				t.Error("neü.go was added after the snapshot and should be gone")
			}
		})
	}
}

func gitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func TestRestore_LeavesFilesBehindASymlinkAlone(t *testing.T) {
	dir, outside := initRepo(t), t.TempDir()
	writeDeep(t, dir, "data/x.txt", "tracked")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "data")
	writeFile(t, outside, "x.txt", "the user's")
	withFolder, err := checkpoint.Snapshot(context.Background(), dir, "task-ln", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	withLink, err := checkpoint.Snapshot(context.Background(), dir, "task-ln", 2, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, tree := range []string{withLink.TreeSHA, withFolder.TreeSHA} {
		if err := checkpoint.Restore(context.Background(), dir, dir, tree); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(outside, "x.txt")); err != nil || string(got) != "the user's" {
			t.Fatalf("file outside the worktree: %q, %v", got, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "data", "x.txt")); err != nil || string(got) != "tracked" {
		t.Errorf("data/x.txt = %q, %v", got, err)
	}
}

// Git writes warnings and traces to stderr while it succeeds.
func TestSnapshotAndRestore_IgnoreWhatGitSaysOnStderr(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "kept.txt", "1")
	t.Setenv("GIT_TRACE", "1")
	snap, err := checkpoint.Snapshot(context.Background(), dir, "task-err", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a-later.txt", "1")
	if err := checkpoint.Restore(context.Background(), dir, dir, snap.TreeSHA); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a-later.txt")); !os.IsNotExist(err) {
		t.Errorf("a-later.txt is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "kept.txt")); err != nil {
		t.Error(err)
	}
}
