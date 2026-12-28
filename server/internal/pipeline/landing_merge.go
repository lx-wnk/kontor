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

// notInSubmodules keeps git out of the submodules of the project folder: with the
// user's submodule.recurse, undoing a merge throws away the edits in them.
const notInSubmodules = "submodule.recurse=false"

// mergeBranch merges work's branch into its target, which has to be checked out
// in dir. It returns the merge commit and the one the target was on before, both
// "" when the target already had the work without a merge commit. What can be
// known beforehand is refused before dir is touched. After a failure it puts dir
// back or says that it could not.
func mergeBranch(ctx context.Context, dir string, work *taskwork.Work) (merge, onto string, err error) {
	// The branch, never HEAD: the user may switch dir to another one at any time.
	target := "refs/heads/" + work.Target
	notChecked := func(err error) *taskwork.Refusal {
		return refuseLanding("Kontor could not check whether %s is merged into %s, so it recorded and removed nothing. Try again: %s", work.Branch, work.Target, err)
	}
	merged, err := isMerged(ctx, dir, work.HeadSHA, target)
	if err != nil {
		return "", "", notChecked(err)
	}
	if !merged {
		if err := runMerge(ctx, dir, target, work, notChecked); err != nil {
			return "", "", err
		}
	}
	if merge, onto, err = mergeOf(ctx, dir, work.HeadSHA, target); err != nil {
		return "", "", notChecked(err)
	}
	return merge, onto, nil
}

func runMerge(ctx context.Context, dir, target string, work *taskwork.Work, notChecked func(error) *taskwork.Refusal) error {
	// Git names paths from the top, and the task may live in a folder below it.
	top, err := landingGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	before, err := checkoutState(ctx, top)
	if err != nil {
		return refuseLanding("Kontor could not check %s: %s", dir, err)
	}
	plan, err := planMerge(ctx, top, before.head, work)
	if err != nil {
		return err
	}
	if err := plan.check(ctx, top); err != nil {
		return err
	}

	// Planning took a moment, and git merges into whatever is checked out.
	now, err := checkoutState(ctx, top)
	switch {
	case err != nil:
		return refuseLanding("Kontor could not check %s: %s", dir, err)
	case now.branch != target:
		return &taskwork.Refusal{Code: taskwork.CodeWrongBranch, Message: fmt.Sprintf("Switch %s to %s first.", dir, work.Target)}
	case now.head != before.head:
		return refuseLanding("%s got a new commit just now. Try again.", work.Target)
	}

	// The full ref, because a tag can have the branch's name; git would write that
	// into its own message.
	out, _ := gitWithHooks(ctx, top, "-c", notInSubmodules, "merge", "--no-ff", "--no-edit",
		"-m", fmt.Sprintf("Merge branch '%s' into %s", work.Branch, work.Target), "refs/heads/"+work.Branch)
	// Not the exit code: a hook can fail after the commit, and a --no-commit in
	// the user's config ends without one.
	merged, err := isMerged(ctx, dir, work.HeadSHA, target)
	if err != nil {
		return notChecked(err)
	}
	if merged {
		return nil
	}
	if elsewhere, err := isMerged(ctx, dir, work.HeadSHA, "HEAD"); err != nil {
		return notChecked(err)
	} else if elsewhere {
		return mergedElsewhere(ctx, dir, work)
	}
	return undoMerge(ctx, dir, top, work, plan, before, gitSaid(out))
}

// mergedElsewhere refuses to count a merge that went to another branch, because
// dir was switched while it ran.
func mergedElsewhere(ctx context.Context, dir string, work *taskwork.Work) *taskwork.Refusal {
	name := "a detached HEAD"
	if state, err := checkoutState(ctx, dir); err == nil && state.branch != "" {
		name = strings.TrimPrefix(state.branch, "refs/heads/")
	}
	message := fmt.Sprintf("%s was switched during the merge: %s has %s now, and %s does not. Kontor recorded and removed nothing.", dir, name, work.Branch, work.Target)
	merge, onto, _ := mergeOf(ctx, dir, work.HeadSHA, "HEAD")
	// Only while HEAD is at our merge, which the reflog tells from one the user made;
	// unlike --hard, --keep spares local changes.
	last, _ := landingGit(ctx, dir, "log", "--walk-reflogs", "-1", "--format=%H %gs", "HEAD")
	if merge != "" && strings.HasPrefix(last, fmt.Sprintf("%s merge refs/heads/%s:", merge, work.Branch)) {
		message += fmt.Sprintf(" This takes it back there: git -c %s reset --keep %s", notInSubmodules, onto)
	}
	return &taskwork.Refusal{Code: taskwork.CodeWrongBranch, Message: message}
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
	if err == nil && left.mergeHead == work.HeadSHA && left.head == before.head && left.branch == before.branch && len(others) == 0 {
		if out, abortErr := gitWithHooks(ctx, top, "-c", notInSubmodules, "merge", "--abort"); abortErr != nil {
			said += "\n" + gitSaid(out)
		}
		left, err = checkoutState(ctx, top)
	}
	var leftOver, edited []string
	if err == nil {
		// git status does not list ignored files.
		leftOver, err = filesInTheWay(ctx, top, plan.added)
	}
	isStaged := func(path string) bool { s := left.files[path]; return s != "" && s[0] != ' ' && s[0] != '?' }
	if err == nil {
		var out string
		out, err = landingGit(ctx, top, "diff", "--name-only", "-z", "--diff-filter=MT", "--ignore-submodules=all")
		edited = slices.DeleteFunc(nulFields(out), func(path string) bool { return !isStaged(path) })
	}
	if err != nil {
		return &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Message: fmt.Sprintf(
			"The merge failed, and Kontor could not check %s afterwards: %s. Look at it with git status. Git said: %s", dir, err, said)}
	}

	if left.head == before.head && left.branch == before.branch && left.mergeHead == "" && maps.Equal(left.files, before.files) && len(leftOver) == 0 {
		if len(conflicts) > 0 {
			refusal := conflictRefusal(work, conflicts)
			refusal.Message += fmt.Sprintf(" The merge was undone, %s is as before.", dir)
			return refusal
		}
		return refuseLanding("Git did not merge %s into %s. %s is as before. Git said: %s", work.Branch, work.Target, dir, said)
	}

	// Git stages all of the merge or nothing. If nothing, all that is staged is the user's.
	open := left.mergeHead != "" || slices.ContainsFunc(plan.changed, func(path string) bool { return isStaged(path) && !slices.Contains(others, path) })
	if !open {
		others, edited = nil, nil
	}
	refusal := &taskwork.Refusal{Code: taskwork.CodeDirtyCheckout, Files: slices.Concat(others, edited)}
	if len(refusal.Files) == 0 {
		refusal.Files = leftOver
		for file, state := range left.files {
			if before.files[file] != state {
				refusal.Files = append(refusal.Files, file)
			}
		}
	}
	slices.Sort(refusal.Files)
	refusal.Files = slices.Compact(refusal.Files)
	switched := ""
	if left.branch != before.branch {
		switched = "It was switched to another branch meanwhile. "
		if left.branch != "" {
			switched = fmt.Sprintf("It is on %s now. ", strings.TrimPrefix(left.branch, "refs/heads/"))
		}
	}
	refusal.Message = fmt.Sprintf("The merge failed, and %s is not as it was before. %s%s Git said: %s", top, switched, nextStep(left, work, open, len(others) > 0, edited), said)
	return refusal
}

// nextStep says how to end what a failed merge left open in the project folder.
// Undoing it would take others along, and git refuses to while edited differ
// from what is staged.
func nextStep(left *checkout, work *taskwork.Work, open, others bool, edited []string) string {
	command := "git -c " + notInSubmodules + " merge --abort"
	switch {
	case !open:
		return "No merge is open there. Look at the changes with git status."
	// Stopped before git wrote MERGE_HEAD, the merge is staged but can't be aborted.
	case left.mergeHead == "":
		command = "git -c " + notInSubmodules + " reset --merge"
	case left.mergeHead != work.HeadSHA:
		return "Another merge is open there, so Kontor left it alone."
	}
	switch {
	case len(edited) > 0:
		names := make([]string, len(edited))
		for i, path := range edited {
			names[i] = taskwork.ShellWord(path)
		}
		return fmt.Sprintf("Undoing it would also undo changes that are not part of it. Copy these files elsewhere, run git --literal-pathspecs -c %s restore -- %s, then %s there.", notInSubmodules, strings.Join(names, " "), command)
	case others:
		return fmt.Sprintf("Kontor did not undo it, because that would also undo changes that are not part of it. Copy these files elsewhere, then run %s there.", command)
	default:
		return fmt.Sprintf("To undo it, run %s there.", command)
	}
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
	// It merges the content of every file both sides changed.
	out, err := gitOutput(gitRunner.SlowOutput(ctx, dir, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", head, work.HeadSHA))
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
	hidden, err := taskwork.HiddenFiles(ctx, dir)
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
	seen, inClone := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		found := seen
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
				found[path[:i]] = true
				break
			}
			// ls-files says nothing about files in another repository.
			if _, err := os.Lstat(filepath.Join(dir, path[:i], ".git")); err == nil {
				found = inClone
			}
		}
	}
	files := slices.Sorted(maps.Keys(inClone))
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
	branch    string            // full ref name, or "" when detached
	mergeHead string            // the merge that is open, or ""
	files     map[string]string // what git status says per file
}

func checkoutState(ctx context.Context, dir string) (*checkout, error) {
	head, err := landingGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return nil, err
	}
	// Unlike symbolic-ref, this is no error when detached.
	branch, err := landingGit(ctx, dir, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, err
	}
	if branch == "HEAD" {
		branch = ""
	}
	out, err := landingGit(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	c := &checkout{head: head, branch: branch, files: map[string]string{}}
	c.mergeHead, _ = landingGit(ctx, dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	for _, entry := range nulFields(out) {
		if len(entry) > 3 {
			c.files[entry[3:]] = entry[:2]
		}
	}
	return c, nil
}

// isMerged reports whether rev contains the commit. That git could not tell is an
// error, not a no.
func isMerged(ctx context.Context, dir, sha, rev string) (bool, error) {
	_, err := landingGit(ctx, dir, "merge-base", "--is-ancestor", sha, rev)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// mergeOf finds the commit in rev that merged sha, and the one it was merged
// into. Both are "" after a fast-forward.
func mergeOf(ctx context.Context, dir, sha, rev string) (merge, onto string, err error) {
	out, err := landingGit(ctx, dir, "rev-list", "--merges", "--parents", sha+".."+rev)
	if err != nil {
		return "", "", err
	}
	for line := range strings.Lines(out) {
		if commits := strings.Fields(line); len(commits) == 3 && commits[2] == sha {
			return commits[0], commits[1], nil
		}
	}
	return "", "", nil
}
