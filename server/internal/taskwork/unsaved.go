package taskwork

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Unsaved lists what is in the worktree dir and in no commit, so that it would
// be gone with the folder. Ignored files don't count. A folder that is not there
// holds nothing; an error means unknown, never "nothing".
func Unsaved(ctx context.Context, dir string) ([]string, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	changed, err := changedPaths(ctx, dir, "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	nested, err := nestedRepos(ctx, dir)
	if err != nil {
		return nil, err
	}
	hidden, err := HiddenFiles(ctx, dir)
	if err != nil {
		return nil, err
	}
	return slices.Concat(changed, nested, hidden), nil
}

// HiddenFiles lists the files in dir marked assume-unchanged or skip-worktree.
// git status, git add and git worktree remove all pass over changes to them.
func HiddenFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := git(ctx, dir, "ls-files", "-v", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for entry := range strings.SplitSeq(out, "\x00") {
		tag, name, _ := strings.Cut(entry, " ")
		if tag != "S" && tag == strings.ToUpper(tag) {
			continue
		}
		// A sparse checkout marks the files it leaves out.
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			files = append(files, name)
		}
	}
	return files, nil
}
