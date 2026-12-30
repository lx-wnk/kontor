package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/apps/github"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/prmerge"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

const (
	// prMergeInterval is how often the approved pull requests are read.
	prMergeInterval = time.Minute
	// maxMergeFailures passes in a row, an hour, mean more than a lost connection.
	maxMergeFailures = 60
	// checksSettle: a workflow may start when another one ends, and until GitHub has
	// created its checks everything reads as green.
	checksSettle = time.Minute
)

// MergeRequest is the pull request as the user saw it when they approved the merge.
type MergeRequest struct {
	URL     string `json:"url"`
	HeadSHA string `json:"headSha"`
	Base    string `json:"base"`
}

// PullRequestMergeMethod returns how the project of task merges approved pull
// requests, "" for never.
func (o *PipelineOrchestrator) PullRequestMergeMethod(ctx context.Context, task *ent.Task) (string, error) {
	if o.opts.ProjectMergeFn == nil || task.ProjectID == nil {
		return "", nil
	}
	return o.opts.ProjectMergeFn(ctx, *task.ProjectID)
}

// ApprovePullRequestMerge stores that the user wants exactly this state of the
// task's pull request merged once its checks are green.
func (o *PipelineOrchestrator) ApprovePullRequestMerge(ctx context.Context, taskID string, seen MergeRequest) error {
	return o.changeApproval(ctx, taskID, "approve_pull_request_merge", func(ctx context.Context, task *ent.Task) (*prmerge.Approval, error) {
		if task.CurrentStage != "done" || taskwork.LandingOf(task) != nil {
			return nil, refuseLanding("Only the open pull request of a finished task can be merged.")
		}
		method, err := o.PullRequestMergeMethod(ctx, task)
		if err != nil {
			return nil, err
		}
		if method == "" {
			return nil, refuseLanding("Kontor merges no pull requests in this project. Change that in the project's settings.")
		}
		if busy, err := o.hasWriter(ctx, taskID); err != nil {
			return nil, err
		} else if busy {
			return nil, &taskwork.Refusal{Code: taskwork.CodeBusy, Message: "An agent or the push of this task is still running."}
		}
		pr, err := LoadPullRequestState(ctx, task)
		if errors.Is(err, ErrNoPullRequest) {
			return nil, refuseLanding("This task has no pull request.")
		}
		if err != nil {
			return nil, &RemoteError{Message: err.Error()}
		}
		switch {
		case pr.State == "draft":
			return nil, refuseLanding("The pull request is a draft. Mark it as ready for review on GitHub first.")
		case pr.State != "open":
			return nil, refuseLanding("The pull request is already %s.", pr.State)
		case pr.URL != seen.URL || pr.HeadSHA != seen.HeadSHA || pr.Base != seen.Base:
			return nil, staleWork()
		}
		// Kontor shows the work as it is here, so this is what the user looked at.
		work, err := taskwork.Resolve(ctx, task)
		if err != nil && !errors.Is(err, taskwork.ErrNoWork) {
			return nil, refuseLanding("Kontor could not read this task's work: %s", err)
		}
		if work != nil && work.HeadSHA != pr.HeadSHA {
			return nil, refuseLanding("The branch here and the pull request end at different commits. Push the update, or fetch what is on GitHub, first.")
		}
		return &prmerge.Approval{URL: pr.URL, HeadSHA: pr.HeadSHA, Base: pr.Base, At: time.Now().UTC().Truncate(time.Second)}, nil
	})
}

// WithdrawPullRequestMerge takes the approval back.
func (o *PipelineOrchestrator) WithdrawPullRequestMerge(ctx context.Context, taskID string) error {
	return o.changeApproval(ctx, taskID, "withdraw_pull_request_merge", func(context.Context, *ent.Task) (*prmerge.Approval, error) {
		return nil, nil
	})
}

func (o *PipelineOrchestrator) changeApproval(ctx context.Context, taskID, action string, next func(context.Context, *ent.Task) (*prmerge.Approval, error)) error {
	ctx = context.WithoutCancel(ctx)
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()
	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil {
		return err
	}
	approval, err := next(ctx, task)
	if err != nil {
		return err
	}
	if err := repo.NewMergeApprovalRepo(o.opts.Client.Client).Save(ctx, taskID, approval); err != nil {
		return err
	}
	details := map[string]any{}
	if approval != nil {
		details = map[string]any{"url": approval.URL, "head": approval.HeadSHA, "base": approval.Base}
	}
	_ = o.opts.AuditRepo.RecordTaskAudit(ctx, taskID, nil, action, "task:"+taskID, details)
	return nil
}

// mergeApprovedPullRequests merges what the user approved, where the checks are
// green and nothing changed since.
func (o *PipelineOrchestrator) mergeApprovedPullRequests(ctx context.Context) {
	tasks, err := repo.NewMergeApprovalRepo(o.opts.Client.Client).ListDone(ctx)
	if err != nil {
		slog.Warn("pull request merge: listing the approved ones failed", "err", err)
		return
	}
	o.mergePasses++
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		// A stopped one is read only to forget it after a merge on GitHub.
		if task.MergeApproval.Stopped && o.mergePasses%5 != 1 {
			continue
		}
		was := *task.MergeApproval
		next, err := o.mergeStep(ctx, task, was)
		if err == nil {
			delete(o.mergeFailures, task.ID)
		} else {
			slog.Warn("pull request merge failed", "taskID", task.ID, "url", was.URL, "err", err)
			o.mergeFailures[task.ID]++
			next = &was
			if !was.Stopped {
				next.Note = "Kontor could not reach the pull request and tries again: " + err.Error()
				if o.mergeFailures[task.ID] >= maxMergeFailures {
					next.Stopped, next.Note = true, "Kontor has not been able to reach the pull request for an hour: "+err.Error()
				}
			}
		}
		if err := o.saveApproval(ctx, task, next); err != nil {
			slog.Warn("pull request merge: saving its state failed", "taskID", task.ID, "err", err)
		}
	}
}

// mergeStep does what is possible now for one approval and returns what remains
// of it: nil once there is nothing left to merge.
func (o *PipelineOrchestrator) mergeStep(ctx context.Context, task *ent.Task, a prmerge.Approval) (*prmerge.Approval, error) {
	stop := func(format string, args ...any) (*prmerge.Approval, error) {
		a.Stopped, a.Note = true, fmt.Sprintf(format, args...)
		return &a, nil
	}
	wait := func(note string) (*prmerge.Approval, error) {
		a.Note = note
		return &a, nil
	}
	method, err := o.PullRequestMergeMethod(ctx, task)
	if err != nil {
		return nil, err
	}
	if method == "" || taskwork.LandingOf(task) != nil {
		return nil, nil
	}
	pr, err := LoadPullRequestState(ctx, task)
	if errors.Is(err, ErrNoPullRequest) || (err == nil && pr.URL != a.URL) {
		return stop("The task now names another pull request than the one you approved.")
	}
	if err != nil {
		return nil, err
	}
	switch {
	case pr.State == "merged" || pr.State == "closed":
		return nil, nil
	case a.Stopped:
		return &a, nil
	case pr.HeadSHA != a.HeadSHA:
		return stop("The pull request has other commits than the ones you approved. Look at them and approve again.")
	case pr.Base != a.Base:
		return stop("The pull request now goes into %s instead of %s. Approve it again if that is right.", pr.Base, a.Base)
	case pr.State == "draft":
		return wait("The pull request was turned into a draft.")
	}

	if err := pr.loadChecks(ctx); err != nil {
		return nil, err
	}
	remarks, err := pr.remarks(ctx, a.At)
	if err != nil {
		return nil, err
	}
	switch {
	case len(remarks) > 0:
		return stop("%s after you approved the merge. Read it and approve again.", oneLine(remarks[0].head))
	case pr.Checks.State == github.CheckStateFailure:
		return stop("A check failed or was cancelled, so Kontor did not merge. Approve again once it is fixed.")
	case pr.Checks.partial:
		return stop("The pull request has more checks than Kontor reads. Merge it on GitHub.")
	case pr.Checks.State == github.CheckStateNone:
		return wait("No check has reported yet. Without one Kontor does not merge.")
	case pr.Checks.State != github.CheckStateSuccess || time.Since(pr.Checks.lastEnd) < checksSettle:
		return wait("")
	}
	// The state is GitHub's own, so an admin's right to pass over a rule is not used.
	switch pr.mergeable {
	case "clean", "has_hooks":
		return o.mergeNow(ctx, task, a, pr, method)
	case "dirty":
		return stop("The pull request conflicts with %s.", pr.Base)
	case "behind":
		return stop("GitHub wants the branch brought up to date with %s first.", pr.Base)
	case "blocked":
		return wait("The checks are green, but GitHub does not allow the merge yet. A review or another rule of the repository may be missing.")
	default:
		return wait("The checks are green, but GitHub does not report the pull request as ready to merge yet.")
	}
}

// mergeNow merges through the user's gh. GitHub compares the head once more.
func (o *PipelineOrchestrator) mergeNow(ctx context.Context, task *ent.Task, a prmerge.Approval, pr *PullRequest, method string) (*prmerge.Approval, error) {
	ctx = context.WithoutCancel(ctx)
	mu := o.getTaskMutex(task.ID)
	mu.Lock()
	defer mu.Unlock()
	fresh, err := o.opts.TaskRepo.GetByID(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	busy, err := o.hasWriter(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	if !sameApproval(fresh, a) || busy {
		return &a, nil // saveApproval drops it when the user changed theirs
	}
	out, err := runGH(ctx, pr.dir, "api", "--hostname", pr.ref.host,
		fmt.Sprintf("repos/%s/pulls/%d/merge", pr.ref.repo, pr.ref.number), "-X", "PUT", "-f", "sha="+a.HeadSHA, "-f", "merge_method="+method)
	details := map[string]any{"url": a.URL, "head": a.HeadSHA, "base": a.Base, "method": method}
	if err != nil {
		err = ghMessage(out, err)
		details["error"] = err.Error()
	}
	var merged struct {
		SHA    string `json:"sha"`
		Merged bool   `json:"merged"`
	}
	// An answer nobody can read is settled by the next pass, which asks for the state.
	if err == nil && (json.Unmarshal([]byte(out), &merged) != nil || !merged.Merged) {
		err = errors.New("GitHub did not confirm the merge")
		details["error"] = err.Error()
	}
	details["merge"] = merged.SHA
	_ = o.opts.AuditRepo.RecordTaskAudit(ctx, task.ID, nil, "merge_pull_request", "task:"+task.ID, details)
	if err == nil {
		return nil, nil
	}
	if text := err.Error(); strings.Contains(text, "(HTTP 4") && !strings.Contains(text, "(HTTP 429)") {
		a.Stopped, a.Note = true, "GitHub refused the merge: "+err.Error()
		return &a, nil
	}
	return nil, err
}

func sameApproval(task *ent.Task, a prmerge.Approval) bool {
	now := task.MergeApproval
	return task.CurrentStage == "done" && now != nil && now.At.Equal(a.At) && now.URL == a.URL && now.HeadSHA == a.HeadSHA && now.Stopped == a.Stopped
}

// saveApproval replaces the approval that was read with task, unless the user
// changed it or the task went on meanwhile.
func (o *PipelineOrchestrator) saveApproval(ctx context.Context, task *ent.Task, next *prmerge.Approval) error {
	ctx = context.WithoutCancel(ctx)
	was := *task.MergeApproval
	if next != nil && *next == was {
		return nil
	}
	mu := o.getTaskMutex(task.ID)
	mu.Lock()
	defer mu.Unlock()
	fresh, err := o.opts.TaskRepo.GetByID(ctx, task.ID)
	if err != nil {
		return err
	}
	if !sameApproval(fresh, was) {
		return nil
	}
	if err := repo.NewMergeApprovalRepo(o.opts.Client.Client).Save(ctx, task.ID, next); err != nil {
		return err
	}
	if o.opts.OnTaskChanged != nil {
		o.opts.OnTaskChanged(task.ID, "pull_request")
	}
	return nil
}
