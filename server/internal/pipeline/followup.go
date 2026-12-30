package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// Limits of a follow-up. The prompt becomes one command-line argument, and Linux
// ends at 128 KB per argument; the rest is for the stage prompt around it.
const (
	maxFollowUpMessageChars = 8000
	maxFollowUpComments     = 50
	maxCommentChars         = 2000
	maxQuoteChars           = 300
	maxFollowUpPromptBytes  = 60 << 10
	// What one run may be given, unread text included. The rest is for a line such
	// as the answer to a permission request behind the largest follow-up.
	maxPendingPromptBytes = maxFollowUpPromptBytes + 4<<10
)

// followUpFetchTimeout bounds the fetch before a follow-up.
var followUpFetchTimeout = 30 * time.Second

const followUpOpening = "The earlier run of this task has ended. What follows is a new request that builds on its work, not another try at the old one. Check with git first that the earlier work is in this folder and on the current branch; if it is not, say so in your result instead of starting over. Do what is asked here, commit it, and submit a new result."

// FollowUp reopens a task whose agent has finished or stopped: it goes back to
// implementation with prompt. A *taskwork.Refusal says why that is not possible.
func (o *PipelineOrchestrator) FollowUp(ctx context.Context, taskID, prompt string) (*ent.StageRun, error) {
	return o.followUp(ctx, taskID, prompt, nil)
}

// followUp is FollowUp. step is set when Kontor asks by itself, for the pull request.
func (o *PipelineOrchestrator) followUp(ctx context.Context, taskID, prompt string, step *prFollowStep) (*ent.StageRun, error) {
	ctx = context.WithoutCancel(ctx)
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()
	defer o.lockWorktree(taskID)()

	task, runs, err := o.reopenable(ctx, taskID, o.opts.TaskRepo, o.opts.StageRunRepo)
	if err != nil {
		return nil, err
	}
	if step != nil && !step.was.current(task) {
		return nil, &taskwork.Refusal{Code: taskwork.CodeBusy, Message: "The user went on with this task in the meantime."}
	}
	// Before the agent is stopped, too: after a refusal it should still wait for its answer.
	if err := o.refuseUnusableWorktree(ctx, task); err != nil {
		return nil, err
	}
	// An agent waiting for the user, or one that a cancelled run left dying.
	for _, run := range runs {
		o.stopRun(ctx, run)
	}
	if err := o.prepareFollowUpBranch(ctx, task, runs); err != nil {
		return nil, err
	}

	var created, replaced *ent.StageRun
	// One transaction: a tick between two writes would start a run without the
	// prompt, or cancel the new run of a task that still reads as done.
	err = repo.WithWriteTx(ctx, o.opts.Client, func(tx *ent.Tx) error {
		tasks, stageRuns := repo.NewTaskRepo(tx.Client()), repo.NewStageRunRepo(tx.Client())
		task, runs, err := o.reopenable(ctx, taskID, tasks, stageRuns)
		if err != nil {
			return err
		}
		if last := lastRunOf(runs, task.CurrentStage); last != nil && !terminalStageRunStatuses[last.Status] {
			now := time.Now()
			if _, err := stageRuns.Update(ctx, last.ID, repo.UpdateStageRunInput{Status: strPtr("failed"), EndedAt: &now}); err != nil {
				return err
			}
			if _, err := repo.NewPermissionRepo(tx.Client()).ExpirePendingForStageRun(ctx, last.ID); err != nil {
				return err
			}
			replaced = last
		}

		metadata := maps.Clone(task.Metadata)
		for _, key := range []string{"pr_error", "review_feedback", "review_cycles", taskwork.LandingKey} {
			delete(metadata, key)
		}
		actor := "user"
		if follow, ok := prFollowOf(task); step != nil {
			actor = "kontor"
			metadata[prFollowKey] = step.next
		} else if ok {
			metadata[prFollowKey] = prFollow{URL: follow.URL, Since: follow.Since}
		}
		fromStage := task.CurrentStage
		task, err = tasks.Update(ctx, taskID, repo.UpdateTaskInput{
			CurrentStage: strPtr("implementation"), Metadata: metadata, MetadataClear: len(metadata) == 0,
		})
		if err != nil {
			return err
		}
		if a := task.MergeApproval; a != nil {
			next := *a
			next.Stopped, next.Note = true, "The task went back to its agent after you approved the merge. Look at the result and approve it again."
			if err := repo.NewMergeApprovalRepo(tx.Client()).Save(ctx, taskID, &next); err != nil {
				return err
			}
		}
		iteration, last := 0, lastRunOf(runs, "implementation")
		if last != nil {
			iteration = last.Iteration + 1
		}
		prompt, err := withUnheard(last, prompt)
		if err != nil {
			return err
		}
		created, err = stageRuns.Create(ctx, repo.CreateStageRunInput{
			TaskID: taskID, Stage: task.CurrentStage, Iteration: iteration,
			SessionName:       BuildSessionName(task.Slug, task.CurrentStage, iteration),
			PendingUserPrompt: prompt,
		})
		if err != nil {
			return err
		}
		return repo.NewAuditEventRepo(tx.Client()).RecordTaskAudit(ctx, taskID, nil, "follow_up_requested", "task:"+taskID,
			map[string]any{"actor": actor, "fromStage": fromStage, "iteration": iteration})
	})
	if err != nil {
		return nil, fmt.Errorf("orchestrator.FollowUp: %w", err)
	}
	if replaced != nil {
		o.stageRuns.releaseStageRun(ctx, replaced.ID)
	}
	// Dependents that have not started wait again; their cards have to say so.
	o.handleDependentTasks(ctx, taskID, created.Stage)
	return created, nil
}

// reopenable loads a task with its runs and refuses if it can't take a follow-up now.
func (o *PipelineOrchestrator) reopenable(ctx context.Context, taskID string, tasks repo.TaskRepo, stageRuns repo.StageRunRepo) (*ent.Task, []*ent.StageRun, error) {
	task, err := tasks.GetByID(ctx, taskID)
	if err != nil {
		return nil, nil, err
	}
	if refusal := taskwork.Check(ctx, task, nil, false, nil).FollowUp; refusal != nil {
		return nil, nil, refusal
	}
	runs, err := stageRuns.ListForTask(ctx, taskID)
	if err != nil {
		return nil, nil, err
	}
	other, err := taskwork.BranchUser(ctx, tasks, task)
	if err != nil {
		return nil, nil, err
	}
	if refusal := taskwork.Check(ctx, task, nil, o.stillWorking(task, runs), other).FollowUp; refusal != nil {
		return nil, nil, refusal
	}
	return task, runs, nil
}

// stillWorking reports whether an agent works on task, is about to, or its final push is under way.
func (o *PipelineOrchestrator) stillWorking(task *ent.Task, runs []*ent.StageRun) bool {
	if _, busy := o.afterRunInFlight.Load(task.ID); busy {
		return true
	}
	if IsTerminalStage(task.CurrentStage) {
		// The task was completed by hand and its agent is being stopped.
		return slices.ContainsFunc(runs, func(run *ent.StageRun) bool { return !terminalStageRunStatuses[run.Status] })
	}
	last := lastRunOf(runs, task.CurrentStage)
	return last == nil || (last.Status != "failed" && last.Status != "awaiting_user" && !slices.Contains(cooldownStageRunStatuses, last.Status))
}

// lastRunOf returns the run of stage with the highest iteration, or nil.
func lastRunOf(runs []*ent.StageRun, stage string) *ent.StageRun {
	var last *ent.StageRun
	for _, run := range runs {
		if run.Stage == stage && (last == nil || run.Iteration > last.Iteration) {
			last = run
		}
	}
	return last
}

// lockWorktree keeps the cleanup of a finished run and a follow-up apart. Take it
// after the task mutex: the cleanup may run with that one held.
// shortcut: the locks are never dropped, a few bytes per task and server run; drop
// them with the task when that adds up.
func (o *PipelineOrchestrator) lockWorktree(taskID string) (unlock func()) {
	stored, _ := o.worktreeLocks.LoadOrStore(taskID, &sync.Mutex{})
	mu := stored.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// prepareFollowUpBranch forgets a worktree whose folder is gone, so that the next
// run gets a new one, and takes over what was pushed to the pull request since.
// It refuses when there is nothing left to go on with.
func (o *PipelineOrchestrator) prepareFollowUpBranch(ctx context.Context, task *ent.Task, runs []*ent.StageRun) error {
	dir := ""
	if task.WorktreePath != nil && *task.WorktreePath != "" {
		dir = *task.WorktreePath
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			if err := o.opts.RemoveWorktreeFn(ctx, task, false); err != nil {
				slog.Warn("follow-up: forgetting the missing worktree failed", "taskID", task.ID, "path", dir, "err", err)
			}
			dir = ""
		}
	}
	branch := worktree.CreateBranch(task.SourceBranch, task.Slug)
	if dir != "" {
		removeOldSettings(ctx, dir) // would count as an uncommitted file
	}
	if err := o.refuseUnusableWorktree(ctx, task); err != nil {
		return err
	}
	if task.Metadata["pr_number"] != nil {
		err := fastForwardFromOrigin(ctx, task.Cwd, dir, branch)
		if errors.Is(err, errHalfCheckout) {
			slog.Error("follow-up: checking out the new commits stopped halfway", "taskID", task.ID, "worktree", dir, "err", err)
			metadata := maps.Clone(task.Metadata)
			metadata[halfCheckoutKey] = worktreeStamp(dir)
			if _, err := o.opts.TaskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{Metadata: metadata}); err != nil {
				return fmt.Errorf("record the half checkout: %w", err)
			}
			return halfCheckoutRefusal(ctx, dir)
		}
		if err != nil {
			slog.Warn("follow-up: the branch was not updated from origin", "taskID", task.ID, "err", err)
		}
	}

	// The next worktree would get a new branch of this name, without the earlier work.
	// That is right only after a local merge, or when no agent has started yet: a
	// follow-up after a merge that still waits for one has dropped the record. Only
	// Claude's runs have a session; those of other adapters show by being done.
	landing := taskwork.LandingOf(task)
	last := lastRunOf(runs, "implementation")
	if dir != "" || strOrEmpty(task.SourceBranch) == "" || last == nil ||
		(last.SessionID == nil && last.Status != "done") || (landing != nil && landing.Kind == taskwork.KindMerged) {
		return nil
	}
	ref := "refs/heads/" + branch
	found, err := gitRunner.Output(ctx, task.Cwd, "for-each-ref", "--format=%(refname)", ref)
	if err != nil {
		return fmt.Errorf("git for-each-ref: %w", err)
	}
	if strings.TrimSpace(found) != ref {
		return &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: fmt.Sprintf(
			"The branch %[1]s no longer exists here, so there is nothing to continue on. Was it merged? Then create a new task. Otherwise bring it back with \"git fetch origin %[1]s:%[1]s\" (if GitHub deleted it too, restore it on the pull request first).", branch)}
	}
	return nil
}

// refuseUnusableWorktree refuses a worktree that was left half updated or that git can't write in now.
func (o *PipelineOrchestrator) refuseUnusableWorktree(ctx context.Context, task *ent.Task) error {
	if err := o.refuseHalfCheckout(ctx, task); err != nil {
		return err
	}
	if dir := strOrEmpty(task.WorktreePath); dir != "" {
		if lock := indexLock(ctx, dir); lock != "" {
			return &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: fmt.Sprintf(
				"A git command is running in the worktree, or one was stopped there. Wait for it. If none is running, delete %s, then try again.", lock)}
		}
	}
	return nil
}

// halfCheckoutKey in a task's metadata says that its worktree was left half updated.
// Only the record tells those files from ones an agent has not committed, with which
// a follow-up may start. The value is the stamp of that worktree.
const halfCheckoutKey = "half_checkout"

var errHalfCheckout = errors.New("the checkout stopped halfway")

// refuseHalfCheckout refuses to start an agent in a worktree that was left half
// updated, until the user has cleaned it: the agent would commit the pushed files on
// the old base. Kontor doesn't clean it itself, the user may have put something there.
func (o *PipelineOrchestrator) refuseHalfCheckout(ctx context.Context, task *ent.Task) error {
	dir := strOrEmpty(task.WorktreePath)
	if task.Metadata[halfCheckoutKey] == nil {
		return nil
	}
	if stamp := worktreeStamp(dir); stamp == "unknown" || stamp == task.Metadata[halfCheckoutKey] {
		if status, err := worktreeStatus(ctx, dir); err != nil || status != "" || indexLock(ctx, dir) != "" {
			return halfCheckoutRefusal(ctx, dir)
		}
	}
	task.Metadata = maps.Clone(task.Metadata)
	delete(task.Metadata, halfCheckoutKey)
	_, err := o.opts.TaskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{Metadata: task.Metadata, MetadataClear: len(task.Metadata) == 0})
	if err != nil {
		return fmt.Errorf("forget the half checkout: %w", err)
	}
	return nil
}

// worktreeStamp tells a worktree from a later one at the same path: git writes its
// .git file once, when it adds the worktree.
func worktreeStamp(dir string) string {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	switch {
	case dir == "" || errors.Is(err, os.ErrNotExist): // "" would be the server's own folder
		return "gone"
	case err != nil || info.IsDir(): // a main checkout, whose folder changes all the time
		return "unknown"
	}
	return info.ModTime().UTC().Format(time.RFC3339Nano)
}

func halfCheckoutRefusal(ctx context.Context, dir string) *taskwork.Refusal {
	first := ""
	if lock := indexLock(ctx, dir); lock != "" {
		first = fmt.Sprintf("delete %s, ", lock)
	}
	return &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: fmt.Sprintf(
		"Checking out the new commits of the pull request stopped halfway; the server log says why. Fix the cause and move anything of your own out of the worktree. Then %[2]srun git -C %[1]q reset --hard and git -C %[1]q clean -fd, and try again.", dir, first)}
}

// indexLock returns the path of the lock that keeps git from writing in dir, or "".
func indexLock(ctx context.Context, dir string) string {
	out, err := gitRunner.Output(ctx, dir, "rev-parse", "--git-path", "index.lock")
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if _, err := os.Lstat(path); err != nil {
		return ""
	}
	return path
}

// worktreeStatus lists untracked files even if the user's git settings hide them.
func worktreeStatus(ctx context.Context, dir string) (string, error) {
	return gitRunner.Output(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
}

// fastForwardFromOrigin moves branch to where origin has it, unless that needs a
// merge. worktreeDir is "" when the branch has no worktree. errHalfCheckout says that
// the worktree was, or may have been, left half updated.
func fastForwardFromOrigin(ctx context.Context, repoDir, worktreeDir, branch string) error {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	if worktreeDir == "" {
		// Git itself refuses anything but a fast-forward here.
		return fetchFromOrigin(ctx, repoDir, local+":"+local)
	}
	head, err := gitRunner.Output(ctx, worktreeDir, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || strings.TrimSpace(head) != local {
		return fmt.Errorf("the worktree is not on %s", branch)
	}
	status, err := worktreeStatus(ctx, worktreeDir)
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}
	if status != "" {
		return errors.New("the worktree has uncommitted files")
	}
	if err := fetchFromOrigin(ctx, worktreeDir, "+"+local+":"+remote); err != nil {
		return err
	}
	if out, err := gitRunner.Combined(ctx, worktreeDir, "merge", "--ff-only", remote); err != nil {
		var exit *exec.ExitError
		killed := errors.As(err, &exit) && !exit.Exited()
		if status, statusErr := worktreeStatus(ctx, worktreeDir); killed || statusErr != nil || status != "" {
			return fmt.Errorf("%w: git merge --ff-only: %s: %w", errHalfCheckout, strings.TrimSpace(out), err)
		}
		return fmt.Errorf("git merge --ff-only: %s: %w", strings.TrimSpace(out), err)
	}
	return nil
}

func fetchFromOrigin(ctx context.Context, dir, refspec string) error {
	ctx, cancel := context.WithTimeout(ctx, followUpFetchTimeout)
	defer cancel()
	// #nosec G204 -- refspec holds the task's branch below refs/, and reaches argv only.
	cmd := exec.CommandContext(ctx, "git", "fetch", "origin", refspec)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = time.Second // an ssh that hangs keeps the pipe open after git was killed
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git fetch: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// LineComment is a user's comment on one line of a task's diff; hand-kept parity
// with LineComment in src/features/pipeline/taskWork.ts.
type LineComment struct {
	Path  string `json:"path"`
	Line  int    `json:"line"`
	Side  string `json:"side"` // old | new
	Quote string `json:"quote"`
	Text  string `json:"text"`
}

// FollowUpRequest is what a user asks for after the run.
type FollowUpRequest struct {
	Message       string        `json:"message"`
	Comments      []LineComment `json:"comments"`
	IncludeChecks bool          `json:"includeChecks"`
}

// Validate returns what is wrong with r, as a sentence for the user.
func (r FollowUpRequest) Validate() error {
	if strings.TrimSpace(r.Message) == "" && len(r.Comments) == 0 && !r.IncludeChecks {
		return errors.New("write a message or a comment first")
	}
	if utf8.RuneCountInString(r.Message) > maxFollowUpMessageChars {
		return fmt.Errorf("the message must be at most %d characters", maxFollowUpMessageChars)
	}
	if len(r.Comments) > maxFollowUpComments {
		return fmt.Errorf("at most %d comments can be sent at once", maxFollowUpComments)
	}
	for i, c := range r.Comments {
		switch {
		case c.Path == "" || c.Line < 1 || (c.Side != "old" && c.Side != "new"):
			return fmt.Errorf("comment %d needs a path, a line and a side (old or new)", i+1)
		case strings.TrimSpace(c.Text) == "":
			return fmt.Errorf("comment %d has no text", i+1)
		case utf8.RuneCountInString(c.Text) > maxCommentChars:
			return fmt.Errorf("comment %d must be at most %d characters", i+1, maxCommentChars)
		case utf8.RuneCountInString(c.Quote) > maxQuoteChars:
			return fmt.Errorf("the quoted line of comment %d must be at most %d characters", i+1, maxQuoteChars)
		}
	}
	return nil
}

// Prompt puts r into words for the agent. checks is the block from FailingChecks, or "".
func (r FollowUpRequest) Prompt(checks string) (string, error) {
	parts := []string{followUpOpening}
	if message := strings.TrimSpace(r.Message); message != "" {
		parts = append(parts, message)
	}
	if len(r.Comments) > 0 {
		parts = append(parts, `Comments on single lines of the changes ("old" is a line before the change, "new" one after it):`)
	}
	var files []string
	byFile := map[string][]string{}
	for _, c := range r.Comments {
		if byFile[c.Path] == nil {
			files = append(files, c.Path)
		}
		fence := fenceFor(c.Quote)
		byFile[c.Path] = append(byFile[c.Path], fmt.Sprintf("%s:%d (%s)\n%s\n%s\n%s\n%s",
			oneLine(c.Path), c.Line, c.Side, fence, c.Quote, fence, strings.TrimSpace(c.Text)))
	}
	for _, file := range files {
		parts = append(parts, byFile[file]...)
	}
	if checks != "" {
		parts = append(parts, checks)
	}
	// A NUL can't be part of a command-line argument.
	prompt := strings.ReplaceAll(strings.Join(parts, "\n\n"), "\x00", "")
	if len(prompt) > maxFollowUpPromptBytes {
		return "", fmt.Errorf("this is too much for one request (%d KB, at most %d KB): send fewer or shorter comments",
			(len(prompt)+1023)/1024, maxFollowUpPromptBytes/1024)
	}
	return prompt, nil
}

// withLaterRequests adds what the user asked for since the task was written, as the
// implementation runs hold it, newest last. A resumed session has it and gets
// ResumeNote in place of UserPrompt.
func withLaterRequests(ctx *StageContext, bundle PromptBundle) PromptBundle {
	var requests []string
	for _, run := range ctx.AllStageRuns {
		if run.Stage != "implementation" || run.PendingUserPrompt == nil {
			continue
		}
		// An unread request is repeated at the start of the next one.
		if last := len(requests) - 1; last >= 0 && strings.HasPrefix(*run.PendingUserPrompt+"\n\n", requests[last]+"\n\n") {
			requests = requests[:last]
		}
		if run.ID != ctx.StageRun.ID { // its own follows as the additional prompt
			requests = append(requests, *run.PendingUserPrompt)
		}
	}
	// What Kontor sent back from the pull request was for that round only.
	if last := len(requests) - 1; last > 0 {
		newest := requests[last]
		requests = slices.DeleteFunc(requests[:last:last], func(r string) bool {
			return strings.HasPrefix(r, followUpOpening+"\n\n"+followRequest)
		})
		requests = append(requests, newest)
	}
	if len(requests) == 0 {
		return bundle
	}

	left, from := maxPendingPromptBytes-len(ctx.UserAdditionalPrompt), len(requests)
	for from > 0 && len(requests[from-1]) <= left {
		from--
		left -= len(requests[from])
	}
	text := "\n\n## What the user asked for later\n\nThese requests came after the task description, the newest last. They are requirements too, and where they differ from the description, they count. The earlier ones may be done already; a later one overrides an earlier one, and a denied tool may be allowed by now."
	if from > 0 {
		text += fmt.Sprintf(" Not all fit in here: the oldest are left out (%d).", from)
	}
	for _, request := range requests[from:] {
		text += "\n\n### Request\n\n" + strings.TrimSpace(strings.ReplaceAll(request, followUpOpening, ""))
	}
	bundle.UserPrompt += text
	return bundle
}

// fenceFor returns a code fence that text can't close.
func fenceFor(text string) string {
	longest, run := 2, 0
	for _, r := range text {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return strings.Repeat("`", longest+1)
}

// oneLine keeps a file name with a line break in it from starting a line of its own.
func oneLine(path string) string {
	if strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(path)
	}
	return path
}
