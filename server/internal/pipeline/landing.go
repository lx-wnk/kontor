package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/checkpoint"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// LandingResult is a Landing plus what could not be cleaned up, as sentences.
type LandingResult struct {
	taskwork.Landing
	Kept []string
}

// RemoteError is a failed push or `gh` call, with what the program said.
type RemoteError struct{ Message string }

func (e *RemoteError) Error() string { return e.Message }

// hookTimeout bounds a git command that runs the user's own hooks and signing.
var hookTimeout = 10 * time.Minute // a variable for tests

// landingLock serialises merge, pull request and discard over all tasks: they
// share the project folder and its refs.
var landingLock sync.Mutex

// MergeTask merges the task's branch into its target in the project folder.
func (o *PipelineOrchestrator) MergeTask(ctx context.Context, taskID, expectedHead string) (*LandingResult, error) {
	var result *LandingResult
	err := o.land(ctx, taskID, "merge_task", expectedHead,
		func(b taskwork.Blockers) *taskwork.Refusal { return b.Merge },
		func(ctx context.Context, task *ent.Task, work *taskwork.Work) (map[string]any, error) {
			l := taskwork.Landing{Kind: taskwork.KindMerged, Branch: work.Branch, Target: work.Target,
				BaseSHA: work.BaseSHA, HeadSHA: work.HeadSHA, At: time.Now().UTC()}
			if err := checkRecordable(l); err != nil {
				return nil, err
			}
			merge, onto, err := mergeBranch(ctx, task.Cwd, work)
			if err != nil {
				return nil, err
			}
			l.MergeSHA = merge
			// Merged before this click, the branch is its own merge base, and the task would seem to have changed nothing.
			if l.BaseSHA == l.HeadSHA && onto != "" {
				if l.BaseSHA, err = landingGit(ctx, task.Cwd, "merge-base", onto, l.HeadSHA); err != nil {
					return nil, refuseLanding("%s is merged into %s, but Kontor could not read what it changed. The worktree and the branch are still there. Try again: %s", l.Branch, l.Target, err)
				}
			}
			if err := o.recordLanding(ctx, task.ID, l); err != nil {
				return nil, refuseLanding("%s is merged into %s, but Kontor could not record it. The worktree and the branch are still there. Try again: %s", l.Branch, l.Target, err)
			}
			result = &LandingResult{Landing: l, Kept: o.removeWork(ctx, task, work, false)}
			return map[string]any{"branch": l.Branch, "target": l.Target, "head": l.HeadSHA, "merge": l.MergeSHA, "kept": result.Kept}, nil
		})
	return result, err
}

// OpenPullRequest pushes the task's branch and opens a draft pull request, or
// updates the open one.
func (o *PipelineOrchestrator) OpenPullRequest(ctx context.Context, taskID, expectedHead string) error {
	return o.land(ctx, taskID, "open_pull_request", expectedHead,
		func(b taskwork.Blockers) *taskwork.Refusal { return b.PullRequest },
		func(ctx context.Context, task *ent.Task, work *taskwork.Work) (map[string]any, error) {
			number, url, err := o.publish(ctx, task, work)
			if err != nil {
				return nil, err
			}
			task, err = o.updateMetadataKeys(ctx, task.ID, map[string]any{"pr_number": number, "pr_url": url}, "pr_error")
			if err != nil {
				return nil, refuseLanding("The pull request %s is open, but Kontor could not record it: %s", url, err)
			}
			// Without force: git then refuses a worktree that holds a repository of its own.
			o.cleanupTerminalWorktree(ctx, task)
			return map[string]any{"branch": work.Branch, "head": work.HeadSHA, "url": url}, nil
		})
}

// DiscardTask removes the task's worktree and branch after saving a recovery copy.
func (o *PipelineOrchestrator) DiscardTask(ctx context.Context, taskID, expectedHead, expectedRevision string) (*LandingResult, error) {
	var result *LandingResult
	err := o.land(ctx, taskID, "discard_task", expectedHead,
		func(b taskwork.Blockers) *taskwork.Refusal { return b.Discard },
		func(ctx context.Context, task *ent.Task, work *taskwork.Work) (map[string]any, error) {
			if work.Revision != expectedRevision {
				return nil, staleWork()
			}
			at := time.Now().UTC()
			l := taskwork.Landing{Kind: taskwork.KindDiscarded, Branch: work.Branch, Target: work.Target,
				BaseSHA: work.BaseSHA, HeadSHA: work.HeadSHA, At: at,
				RecoveryRef: fmt.Sprintf("refs/kontor/discarded/%s-%d", task.Slug, at.Unix())}
			if err := checkRecordable(l); err != nil {
				return nil, err
			}
			if err := saveWork(ctx, task, work, l.RecoveryRef); err != nil {
				return nil, err
			}
			if err := o.recordLanding(ctx, task.ID, l); err != nil {
				return nil, refuseLanding("Nothing was discarded, because Kontor could not record it: %s", err)
			}
			result = &LandingResult{Landing: l, Kept: o.removeWork(ctx, task, work, true)}
			return map[string]any{"branch": l.Branch, "head": l.HeadSHA, "recoveryRef": l.RecoveryRef, "kept": result.Kept}, nil
		})
	return result, err
}

// land runs one action under the locks. It reads the task and its work again
// there, because the caller's view may be minutes old; expectedHead is only
// compared. A client that goes away does not stop it halfway.
func (o *PipelineOrchestrator) land(ctx context.Context, taskID, action, expectedHead string,
	blocker func(taskwork.Blockers) *taskwork.Refusal,
	do func(context.Context, *ent.Task, *taskwork.Work) (map[string]any, error),
) error {
	ctx = context.WithoutCancel(ctx)
	landingLock.Lock()
	defer landingLock.Unlock()
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()

	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	details, err := o.checkAndDo(ctx, task, expectedHead, blocker, do)
	if err != nil {
		details = map[string]any{"error": err.Error()}
		var refusal *taskwork.Refusal
		if errors.As(err, &refusal) {
			details["code"] = refusal.Code
		}
	}
	_ = o.opts.AuditRepo.RecordTaskAudit(ctx, taskID, nil, action, "task:"+taskID, details)
	return err
}

func (o *PipelineOrchestrator) checkAndDo(ctx context.Context, task *ent.Task, expectedHead string,
	blocker func(taskwork.Blockers) *taskwork.Refusal,
	do func(context.Context, *ent.Task, *taskwork.Work) (map[string]any, error),
) (map[string]any, error) {
	busy, err := o.hasWriter(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	others, err := o.opts.TaskRepo.CountActiveBySourceBranch(ctx, worktree.CreateBranch(task.SourceBranch, task.Slug), task.ID)
	if err != nil {
		return nil, err
	}
	if dir := strOrEmpty(task.WorktreePath); dir != "" && !busy {
		removeOldSettings(ctx, dir)
	}
	work, err := taskwork.Resolve(ctx, task)
	if err != nil && !errors.Is(err, taskwork.ErrNoWork) {
		return nil, refuseLanding("Kontor could not read this task's work: %s", err)
	}
	if refusal := blocker(taskwork.Check(ctx, task, work, busy, others)); refusal != nil {
		return nil, refusal
	}
	if work.HeadSHA != expectedHead {
		return nil, staleWork()
	}
	if work.HasWorktree {
		hidden, err := taskwork.HiddenFiles(ctx, work.Dir)
		if err != nil {
			return nil, refuseLanding("Kontor could not read this task's work: %s", err)
		}
		if len(hidden) > 0 {
			refusal := refuseLanding("Git is told to ignore changes to %d file(s) in the worktree, so they would be lost unseen. Run git update-index --no-assume-unchanged and git update-index --no-skip-worktree on them in %s first.", len(hidden), work.Dir)
			refusal.Files = hidden
			return nil, refusal
		}
	}
	return do(ctx, task, work)
}

// hasWriter reports whether an agent or the final push may still write to the
// task's work. It asks for the process too: a cancelled run is ended in the
// database before its agent is stopped.
func (o *PipelineOrchestrator) hasWriter(ctx context.Context, taskID string) (bool, error) {
	if _, pushing := o.finalizationInFlight.Load(taskID); pushing {
		return true, nil
	}
	runs, err := o.stageRuns.ListForTask(ctx, taskID)
	if err != nil {
		return false, fmt.Errorf("list stage runs: %w", err)
	}
	for _, run := range runs {
		if run.Status == "pending" || run.Status == "running" || ownsProcess(run) {
			return true, nil
		}
	}
	return false, nil
}

// saveWork stores the complete state of work under ref. On any error nothing
// may be removed.
func saveWork(ctx context.Context, task *ent.Task, work *taskwork.Work, ref string) error {
	failed := func(err error) error {
		return refuseLanding("Nothing was discarded, because Kontor could not save a recovery copy: %s", err)
	}
	commit, tree := work.HeadSHA, ""
	if work.HasWorktree {
		var err error
		tree, err = checkpoint.WorkTree(ctx, work.Dir, nil)
		if err != nil {
			return failed(err)
		}
		nested, err := newGitlinks(ctx, work.Dir, work.HeadSHA, tree)
		if err != nil {
			return failed(err)
		}
		if len(nested) > 0 {
			return &taskwork.Refusal{Code: taskwork.CodeNestedRepo, Files: nested, Message: fmt.Sprintf(
				"The worktree contains another git repository in %s. Its files can't be saved in the recovery copy, so move it elsewhere first.", strings.Join(nested, ", "))}
		}
		headTree, err := landingGit(ctx, work.Dir, "rev-parse", "--verify", work.HeadSHA+"^{tree}")
		if err != nil {
			return failed(err)
		}
		if tree != headTree {
			// An identity of its own: the user may have none configured.
			commit, err = landingGit(ctx, work.Dir, "-c", "user.name=Kontor", "-c", "user.email=kontor@localhost",
				"commit-tree", tree, "-p", work.HeadSHA, "-m", "Uncommitted changes of "+task.Slug+" when it was discarded")
			if err != nil {
				return failed(err)
			}
		}
	}
	// Writing a large tree takes a while; what is written or committed meanwhile is not in it.
	if work.HasWorktree {
		if again, err := checkpoint.WorkTree(ctx, work.Dir, nil); err != nil {
			return failed(err)
		} else if again != tree {
			return staleWork()
		}
	}
	if head, err := landingGit(ctx, task.Cwd, "rev-parse", "--verify", "refs/heads/"+work.Branch); err != nil {
		return failed(err)
	} else if head != work.HeadSHA {
		return staleWork()
	}
	// The empty old value makes git refuse to replace an existing ref.
	if _, err := landingGit(ctx, task.Cwd, "update-ref", ref, commit, ""); err != nil {
		return failed(err)
	}
	return nil
}

// newGitlinks lists the pointers to other repositories in tree that head does
// not have in the same form.
func newGitlinks(ctx context.Context, dir, head, tree string) ([]string, error) {
	out, err := landingGit(ctx, dir, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", head, tree)
	if err != nil {
		return nil, err
	}
	// Two fields per change: ":<old mode> <new mode> <old sha> <new sha> <status>", then the path.
	var paths []string
	fields := nulFields(out)
	for i := 0; i+1 < len(fields); i += 2 {
		if modes := strings.Fields(fields[i]); len(modes) > 1 && modes[1] == "160000" {
			paths = append(paths, fields[i+1])
		}
	}
	return paths, nil
}

// removeWork removes the task's worktree and, if Kontor created it, the branch.
// It returns a sentence for what is still there.
func (o *PipelineOrchestrator) removeWork(ctx context.Context, task *ent.Task, work *taskwork.Work, force bool) []string {
	defer o.lockWorktree(task.ID)()
	// The cleanup of the finished run may just have removed the worktree.
	if fresh, err := o.opts.TaskRepo.GetByID(ctx, task.ID); err == nil {
		task = fresh
	}
	// A follow-up can come in between: the end of a run drops the task's mutex, which land may still hold.
	if !IsTerminalStage(task.CurrentStage) {
		return []string{fmt.Sprintf("The branch %s and its worktree are still there, because the task was reopened.", work.Branch)}
	}
	// Also when the folder is gone: git still counts the branch as checked out there.
	if task.WorktreePath != nil && *task.WorktreePath != "" {
		if o.opts.CheckpointerStopFn != nil {
			o.opts.CheckpointerStopFn(task.ID)
		}
		if err := o.opts.RemoveWorktreeFn(ctx, task, force); err != nil {
			still := fmt.Sprintf("The worktree %s and the branch %s are still there", *task.WorktreePath, work.Branch)
			// The checks let installed packages pass, but git and Kontor keep a folder that holds them.
			if state, stateErr := checkoutState(ctx, *task.WorktreePath); !force && stateErr == nil && len(state.files) > 0 {
				names := slices.Sorted(maps.Keys(state.files))
				return []string{fmt.Sprintf("%s, because it has files that are not in git: %s", still, nameList(names))}
			}
			return []string{fmt.Sprintf("%s: %s", still, err)}
		}
	}
	if !work.CreatedByKontor {
		return nil
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	if out, err := gitRunner.Combined(ctx, task.Cwd, "branch", flag, "--", work.Branch); err != nil {
		return []string{fmt.Sprintf("The branch %s is still there: %s", work.Branch, gitSaid(out))}
	}
	return nil
}

// checkRecordable makes sure the record will be read back: one that LandingOf
// rejects would hide a finished merge or discard.
func checkRecordable(l taskwork.Landing) error {
	if taskwork.LandingOf(&ent.Task{Metadata: map[string]any{taskwork.LandingKey: l}}) == nil {
		return refuseLanding("Kontor can't record this for the branch %s. Nothing was changed.", l.Branch)
	}
	return nil
}

func (o *PipelineOrchestrator) recordLanding(ctx context.Context, taskID string, l taskwork.Landing) error {
	_, err := o.updateMetadataKeys(ctx, taskID, map[string]any{taskwork.LandingKey: l}, "pr_error")
	return err
}

// updateMetadataKeys changes single keys of the stored metadata, read fresh.
func (o *PipelineOrchestrator) updateMetadataKeys(ctx context.Context, taskID string, set map[string]any, remove ...string) (*ent.Task, error) {
	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	metadata := make(map[string]any, len(task.Metadata)+len(set))
	maps.Copy(metadata, task.Metadata)
	maps.Copy(metadata, set)
	for _, key := range remove {
		delete(metadata, key)
	}
	return o.opts.TaskRepo.Update(ctx, taskID, repo.UpdateTaskInput{Metadata: metadata})
}

func refuseLanding(format string, args ...any) *taskwork.Refusal {
	return &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: fmt.Sprintf(format, args...)}
}

func staleWork() *taskwork.Refusal {
	return &taskwork.Refusal{Code: taskwork.CodeStale, Message: "The work changed since you looked at it. Reload and check it again."}
}

// landingGit runs a git query in dir. The error carries what git said.
func landingGit(ctx context.Context, dir string, args ...string) (string, error) {
	return gitOutput(gitRunner.Output(ctx, dir, args...))
}

func gitOutput(out string, err error) (string, error) {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%s: %w", gitSaid(string(exit.Stderr)), err)
	}
	return strings.TrimSuffix(out, "\n"), err
}

// gitWithHooks runs a git command that may start the user's hooks and signing,
// and returns everything it printed.
func gitWithHooks(ctx context.Context, dir string, args ...string) (string, error) {
	return gitDetached(ctx, hookTimeout, dir, args...)
}

// gitDetached runs git without Kontor's terminal and returns everything it printed.
func gitDetached(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// #nosec G204 -- fixed subcommands plus a branch as a full refs/heads/ name; no shell.
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// A session of its own: a passphrase prompt fails at once instead of waiting on
	// Kontor's terminal, and the timeout reaches the hook as well as git. SIGTERM
	// lets git remove its lock files.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		out = fmt.Appendf(out, "\nKontor stopped git after %s.", timeout)
	}
	return string(out), err
}

// gitSaid returns the end of a program's output, where the error is.
func gitSaid(out string) string {
	const maxRunes = 2000
	runes := []rune(strings.TrimSpace(sanitize.ForStorage(out)))
	if len(runes) > maxRunes {
		return "…" + string(runes[len(runes)-maxRunes:])
	}
	return string(runes)
}

// nameList names the first files in a sentence.
func nameList(files []string) string {
	list := strings.Join(files[:min(len(files), 5)], ", ")
	if len(files) > 5 {
		list += ", …"
	}
	return list
}

func nulFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == 0 })
}
