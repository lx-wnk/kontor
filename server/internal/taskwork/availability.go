package taskwork

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// kindJob mirrors pipeline.TaskKindJob; pipeline imports this package.
const kindJob = "job"

// Refusal codes.
const (
	CodeBusy          = "busy"
	CodeStale         = "stale"
	CodeDirtyWorktree = "dirty_worktree"
	CodeDirtyCheckout = "dirty_checkout"
	CodeWrongBranch   = "wrong_branch"
	CodeConflict      = "conflict"
	CodeNestedRepo    = "nested_repo"
	CodeUnavailable   = "unavailable"
)

// Refusal is why an action on a task's work was not done. It is the body of the
// 409 answer as it is.
type Refusal struct {
	Code    string   `json:"code"`
	Message string   `json:"error"`
	Files   []string `json:"files,omitempty"`
}

func (r *Refusal) Error() string { return r.Message }

type Action struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason"`
}

type Actions struct {
	FollowUp    Action `json:"followUp"`
	Merge       Action `json:"merge"`
	PullRequest Action `json:"pullRequest"`
	Discard     Action `json:"discard"`
}

// Blockers holds what stands in the way of each action; nil means it is possible.
type Blockers struct {
	FollowUp, Merge, PullRequest, Discard *Refusal
}

// Availability says which actions are possible on t's work and why not. w is nil
// when Resolve returned ErrNoWork. busy means an agent runs or is about to, or
// the final push is under way. other is what BranchUser returned.
func Availability(ctx context.Context, t *ent.Task, w *Work, busy bool, other *ent.Task) Actions {
	action := func(r *Refusal) Action {
		if r == nil {
			return Action{Enabled: true}
		}
		return Action{Reason: r.Message}
	}
	b := Check(ctx, t, w, busy, other)
	return Actions{FollowUp: action(b.FollowUp), Merge: action(b.Merge), PullRequest: action(b.PullRequest), Discard: action(b.Discard)}
}

// Check is Availability with the refusals themselves, for the writes. It is the
// only place for these rules.
func Check(ctx context.Context, t *ent.Task, w *Work, busy bool, other *ent.Task) Blockers {
	landing := LandingOf(t)
	switch {
	case t.Kind == kindJob:
		return blockAll(unavailable("This was a single agent run without a branch of its own."))
	case landing != nil && landing.Kind == KindDiscarded:
		return blockAll(unavailable("%s", discardedReason(ctx, t, landing)))
	case busy:
		return blockAll(&Refusal{Code: CodeBusy, Message: "An agent is working on this task or about to start. Stop it or wait until it has finished."})
	}

	b := Blockers{FollowUp: followUpBlocker(t)}
	if b.FollowUp == nil && other != nil {
		b.FollowUp = branchTaken(t, other)
	}
	var rest *Refusal
	switch {
	case landing != nil:
		rest = unavailable("This work was already merged into %s.", landing.Target)
	case t.CurrentStage != "done" && t.CurrentStage != "cancelled":
		rest = unavailable("This task has not finished yet.")
	case (w == nil || !w.HasWorktree) && worktreeFolderLeft(t):
		// Its files are not in what Kontor shows, and nobody may take them for saved.
		rest = unavailable("%s is still there, but it is no longer a git worktree. Save what you need from it, then move or delete it.", *t.WorktreePath)
	case w == nil:
		rest = unavailable("This task has no branch of its own.")
		if branch := OwnBranch(t); branch != "" {
			rest = unavailable("The branch %s does not exist.", branch)
		}
	default:
		rest = branchBlocker(t, w)
	}
	if rest != nil {
		b.Merge, b.PullRequest, b.Discard = rest, rest, rest
		return b
	}

	b.Discard = discardBlocker(ctx, t, w)
	if t.CurrentStage == "cancelled" {
		b.Merge = unavailable("This task was cancelled.")
		b.PullRequest = b.Merge
		return b
	}
	if other != nil {
		// A task that only waits for the branch has neither a checkout nor a
		// worktree. In the middle of a rebase git names no branch for the worktree.
		at, refusal := checkedOutElsewhere(ctx, t, w)
		if refusal == nil && (at != "" || !w.HasWorktree && other.WorktreePath != nil) {
			refusal = branchTaken(t, other)
		}
		if refusal != nil {
			b.Merge, b.PullRequest = refusal, refusal
			return b
		}
	}
	state := stateBlocker(ctx, w)
	b.Merge = mergeBlocker(ctx, t, w, state)
	b.PullRequest = pullRequestBlocker(ctx, t, w, state)
	return b
}

// BranchUser returns another active task that uses t's branch in the same
// repository, or nil.
func BranchUser(ctx context.Context, tasks repo.TaskRepo, t *ent.Task) (*ent.Task, error) {
	others, err := tasks.ListActiveBySourceBranch(ctx, worktree.CreateBranch(t.SourceBranch, t.Slug), t.ID)
	if err != nil {
		return nil, err
	}
	for _, other := range others {
		if other.Cwd == t.Cwd {
			return other, nil
		}
		own, ownErr := git(ctx, t.Cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
		theirs, err := git(ctx, other.Cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if ownErr == nil && err == nil && own == theirs {
			return other, nil
		}
	}
	return nil, nil
}

func branchTaken(t, other *ent.Task) *Refusal {
	return unavailable("The task %q uses the branch %s too. Wait until it has finished, or cancel it.", other.Title, worktree.CreateBranch(t.SourceBranch, t.Slug))
}

// checkedOutElsewhere returns the folder that has w's branch checked out when t
// has no worktree. With one it is "": git allows a branch in one place only.
func checkedOutElsewhere(ctx context.Context, t *ent.Task, w *Work) (string, *Refusal) {
	if w.HasWorktree {
		return "", nil
	}
	at, err := worktree.BranchCheckedOutAt(ctx, t.Cwd, w.Branch)
	if err != nil {
		return "", checkFailed(err)
	}
	// Git goes on listing a worktree whose folder was deleted by hand.
	if _, err := os.Stat(at); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return at, nil
}

// worktreeFolderLeft reports whether something is at the worktree's path. A
// failing look at it counts as yes: it does not show that the folder is gone.
func worktreeFolderLeft(t *ent.Task) bool {
	if t.WorktreePath == nil || *t.WorktreePath == "" {
		return false
	}
	_, err := os.Lstat(*t.WorktreePath)
	return !errors.Is(err, os.ErrNotExist)
}

func followUpBlocker(t *ent.Task) *Refusal {
	switch t.CurrentStage {
	case "done", "implementation", "self_review", "finalization":
		return nil
	case "cancelled":
		return unavailable("This task was cancelled. Create a new task to go on.")
	default:
		return unavailable("Changes can be requested once an agent has worked on this task.")
	}
}

func branchBlocker(t *ent.Task, w *Work) *Refusal {
	want := worktree.CreateBranch(t.SourceBranch, t.Slug)
	switch w.Branch {
	case want:
		return nil
	case "":
		return &Refusal{Code: CodeWrongBranch, Message: fmt.Sprintf("The worktree is not on a branch. Check out %s in %s first.", want, w.Dir)}
	default:
		return &Refusal{Code: CodeWrongBranch, Message: fmt.Sprintf("The worktree is on %s, not on the task's branch %s. Check out %s in %s first.", w.Branch, want, want, w.Dir)}
	}
}

// stateBlocker says what keeps the work itself from leaving the worktree.
func stateBlocker(ctx context.Context, w *Work) *Refusal {
	if w.DirtyCount > 0 {
		return &Refusal{Code: CodeDirtyWorktree, Files: w.Dirty,
			Message: fmt.Sprintf("The worktree has %s. Commit or remove them first.", plural(w.DirtyCount, "uncommitted file"))}
	}
	pointers, err := undeclaredPointers(ctx, w)
	if err != nil {
		return checkFailed(err)
	}
	if len(pointers) > 0 {
		return &Refusal{Code: CodeNestedRepo, Files: pointers,
			Message: fmt.Sprintf("The commits point to another git repository in %s, which only this worktree has. Take it out of the branch or add it as a submodule first.", strings.Join(pointers, ", "))}
	}
	return nil
}

func mergeBlocker(ctx context.Context, t *ent.Task, w *Work, state *Refusal) *Refusal {
	if hasPullRequest(t) {
		return unavailable("This task has a pull request. Merge it on GitHub.")
	}
	if state != nil {
		return state
	}
	if w.Target == "" {
		return unavailable("Kontor does not know which branch this work should go into. To name it, run git config %s <branch> in %s.", ShellWord("branch."+w.Branch+".gh-merge-base"), t.Cwd)
	}
	reason, err := w.NoBaseReason(ctx)
	if err != nil {
		return checkFailed(err)
	}
	if reason != "" {
		return unavailable("%s", reason)
	}

	operation, err := operationInProgress(ctx, t.Cwd)
	if err != nil {
		return checkFailed(err)
	}
	if operation != "" {
		return &Refusal{Code: CodeDirtyCheckout, Message: fmt.Sprintf("A %s is in progress in %s. Finish or abort it first.", operation, t.Cwd)}
	}
	branch, err := currentBranch(ctx, t.Cwd)
	if err != nil {
		return checkFailed(err)
	}
	if branch != w.Target {
		return &Refusal{Code: CodeWrongBranch, Message: fmt.Sprintf("Switch %s to %s first.", t.Cwd, w.Target)}
	}
	// Changes inside a submodule don't matter, because MergeTask runs git with
	// submodule.recurse=false. Otherwise git could throw them away.
	changed, err := changedPaths(ctx, t.Cwd, "--untracked-files=no", "--ignore-submodules=dirty")
	if err != nil {
		return checkFailed(err)
	}
	if len(changed) > 0 {
		return &Refusal{Code: CodeDirtyCheckout, Files: changed[:min(len(changed), maxDirtyPaths)],
			Message: fmt.Sprintf("%s has %s. Commit or stash them first.", t.Cwd, plural(len(changed), "uncommitted change"))}
	}
	return nil
}

func pullRequestBlocker(ctx context.Context, t *ent.Task, w *Work, state *Refusal) *Refusal {
	if state != nil {
		return state
	}
	origin, err := lookup(ctx, w.Dir, "config", "--get", "remote.origin.url")
	if err != nil {
		return checkFailed(err)
	}
	if origin == "" {
		return unavailable("This repository has no remote named origin.")
	}
	// Pushing the default branch would publish the work without a review.
	defaultBranch, err := lookup(ctx, w.Dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if err != nil {
		return checkFailed(err)
	}
	if defaultBranch == "refs/remotes/origin/"+w.Branch {
		return unavailable("%s is the default branch of origin. A pull request needs a branch of its own.", w.Branch)
	}
	if w.Target == "" {
		return unavailable("Kontor knows no other branch to open a pull request against. To ask origin for its default branch, run git fetch origin && git remote set-head origin --auto in %s.", t.Cwd)
	}
	if w.BaseSHA != "" && w.BaseSHA == w.HeadSHA {
		return unavailable("%s has no commits that %s does not have.", w.Branch, w.Target)
	}
	if hasPullRequest(t) {
		pushed, err := commitSHA(ctx, w.Dir, "refs/remotes/origin/"+w.Branch)
		if err != nil {
			return checkFailed(err)
		}
		if pushed == w.HeadSHA {
			return unavailable("The pull request already has the latest commit.")
		}
	}
	return nil
}

func discardBlocker(ctx context.Context, t *ent.Task, w *Work) *Refusal {
	if !w.HasWorktree {
		if !w.CreatedByKontor {
			return unavailable("There is nothing to remove: the worktree is gone, and %s was not created by Kontor.", w.Branch)
		}
		at, refusal := checkedOutElsewhere(ctx, t, w)
		if refusal != nil {
			return refusal
		}
		if at != "" {
			return &Refusal{Code: CodeWrongBranch, Message: fmt.Sprintf("%s is checked out in %s. Switch that folder to another branch first.", w.Branch, at)}
		}
		return nil
	}
	nested, err := nestedRepos(ctx, w.Dir)
	if err != nil {
		return checkFailed(err)
	}
	if len(nested) > 0 {
		return &Refusal{Code: CodeNestedRepo, Files: nested,
			Message: fmt.Sprintf("The worktree contains another git repository in %s. Its files can't be saved in the recovery copy, so move it elsewhere first.", strings.Join(nested, ", "))}
	}
	return nil
}

// operationInProgress names the merge, rebase or similar that is open in dir.
func operationInProgress(ctx context.Context, dir string) (string, error) {
	for _, op := range []struct{ file, name string }{
		{"MERGE_HEAD", "merge"},
		{"rebase-merge", "rebase"},
		{"rebase-apply", "rebase"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
	} {
		path, err := git(ctx, dir, "rev-parse", "--git-path", op.file)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if _, err := os.Stat(path); err == nil {
			return op.name, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", nil
}

func hasPullRequest(t *ent.Task) bool {
	return t.Metadata["pr_number"] != nil
}

func discardedReason(ctx context.Context, t *ent.Task, l *Landing) string {
	command := l.restoreCommand(ctx, t.Cwd)
	if command == "" {
		return "This work was discarded."
	}
	return "This work was discarded. To get it back, run: " + command
}

func blockAll(r *Refusal) Blockers {
	return Blockers{FollowUp: r, Merge: r, PullRequest: r, Discard: r}
}

func unavailable(format string, args ...any) *Refusal {
	return &Refusal{Code: CodeUnavailable, Message: fmt.Sprintf(format, args...)}
}

func checkFailed(err error) *Refusal {
	return unavailable("Kontor could not check this: %s", err)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
