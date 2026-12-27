// Package checkpoint captures per-turn worktree snapshots into hidden git refs
// (refs/checkpoints/<taskID>/<seq>) and restores a worktree to any snapshot.
// All snapshots use a temporary git index so the agent's real index and HEAD are
// never touched.
package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const snapshotTimeout = 60 * time.Second

// skippedDirs are the folders, at any depth, whose untracked files stay out of a
// snapshot whatever .gitignore says; tracked files in them are included. The
// watcher ignores the same folders (shouldIgnore).
var skippedDirs = []string{"node_modules", "dist"}

// SnapshotResult carries the output of a Snapshot call.
type SnapshotResult struct {
	TreeSHA      string
	CommitSHA    string
	FilesChanged int
	// Skipped is true when the tree is identical to prevTreeSHA — no new
	// checkpoint ref or commit was created.
	Skipped bool
}

// Snapshot captures the worktree state (tracked + non-ignored untracked, except
// under skippedDirs) into refs/checkpoints/<taskID>/<seq>. Identical trees (prevTreeSHA match) are
// skipped. See SnapshotWithParent for chaining checkpoint commits.
func Snapshot(ctx context.Context, worktreePath, taskID string, seq int, prevTreeSHA string) (SnapshotResult, error) {
	return SnapshotWithParent(ctx, worktreePath, taskID, seq, prevTreeSHA, "")
}

// SnapshotWithParent is Snapshot with an explicit parent commit for commit-tree,
// so checkpoint commits form a chain. prevTreeSHA drives the identical-tree skip;
// prevCommitSHA (when non-empty) becomes the new commit's parent.
func SnapshotWithParent(ctx context.Context, worktreePath, taskID string, seq int, prevTreeSHA, prevCommitSHA string) (SnapshotResult, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()

	treeSHA, err := WorkTree(ctx, worktreePath, skippedDirs)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot: %w", err)
	}

	if prevTreeSHA != "" && treeSHA == prevTreeSHA {
		return SnapshotResult{Skipped: true, TreeSHA: treeSHA}, nil
	}

	lsOut, _ := runGit(ctx, worktreePath, os.Environ(), "ls-tree", "-r", "--name-only", treeSHA)
	filesChanged := len(splitLines(lsOut))

	ctArgs := []string{"commit-tree", treeSHA, "-m", fmt.Sprintf("checkpoint: %s seq %d", taskID, seq)}
	if prevCommitSHA != "" {
		ctArgs = append(ctArgs, "-p", prevCommitSHA)
	}
	commitOut, err := runGit(ctx, worktreePath, os.Environ(), ctArgs...)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot: git commit-tree: %s: %w", commitOut, err)
	}
	commitSHA := strings.TrimSpace(commitOut)

	refName := fmt.Sprintf("refs/checkpoints/%s/%d", taskID, seq)
	if out, err := runGit(ctx, worktreePath, os.Environ(), "update-ref", refName, commitSHA); err != nil {
		return SnapshotResult{}, fmt.Errorf("snapshot: update-ref %s: %s: %w", refName, out, err)
	}

	return SnapshotResult{TreeSHA: treeSHA, CommitSHA: commitSHA, FilesChanged: filesChanged}, nil
}

// Restore makes the working tree at worktreePath match treeSHA: files in the tree
// are written, files absent from the tree (tracked or untracked-non-ignored) are
// removed. Files that a snapshot may lack although they existed are left alone:
// those under skippedDirs, and tracked files that .gitignore covers, which
// snapshots of earlier versions left out. HEAD and the branch ref are never
// touched. repoDir is the git repo root (may equal worktreePath).
func Restore(ctx context.Context, repoDir, worktreePath, treeSHA string) error {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()

	lsOut, err := runGit(ctx, repoDir, os.Environ(), "ls-tree", "-r", "-z", "--name-only", treeSHA)
	if err != nil {
		return fmt.Errorf("restore: ls-tree: %s: %w", lsOut, err)
	}
	ignoredOut, err := runGit(ctx, worktreePath, os.Environ(), "ls-files", "-z", "--cached", "--ignored", "--exclude-standard")
	if err != nil {
		return fmt.Errorf("restore: ls-files: %s: %w", ignoredOut, err)
	}
	keep := make(map[string]bool)
	for f := range strings.SplitSeq(lsOut+ignoredOut, "\x00") {
		keep[f] = true
	}

	presentOut, err := runGit(ctx, worktreePath, os.Environ(), "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return fmt.Errorf("restore: ls-files: %s: %w", presentOut, err)
	}
	for f := range strings.SplitSeq(presentOut, "\x00") {
		if !keep[f] && !inSkippedDir(f) && !behindSymlink(worktreePath, f) {
			_ = os.Remove(filepath.Join(worktreePath, f))
		}
	}

	tmpPath, err := tempIndexFile()
	if err != nil {
		return fmt.Errorf("restore: create temp index: %w", err)
	}
	defer func() { _ = os.Remove(tmpPath) }()

	env := append(os.Environ(), "GIT_INDEX_FILE="+tmpPath)
	if out, err := runGit(ctx, worktreePath, env, "read-tree", treeSHA); err != nil {
		return fmt.Errorf("restore: read-tree: %s: %w", out, err)
	}

	prefix := worktreePath
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if out, err := runGit(ctx, repoDir, env, "checkout-index", "-a", "-f", "--prefix="+prefix); err != nil {
		return fmt.Errorf("restore: checkout-index: %s: %w", out, err)
	}
	return nil
}

// behindSymlink reports whether a folder on the way to path is a symlink. Git still
// lists the files that were tracked there, but what is there now lies elsewhere.
func behindSymlink(worktreePath, path string) bool {
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		if info, err := os.Lstat(filepath.Join(worktreePath, dir)); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func inSkippedDir(path string) bool {
	dirs := strings.Split(path, "/")
	return slices.ContainsFunc(dirs[:len(dirs)-1], func(dir string) bool { return slices.Contains(skippedDirs, dir) })
}

// DeleteCheckpointRefs removes all refs/checkpoints/<taskID>/* refs from the repo.
func DeleteCheckpointRefs(ctx context.Context, repoDir, taskID string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	out, err := runGit(ctx, repoDir, os.Environ(),
		"for-each-ref", "--format=%(refname)", "refs/checkpoints/"+taskID+"/")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	for _, ref := range splitLines(out) {
		if delOut, derr := runGit(ctx, repoDir, os.Environ(), "update-ref", "-d", ref); derr != nil {
			return fmt.Errorf("deleteCheckpointRefs: delete %s: %s: %w", ref, delOut, derr)
		}
	}
	return nil
}

// DeleteCheckpointRefSeqs deletes refs/checkpoints/<taskID>/<seq> for each seq.
// Used when pruning old checkpoint rows so the matching git refs (and their objects)
// don't accumulate until worktree teardown.
func DeleteCheckpointRefSeqs(ctx context.Context, repoDir, taskID string, seqs []int) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var errs []error
	for _, seq := range seqs {
		ref := fmt.Sprintf("refs/checkpoints/%s/%d", taskID, seq)
		if out, err := runGit(ctx, repoDir, os.Environ(), "update-ref", "-d", ref); err != nil {
			errs = append(errs, fmt.Errorf("delete %s: %s: %w", ref, out, err))
		}
	}
	return errors.Join(errs...)
}

// WorkTree writes the working state at dir as a tree and returns its ID: the
// index, every change to a tracked file, and all untracked files that are not
// ignored. exclude names directories (at any depth) whose untracked files are
// left out; tracked files under them stay. The real index is never written, and
// a failure is always an error, never a partial tree. A nested repository is
// stored as a pointer to its commit; without a commit, git refuses it.
func WorkTree(ctx context.Context, dir string, exclude []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()

	tmpPath, err := tempIndexFile()
	if err != nil {
		return "", fmt.Errorf("worktree tree: create temp index: %w", err)
	}
	defer func() { _ = os.Remove(tmpPath) }()

	out, err := runGit(ctx, dir, os.Environ(), "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("worktree tree: find index: %s: %w", out, err)
	}
	index := strings.TrimSuffix(out, "\n")
	if !filepath.IsAbs(index) {
		index = filepath.Join(dir, index)
	}
	if err := copyIndex(index, tmpPath); err != nil {
		return "", fmt.Errorf("worktree tree: copy index: %w", err)
	}

	env := append(os.Environ(), "GIT_INDEX_FILE="+tmpPath)
	untracked := []string{":/"}
	for _, name := range exclude {
		untracked = append(untracked, ":(top,exclude,glob)**/"+name+"/**")
	}
	for _, args := range [][]string{
		{"add", "-u"}, // the whole tree; git 2.56 fails for ":/" while nothing is tracked
		append([]string{"add", "-A", "--"}, untracked...),
	} {
		if out, err := runGit(ctx, dir, env, append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...); err != nil {
			return "", fmt.Errorf("worktree tree: git add: %s: %w", out, err)
		}
	}

	tree, err := runGit(ctx, dir, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("worktree tree: git write-tree: %s: %w", tree, err)
	}
	return strings.TrimSpace(tree), nil
}

// copyIndex copies a git index with its mtime: git compares a file's mtime with
// it to tell whether the file may have changed right after the index was written.
// A repository without an index yet is left to git, which starts an empty one.
func copyIndex(src, dst string) error {
	info, err := os.Stat(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src) // #nosec G304 -- path reported by git for the worktree's own index
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil { // #nosec G703 -- dst is our own temporary file
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// tempIndexFile returns a unique, non-existent path for a throwaway GIT_INDEX_FILE.
// git refuses to operate on a zero-byte index, so the reserved file is removed and
// git is left to create a fresh index at that path.
func tempIndexFile() (string, error) {
	tmp, err := os.CreateTemp("", "cp-idx-*")
	if err != nil {
		return "", err
	}
	path := tmp.Name()
	_ = tmp.Close()
	if err := os.Remove(path); err != nil {
		return "", err
	}
	return path, nil
}

// runGit returns git's stdout, or all it printed when it failed.
func runGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stderr.String() + stdout.String(), err
	}
	return stdout.String(), nil
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}
