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
	"strings"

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
	before, err := checkoutState(ctx, top)
	if err != nil {
		return "", refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	plan, err := planMerge(ctx, top, before.head, work)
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

	return "", undoMerge(ctx, dir, top, work, plan, before, gitSaid(out))
}

// undoMerge ends the merge git left open in top after a failure, unless that
// would take away more than the merge. It returns the refusal, which says "as
// before" only if that was compared. said is git's output.
func undoMerge(ctx context.Context, dir, top string, work *taskwork.Work, plan *mergePlan, before *checkout, said string) error {
	unmerged, _ := landingGit(ctx, top, "diff", "--name-only", "--diff-filter=U", "-z")
	conflicts := nulFields(unmerged)
	left, err := checkoutState(ctx, top)
	var others []string
	if err == nil {
		others, err = plan.others(ctx, top, before.head)
	}
	// Only our own merge: the user may have started one in the meantime.
	if err == nil && left.mergeHead == work.HeadSHA && left.head == before.head && len(others) == 0 {
		if out, abortErr := gitWithHooks(ctx, top, "merge", "--abort"); abortErr != nil {
			said += "\n" + gitSaid(out)
		}
		left, err = checkoutState(ctx, top)
	}
	var leftOver []string
	if err == nil {
		// git status does not list ignored files.
		leftOver, err = filesInTheWay(ctx, top, plan.added)
	}
	if err != nil {
		return &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Message: fmt.Sprintf(
			"The merge failed, and Kontor could not check %s afterwards: %s. Look at it with git status. Git said: %s", dir, err, said)}
	}

	if left.head == before.head && left.mergeHead == "" && maps.Equal(left.files, before.files) && len(leftOver) == 0 {
		if len(conflicts) > 0 {
			refusal := conflictRefusal(work, conflicts)
			refusal.Message += fmt.Sprintf(" The merge was undone, %s is as before.", dir)
			return refusal
		}
		return refuseLanding("Git did not merge %s into %s. %s is as before. Git said: %s", work.Branch, work.Target, dir, said)
	}

	refusal := &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Files: others}
	if len(others) == 0 {
		refusal.Files = leftOver
		for file, state := range left.files {
			if before.files[file] != state {
				refusal.Files = append(refusal.Files, file)
			}
		}
		slices.Sort(refusal.Files)
		refusal.Files = slices.Compact(refusal.Files)
	}
	refusal.Message = fmt.Sprintf("The merge failed, and %s is not as it was before. %s Git said: %s", dir, nextStep(left, work, len(others) > 0), said)
	return refusal
}

// nextStep says what a failed merge left in the project folder and how to end it.
func nextStep(left *checkout, work *taskwork.Work, others bool) string {
	command := ""
	switch {
	case left.mergeHead == work.HeadSHA:
		command = "git merge --abort"
	case left.mergeHead != "":
		return "Another merge is open there, so Kontor left it alone."
	// Stopped before git wrote MERGE_HEAD, the merge is staged but can't be aborted.
	case slices.ContainsFunc(slices.Collect(maps.Values(left.files)), func(state string) bool { return state[0] != ' ' && state[0] != '?' }):
		command = "git reset --merge"
	default:
		return "The merge itself is undone. Look at the rest with git status."
	}
	if others {
		return fmt.Sprintf("Kontor did not undo it, because that would also undo changes that are not part of it. Copy these files elsewhere, then run %s there.", command)
	}
	return fmt.Sprintf("To undo it, run %s there.", command)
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

// others lists what undoing the merge would destroy although the merge did not
// make it: a hook can take minutes, and the user may go on working in dir.
func (p *mergePlan) others(ctx context.Context, dir, head string) ([]string, error) {
	// Git would put the old file over an ignored one.
	files, err := filesInTheWay(ctx, dir, p.removed)
	if err != nil {
		return nil, err
	}
	if p.tree == "" {
		// shortcut: with git before 2.38, a staged edit of a file the merge changes goes unnoticed.
		staged, err := landingGit(ctx, dir, "diff-index", "--cached", "--name-only", "-z", "--no-renames",
			"--ita-visible-in-index", "--ignore-submodules=none", head)
		if err != nil {
			return nil, err
		}
		for _, path := range nulFields(staged) {
			if !slices.Contains(p.changed, path) {
				files = append(files, path)
			}
		}
		return files, nil
	}
	// The index has to be exactly the predicted result.
	index, err := landingGit(ctx, dir, "ls-files", "--stage", "-z", "--full-name")
	if err != nil {
		return nil, err
	}
	tree, err := landingGit(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", "--format=%(objectmode) %(objectname) 0%x09%(path)", p.tree)
	if err != nil {
		return nil, err
	}
	differs := map[string]string{}
	for _, entry := range nulFields(tree) {
		meta, path, _ := strings.Cut(entry, "\t")
		differs[path] = meta
	}
	for _, entry := range nulFields(index) {
		meta, path, _ := strings.Cut(entry, "\t")
		if differs[path] == meta {
			delete(differs, path)
		} else {
			differs[path] = ""
		}
	}
	return append(files, slices.Sorted(maps.Keys(differs))...), nil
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

// checkout is what a failed merge must leave as it was.
type checkout struct {
	head      string
	mergeHead string            // the merge that is open, or ""
	files     map[string]string // what git status says per file
}

func checkoutState(ctx context.Context, dir string) (*checkout, error) {
	head, err := landingGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, err
	}
	out, err := landingGit(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	c := &checkout{head: head, files: map[string]string{}}
	c.mergeHead, _ = landingGit(ctx, dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	for _, entry := range nulFields(out) {
		if len(entry) > 3 {
			c.files[entry[3:]] = entry[:2]
		}
	}
	return c, nil
}

// isMerged reports whether the commit is part of what dir has checked out.
func isMerged(ctx context.Context, dir, sha string) bool {
	_, err := landingGit(ctx, dir, "merge-base", "--is-ancestor", sha, "HEAD")
	return err == nil
}
