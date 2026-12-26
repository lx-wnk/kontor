package checkpoint_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/checkpoint"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func writeDeep(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, name, content)
}

func TestWorkTree_HoldsTheWholeWorkingState(t *testing.T) {
	dir := initRepo(t)
	writeDeep(t, dir, ".gitignore", "*.log\n")
	writeDeep(t, dir, "dist/tracked.js", "1")
	writeDeep(t, dir, "sub/changed.txt", "1")
	writeDeep(t, dir, "gone.txt", "1")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "files")

	writeDeep(t, dir, "sub/changed.txt", "2")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeDeep(t, dir, "new ü.txt", "1")
	writeDeep(t, dir, "ignored.log", "1")
	writeDeep(t, dir, "dist/untracked.js", "1")
	writeDeep(t, dir, "a/node_modules/x.js", "1")
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		exclude []string
		want    []string
	}{
		{"everything", nil, []string{".gitignore", "a/node_modules/x.js", "dist/tracked.js", "dist/untracked.js", "new ü.txt", "sub/changed.txt"}},
		{"untracked files under excluded folders left out", []string{"node_modules", "dist"}, []string{".gitignore", "dist/tracked.js", "new ü.txt", "sub/changed.txt"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// From a subfolder as well: the tree is always the whole worktree.
			for _, from := range []string{dir, filepath.Join(dir, "sub")} {
				tree, err := checkpoint.WorkTree(context.Background(), from, tc.exclude)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(git(t, dir, "ls-tree", "-r", "-z", "--name-only", tree), "\x00")
				if got != strings.Join(tc.want, "\x00") {
					t.Errorf("from %s: files = %q, want %q", from, strings.Split(got, "\x00"), tc.want)
				}
				if c := git(t, dir, "cat-file", "blob", tree+":sub/changed.txt"); c != "2" {
					t.Errorf("changed.txt = %q, want the working copy", c)
				}
			}
		})
	}

	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the real index was written")
	}
}

// A file changed in the same clock tick as the index was written, to the same
// size, can only be told apart by the index's own mtime.
func TestWorkTree_SeesAChangeInTheTickOfTheIndex(t *testing.T) {
	dir := initRepo(t)
	file := filepath.Join(dir, "f.txt")
	tick := time.Now().Add(-time.Hour).Truncate(time.Second)
	writeFile(t, dir, "f.txt", "old")
	if err := os.Chtimes(file, tick, tick); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "config", "core.trustctime", "false")
	git(t, dir, "add", "f.txt")
	writeFile(t, dir, "f.txt", "new")
	for _, p := range []string{file, filepath.Join(dir, ".git", "index")} {
		if err := os.Chtimes(p, tick, tick); err != nil {
			t.Fatal(err)
		}
	}

	tree, err := checkpoint.WorkTree(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "cat-file", "blob", tree+":f.txt"); got != "new" {
		t.Errorf("f.txt = %q, want %q", got, "new")
	}
}

func TestWorkTree_NoIndexYet(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	writeFile(t, dir, "f.txt", "1")
	tree, err := checkpoint.WorkTree(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := git(t, dir, "ls-tree", "--name-only", tree); got != "f.txt" {
		t.Errorf("files = %q", got)
	}
}

func TestWorkTree_NestedRepoWithoutCommitIsAnError(t *testing.T) {
	dir := initRepo(t)
	writeDeep(t, dir, "nested/f.txt", "1")
	git(t, filepath.Join(dir, "nested"), "init")
	if tree, err := checkpoint.WorkTree(context.Background(), dir, nil); err == nil {
		t.Errorf("got tree %s, want an error", tree)
	}
}
