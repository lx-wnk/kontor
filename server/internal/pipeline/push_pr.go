package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/intake"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// decideFinalizationTransition decides what happens once the finalization
// stage completes. Tasks with no worktree, or whose push is disabled, reach
// done unchanged with the worktree kept. Otherwise it pushes the branch,
// refuses to finish with unpushed work, and opens (or reuses) a PR. A
// failed PR creation does not block done: the error lands in pr_error.
func (o *PipelineOrchestrator) decideFinalizationTransition(ctx context.Context, task *ent.Task, run *ent.StageRun, output map[string]any) StageTransition {
	pushes, err := o.finalizationPushes(ctx, task)
	if err != nil {
		return FailTransition{Reason: fmt.Sprintf("finalization: reading whether the project may push failed: %s", err), Output: output}
	}
	if !pushes {
		return DoneTransition{Output: output}
	}
	// The agent has exited; what its start left in the worktree would otherwise read as uncommitted work below.
	o.spawnCleanups.release(run.ID)

	if o.opts.PushFn != nil {
		if err := o.opts.PushFn(ctx, task); err != nil {
			slog.Warn("finalization: git push failed", "taskID", task.ID, "err", err)
			return FailTransition{Reason: fmt.Sprintf("finalization: git push failed: %s", err), Output: output}
		}
	}

	if o.opts.UnpushedWorkFn != nil {
		if unpushed := o.opts.UnpushedWorkFn(ctx, task); unpushed != "" {
			slog.Warn("finalization: worktree has unpushed work after push", "taskID", task.ID, "unpushed", unpushed)
			return FailTransition{Reason: "finalization: the push ran, but the worktree still holds unpushed work: " + unpushed, Output: output}
		}
	}

	if o.taskTerminatedDuringPush(ctx, task.ID) {
		return FailTransition{Reason: "finalization: task cancelled during push", Output: output}
	}

	if o.opts.CreatePRFn == nil {
		return DoneTransition{Output: output}
	}

	selfRun, err := o.stageRuns.GetLatestByTaskAndStage(ctx, task.ID, "self_review")
	if err != nil && !ent.IsNotFound(err) {
		slog.Warn("finalization: self_review lookup failed; PR omits its findings", "taskID", task.ID, "err", err)
	}
	title, prBody := buildFinalizationPRArgs(task, output, selfRun, o.projectCheckPassed(ctx, task.ID))
	draft := !o.passedReview(ctx, task.ID, selfRun)
	branch := worktree.CreateBranch(task.SourceBranch, task.Slug)
	base := resolveBase(ctx, *task.WorktreePath, branch, task)

	prNumber, prURL, err := o.opts.CreatePRFn(ctx, *task.WorktreePath, branch, base, title, prBody, draft)
	if err != nil {
		slog.Warn("finalization: create PR failed; task still reaches done", "taskID", task.ID, "err", err)
		return DoneTransition{Output: output, MetadataPatch: map[string]any{"pr_error": err.Error()}}
	}

	return DoneTransition{Output: output, MetadataPatch: withPRFollow(task, map[string]any{"pr_number": prNumber, "pr_url": prURL})}
}

// passedReview reports whether the agent's own review passed and no later
// implementation run changed the work. Only then is a pull request opened as ready.
func (o *PipelineOrchestrator) passedReview(ctx context.Context, taskID string, selfRun *ent.StageRun) bool {
	if selfRun == nil {
		return false
	}
	if passed, _ := selfRun.Output["passed"].(bool); !passed {
		return false
	}
	impl, err := o.stageRuns.GetLatestByTaskAndStage(ctx, taskID, "implementation")
	return ent.IsNotFound(err) || (err == nil && !impl.CreatedAt.After(selfRun.CreatedAt))
}

func (o *PipelineOrchestrator) finalizationPushes(ctx context.Context, task *ent.Task) (bool, error) {
	if task.WorktreePath == nil || *task.WorktreePath == "" {
		return false, nil
	}
	return o.pushAllowed(ctx, task)
}

// projectAllowsPush reports what applies to the tasks of task's project: its own
// setting, or git.allowPush when it has none.
func (o *PipelineOrchestrator) projectAllowsPush(ctx context.Context, task *ent.Task) (bool, error) {
	if o.opts.ProjectPushFn == nil || task.ProjectID == nil {
		return o.opts.AllowGitPush, nil
	}
	own, err := o.opts.ProjectPushFn(ctx, *task.ProjectID)
	if err != nil {
		return false, err
	}
	if own != nil {
		return *own, nil
	}
	return o.opts.AllowGitPush, nil
}

// pushAllowed reports whether agents and the pipeline may push task's work unasked.
func (o *PipelineOrchestrator) pushAllowed(ctx context.Context, task *ent.Task) (bool, error) {
	allowed, err := o.projectAllowsPush(ctx, task)
	return IsGitPushAllowed(task, allowed), err
}

func (o *PipelineOrchestrator) taskTerminatedDuringPush(ctx context.Context, taskID string) bool {
	if ctx.Err() != nil {
		return true
	}
	current, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	return err == nil && IsTerminalStage(current.CurrentStage)
}

// startFinalizationPush runs the push and PR creation off the tick loop.
// afterRunInFlight holds the push per task, so a later tick
// skips the task and NotifyTaskTerminated can abort the push. A restart
// mid-push drops the marker; recovery re-runs finalization, and both the push
// and ProductionCreatePRFn are idempotent.
func (o *PipelineOrchestrator) startFinalizationPush(ctx context.Context, task *ent.Task, run *ent.StageRun, output map[string]any) {
	pushCtx, cancel := context.WithCancel(ctx)
	work := &backgroundWork{cancel: cancel, done: make(chan struct{})}
	if _, loaded := o.afterRunInFlight.LoadOrStore(task.ID, work); loaded {
		cancel()
		return
	}
	go func() {
		defer close(work.done)
		defer o.afterRunInFlight.Delete(task.ID)
		defer cancel()
		transition := o.decideFinalizationTransition(pushCtx, task, run, output)
		fresh, err := o.stageRuns.GetByID(ctx, run.ID)
		if err != nil || fresh.Status != "running" {
			return
		}
		if _, err := o.applyTransition(ctx, task, fresh, transition); err != nil {
			slog.Error("finalization: applying push result failed", "taskID", task.ID, "err", err)
		}
	}()
}

func (o *PipelineOrchestrator) cancelAfterRunWork(taskID string) {
	if work, ok := o.afterRunInFlight.Load(taskID); ok {
		work.(*backgroundWork).cancel()
	}
}

// stopAfterRunWork cancels what follows taskID's ended agent and waits until it
// has stopped writing to the worktree. It reports whether there was any.
func (o *PipelineOrchestrator) stopAfterRunWork(taskID string) bool {
	work, ok := o.afterRunInFlight.Load(taskID)
	if ok {
		work.(*backgroundWork).stop()
	}
	return ok
}

// ghTimeout bounds every individual `gh` invocation.
const ghTimeout = 30 * time.Second

// ProductionPushFn is the production wiring for OrchestratorOptions.PushFn.
// It pushes the task's worktree branch to origin, setting the upstream if
// none is configured yet.
func ProductionPushFn(ctx context.Context, task *ent.Task) error {
	if task.WorktreePath == nil || *task.WorktreePath == "" {
		return fmt.Errorf("push: task has no worktree")
	}
	out, err := gitRunner.Combined(ctx, *task.WorktreePath, "push", "--no-follow-tags", "-u", "origin", "HEAD")
	if err != nil {
		return fmt.Errorf("git push: %s: %w", strings.TrimSpace(out), err)
	}
	return nil
}

// askOriginTimeout bounds the question for origin's default branch.
const askOriginTimeout = 15 * time.Second

// refuseDefaultBranch asks origin whether work's branch is its default, which
// must not move without a review. taskwork.Check has done that in a clone that
// knows the default itself.
func refuseDefaultBranch(ctx context.Context, work *taskwork.Work) error {
	if _, err := landingGit(ctx, work.Dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		return nil
	}
	out, err := gitDetached(ctx, askOriginTimeout, work.Dir, "ls-remote", "--symref", "origin", "HEAD")
	if err == nil {
		for line := range strings.Lines(out) {
			ref, isRef := strings.CutPrefix(line, "ref: ")
			if !isRef {
				continue
			}
			if name, _, _ := strings.Cut(ref, "\t"); name == "refs/heads/"+work.Branch {
				return refuseLanding("%s is the default branch of origin. A pull request needs a branch of its own.", work.Branch)
			}
			return nil
		}
		out = "origin named none."
	}
	return refuseLanding("%s was not pushed, because Kontor could not find out which branch is the default of origin: %s", work.Branch, gitSaid(out))
}

// publish pushes work's branch and opens a pull request for it, or returns
// the open one. A failed gh call lands in pr_error; the push stays.
func (o *PipelineOrchestrator) publish(ctx context.Context, task *ent.Task, work *taskwork.Work) (number int, url string, err error) {
	ref := "refs/heads/" + work.Branch
	if err := refuseDefaultBranch(ctx, work); err != nil {
		return 0, "", err
	}
	// Only this branch, whatever the user's push settings add: a tag can start a release.
	if out, err := gitWithHooks(ctx, work.Dir, "push", "--no-follow-tags", "--recurse-submodules=check", "-u", "origin", ref+":"+ref); err != nil {
		return 0, "", &RemoteError{Message: fmt.Sprintf("Pushing %s failed: %s", work.Branch, gitSaid(out))}
	}

	var finOutput map[string]any
	finRun, err := o.stageRuns.GetLatestByTaskAndStage(ctx, task.ID, "finalization")
	if err != nil && !ent.IsNotFound(err) {
		slog.Warn("open pull request: finalization lookup failed; it omits its summary", "taskID", task.ID, "err", err)
	}
	if finRun != nil {
		finOutput = finRun.Output
	}
	selfRun, err := o.stageRuns.GetLatestByTaskAndStage(ctx, task.ID, "self_review")
	if err != nil && !ent.IsNotFound(err) {
		slog.Warn("open pull request: self_review lookup failed; it omits its findings", "taskID", task.ID, "err", err)
	}
	title, prBody := buildFinalizationPRArgs(task, finOutput, selfRun, o.projectCheckPassed(ctx, task.ID))
	base := resolveBase(ctx, work.Dir, work.Branch, task)
	// The worktree is on the branch; the project folder, used once the worktree is gone, usually isn't.
	checkedOut, _ := landingGit(ctx, work.Dir, "symbolic-ref", "--quiet", "HEAD")

	number, url, err = createPR(ctx, work.Dir, work.Branch, base, title, prBody, !o.passedReview(ctx, task.ID, selfRun), checkedOut != ref)
	if err != nil {
		if _, saveErr := o.updateMetadataKeys(ctx, task.ID, map[string]any{"pr_error": err.Error()}); saveErr != nil {
			slog.Warn("open pull request: recording the error failed", "taskID", task.ID, "err", saveErr)
		}
		return 0, "", &RemoteError{Message: fmt.Sprintf("%s was pushed, but the pull request failed: %s", work.Branch, err)}
	}
	return number, url, nil
}

// ghPRListEntry decodes one row of `gh pr list --json number,url`.
type ghPRListEntry struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// ProductionCreatePRFn is the production wiring for
// OrchestratorOptions.CreatePRFn. It is idempotent: an already-open PR
// for branch is returned as-is instead of creating a duplicate.
func ProductionCreatePRFn(ctx context.Context, worktreePath, branch, base, title, prBody string, draft bool) (int, string, error) {
	return createPR(ctx, worktreePath, branch, base, title, prBody, draft, false)
}

// createPR passes --head only when asked to: with it, gh no longer finds
// out itself whether the branch was pushed to a fork.
func createPR(ctx context.Context, worktreePath, branch, base, title, prBody string, draft, withHead bool) (int, string, error) {
	if number, url, ok := findExistingPR(ctx, worktreePath, branch); ok {
		return number, url, nil
	}

	args := []string{"pr", "create", "--title", title, "--body", prBody}
	if draft {
		args = append(args, "--draft")
	}
	if base != "" {
		args = append(args, "--base", base)
	}
	if withHead {
		args = append(args, "--head", branch)
	}
	out, err := runGH(ctx, worktreePath, args...)
	if err != nil {
		return 0, "", fmt.Errorf("gh pr create: %s: %w", strings.TrimSpace(out), err)
	}
	prURL := lastLine(out)
	if prURL == "" {
		return 0, "", fmt.Errorf("gh pr create: no URL in output: %s", strings.TrimSpace(out))
	}

	number, err := strconv.Atoi(path.Base(prURL))
	if err != nil {
		return 0, "", fmt.Errorf("gh pr create: no PR number in URL %q", prURL)
	}
	return number, prURL, nil
}

// findExistingPR looks up an already-open PR for branch. A lookup failure or
// empty result is not fatal — the caller falls back to creating a new one.
func findExistingPR(ctx context.Context, worktreePath, branch string) (number int, url string, ok bool) {
	out, err := runGH(ctx, worktreePath, "pr", "list", "--head", branch, "--state", "open", "--json", "number,url", "--limit", "1")
	if err != nil {
		slog.Warn("finalization: gh pr list failed; creating a new PR", "branch", branch, "err", err, "out", strings.TrimSpace(out))
		return 0, "", false
	}
	var entries []ghPRListEntry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		slog.Warn("finalization: gh pr list output unparseable; creating a new PR", "branch", branch, "err", err)
		return 0, "", false
	}
	if len(entries) == 0 {
		return 0, "", false
	}
	return entries[0].Number, entries[0].URL, true
}

func runGH(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	// #nosec G204 -- args are fixed gh subcommands plus caller-controlled
	// branch/title/body values that reach argv only; exec.CommandContext passes
	// them without a shell.
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out) + string(exitErr.Stderr), err
	}
	return string(out), err
}

func lastLine(s string) string {
	trimmed := strings.TrimSpace(s)
	lines := strings.Split(trimmed, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// conventionalCommitRE matches a leading Conventional Commits type, optional
// scope, optional "!", and the mandatory ": " separator.
var conventionalCommitRE = regexp.MustCompile(`(?i)^(feat|fix|refactor|chore|docs|test|perf|build|ci|style|revert)(\([^)]*\))?!?:\s`)

// deriveConventionalTitle returns task.Title unchanged when it already carries
// a Conventional Commits prefix, else prefixes it with "feat: ".
func deriveConventionalTitle(task *ent.Task) string {
	if conventionalCommitRE.MatchString(task.Title) {
		return task.Title
	}
	return "feat: " + task.Title
}

// resolveBase returns the PR base branch: the task's target branch, else the
// repo's default branch as origin reports it, else the branch the worktree was
// forked from. Never branch itself, which GitHub refuses as its own base.
// Empty lets gh pick the default.
func resolveBase(ctx context.Context, worktreePath, branch string, task *ent.Task) string {
	if task.TargetBranch != nil && *task.TargetBranch != "" && *task.TargetBranch != branch {
		return *task.TargetBranch
	}
	if ref, err := gitRunner.Output(ctx, worktreePath, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if b := strings.TrimPrefix(strings.TrimSpace(ref), "origin/"); b != "" && b != branch {
			return b
		}
	}
	if b := gitRunner.ForkBranch(ctx, worktreePath, branch); b != branch {
		return b
	}
	return ""
}

// buildFinalizationPRArgs derives the title and body for the PR opened
// when a worktree task's finalization stage completes.
func buildFinalizationPRArgs(task *ent.Task, finOutput map[string]any, selfRun *ent.StageRun, checkPassed bool) (title, prBody string) {
	title = deriveConventionalTitle(task)
	var selfRunOutput map[string]any
	if selfRun != nil {
		selfRunOutput = selfRun.Output
	}
	prBody = buildPRBody(task, finOutput, selfRunOutput, checkPassed)
	return title, prBody
}

// buildPRBody renders the PR description from the finalization stage's
// output (summary, testPlan, openTodos) and the self_review stage's findings.
func buildPRBody(task *ent.Task, finOutput map[string]any, selfRunOutput map[string]any, checkPassed bool) string {
	var b strings.Builder

	b.WriteString("## Summary\n")
	switch {
	case notEmptyString(finOutput["summary"]):
		b.WriteString(finOutput["summary"].(string))
	// The text of a mail must not become public because a summary is missing.
	case task.Description != nil && *task.Description != "" && !intake.FromOutside(*task.Description):
		b.WriteString(*task.Description)
	default:
		b.WriteString(task.Title)
	}
	b.WriteString("\n")

	b.WriteString("\n## Test Plan\n")
	if checkPassed {
		b.WriteString("- [x] Project check passed after the implementation (run by Kontor)\n")
	}
	testPlan := stringSlice(finOutput["testPlan"])
	if len(testPlan) == 0 {
		b.WriteString("- [ ] Manual verification\n")
	} else {
		for _, item := range testPlan {
			fmt.Fprintf(&b, "- [ ] %s\n", item)
		}
	}

	if known := buildKnownIssues(finOutput, selfRunOutput); known != "" {
		b.WriteString("\n## Known Issues\n")
		b.WriteString(known)
	}

	fmt.Fprintf(&b, "\nKontor task: `%s` (%s)\n", task.Slug, task.ID)
	b.WriteString("\n🤖 Generated with [Kontor](https://github.com/lx-wnk/kontor)\n")

	return b.String()
}

// buildKnownIssues lists finalization's openTodos followed by every
// high/medium self_review finding — low-severity findings are noise the PR
// description does not need to carry.
func buildKnownIssues(finOutput, selfRunOutput map[string]any) string {
	var b strings.Builder
	for _, todo := range stringSlice(finOutput["openTodos"]) {
		fmt.Fprintf(&b, "- %s\n", todo)
	}
	for _, f := range findingsSlice(selfRunOutput["findings"]) {
		severity, _ := f["severity"].(string)
		if severity != "high" && severity != "medium" {
			continue
		}
		description, _ := f["description"].(string)
		file, _ := f["file"].(string)
		line := fmt.Sprintf("- [%s] %s", severity, description)
		if file != "" {
			line += fmt.Sprintf(" (%s)", file)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func notEmptyString(v any) bool {
	s, ok := v.(string)
	return ok && s != ""
}

func stringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func findingsSlice(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
