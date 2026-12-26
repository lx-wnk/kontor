package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// mergeBranch merges work's branch into the branch checked out in dir and
// returns the merge commit, "" when there was nothing left to merge. What can be
// known beforehand is refused before dir is touched. After a failure it puts dir
// back or says that it could not.
func mergeBranch(ctx context.Context, dir string, work *taskwork.Work) (string, error) {
	if isMerged(ctx, dir, work.HeadSHA) {
		return "", nil
	}
	// Git names paths from the top, and the task may live in a folder below it.
	top, err := landingGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	headBefore, filesBefore, err := checkoutState(ctx, top)
	if err != nil {
		return "", refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	plan, err := planMerge(ctx, top, headBefore, work)
	if err != nil {
		return "", err
	}
	if err := plan.check(ctx, top); err != nil {
		return "", err
	}

	// The full ref, because a tag can have the branch's name; git would write that
	// into its own message.
	out, _ := gitWithHooks(ctx, top, "merge", "--no-ff", "--no-edit",
		"-m", fmt.Sprintf("Merge branch '%s' into %s", work.Branch, work.Target), "refs/heads/"+work.Branch)
	// Not the exit code: a hook can fail after the commit, and a --no-commit in
	// the user's config ends without one.
	if isMerged(ctx, dir, work.HeadSHA) {
		sha, err := landingGit(ctx, dir, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return "", refuseLanding("%s is merged, but Kontor could not read the merge commit: %s", work.Branch, err)
		}
		return sha, nil
	}

	unmerged, _ := landingGit(ctx, top, "diff", "--name-only", "--diff-filter=U", "-z")
	conflicts := nulFields(unmerged)
	// Only our own merge: the user may have started one in the meantime.
	open, _ := landingGit(ctx, top, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if open == work.HeadSHA {
		_, _ = gitWithHooks(ctx, top, "merge", "--abort")
	}

	headAfter, filesAfter, err := checkoutState(ctx, top)
	// git status does not list ignored files.
	leftOver, leftErr := filesInTheWay(ctx, top, plan.added)
	if err != nil || leftErr != nil || headAfter != headBefore || !maps.Equal(filesAfter, filesBefore) || len(leftOver) > 0 {
		// Stopped before git wrote MERGE_HEAD, the merge is staged but can't be aborted.
		undo := "git reset --merge takes back what the merge staged"
		if open != "" {
			undo = "git merge --abort ends the merge that is open there"
		}
		refusal := &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Files: leftOver, Message: fmt.Sprintf(
			"The merge failed, and %s is not as it was before. Kontor left it alone. Look at it with git status; %s. Git said: %s", dir, undo, gitSaid(out))}
		for file, state := range filesAfter {
			if filesBefore[file] != state {
				refusal.Files = append(refusal.Files, file)
			}
		}
		slices.Sort(refusal.Files)
		return "", refusal
	}
	if len(conflicts) > 0 {
		refusal := conflictRefusal(work, conflicts)
		refusal.Message += fmt.Sprintf(" The merge was undone, %s is as before.", dir)
		return "", refusal
	}
	return "", refuseLanding("Git did not merge %s into %s. %s is as before. Git said: %s", work.Branch, work.Target, dir, gitSaid(out))
}

func conflictRefusal(work *taskwork.Work, files []string) *taskwork.Refusal {
	return &taskwork.Refusal{Code: taskwork.CodeConflict, Files: files,
		Message: fmt.Sprintf("%s and %s conflict.", work.Branch, work.Target)}
}

// mergePlan is what a merge will do to the project folder.
type mergePlan struct {
	tree    string   // the result; "" when git is too old to tell
	added   []string // files the folder's commit does not have
	removed []string // files the result no longer has
	changed []string // all of them, and those with new content
}

// planMerge works out the merge of work into head without touching a file. It
// refuses one that conflicts.
func planMerge(ctx context.Context, dir, head string, work *taskwork.Work) (*mergePlan, error) {
	failed := func(err error) (*mergePlan, error) {
		return nil, refuseLanding("Kontor could not work out what merging %s would change, so it did not start: %s", work.Branch, err)
	}
	plan := &mergePlan{}
	from, to := head, work.HeadSHA
	out, err := landingGit(ctx, dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", head, work.HeadSHA)
	result := nulFields(out)
	var exit *exec.ExitError
	errors.As(err, &exit)
	switch {
	case err == nil && len(result) == 1:
		plan.tree, to = result[0], result[0]
	// An error can end with 1 as well, but then there is no tree.
	case exit != nil && exit.ExitCode() == 1 && len(result) > 0:
		refusal := conflictRefusal(work, slices.Compact(result[1:]))
		refusal.Message += " Kontor did not start the merge."
		return nil, refusal
	// A usage error: git before 2.38. What the branch changes is close enough.
	case exit != nil && exit.ExitCode() == 129:
		if from, err = landingGit(ctx, dir, "merge-base", head, work.HeadSHA); err != nil {
			return failed(err)
		}
	default:
		return failed(fmt.Errorf("git merge-tree: %w", err))
	}

	out, err = landingGit(ctx, dir, "diff-tree", "-r", "-z", "--name-status", "--no-renames", "--ignore-submodules=none", from, to)
	if err != nil {
		return failed(err)
	}
	fields := nulFields(out)
	for i := 0; i+1 < len(fields); i += 2 {
		path := fields[i+1]
		plan.changed = append(plan.changed, path)
		switch fields[i] {
		case "A":
			plan.added = append(plan.added, path)
		case "D":
			plan.removed = append(plan.removed, path)
		}
	}
	return plan, nil
}

// check refuses the merge if it would destroy something in dir that git does
// not protect.
func (p *mergePlan) check(ctx context.Context, dir string) error {
	inTheWay, err := filesInTheWay(ctx, dir, p.added)
	if err != nil {
		return refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	if len(inTheWay) > 0 {
		return &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Files: inTheWay, Message: fmt.Sprintf(
			"The merge would replace %d file(s) or folder(s) in %s that git does not track. Move them elsewhere first.", len(inTheWay), dir)}
	}
	hidden, err := hiddenFiles(ctx, dir)
	if err != nil {
		return refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	// Refusing to overwrite such a file, git resets it all the same.
	hidden = slices.DeleteFunc(hidden, func(path string) bool { return !slices.Contains(p.changed, path) })
	if len(hidden) > 0 {
		return &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Files: hidden, Message: fmt.Sprintf(
			"Git is told to ignore changes to %d file(s) in %s that this merge changes, so your edits there would be lost. Run git update-index --no-assume-unchanged and git update-index --no-skip-worktree on them first.", len(hidden), dir)}
	}
	return nil
}

// filesInTheWay lists what git does not track in dir, ignored or not, at one of
// paths or where a path needs a folder. A merge overwrites ignored files without
// a word.
func filesInTheWay(ctx context.Context, dir string, paths []string) ([]string, error) {
	seen := map[string]bool{}
	for _, path := range paths {
		for i := 1; i <= len(path); i++ {
			if i < len(path) && path[i] != '/' {
				continue
			}
			info, err := os.Lstat(filepath.Join(dir, path[:i]))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if err != nil {
				return nil, err
			}
			if i == len(path) || !info.IsDir() {
				seen[path[:i]] = true
				break
			}
		}
	}
	var files []string
	for chunk := range slices.Chunk(slices.Sorted(maps.Keys(seen)), 500) {
		args := []string{"ls-files", "-z", "--others", "--directory", "--no-empty-directory", "--"}
		for _, path := range chunk {
			// icase: on a Mac, "Build" is in the way of "build".
			args = append(args, ":(top,literal,icase)"+path)
		}
		out, err := landingGit(ctx, dir, args...)
		if err != nil {
			return nil, err
		}
		files = append(files, nulFields(out)...)
	}
	return files, nil
}

// checkoutState returns the commit dir is on and what git status says per file.
func checkoutState(ctx context.Context, dir string) (head string, files map[string]string, err error) {
	if head, err = landingGit(ctx, dir, "rev-parse", "--verify", "HEAD"); err != nil {
		return "", nil, err
	}
	out, err := landingGit(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames", "--ignore-submodules=none")
	if err != nil {
		return "", nil, err
	}
	files = map[string]string{}
	for _, entry := range nulFields(out) {
		if len(entry) > 3 {
			files[entry[3:]] = entry[:2]
		}
	}
	return head, files, nil
}

// isMerged reports whether the commit is part of what dir has checked out.
func isMerged(ctx context.Context, dir, sha string) bool {
	_, err := landingGit(ctx, dir, "merge-base", "--is-ancestor", sha, "HEAD")
	return err == nil
}
