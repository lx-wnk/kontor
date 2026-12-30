// Package ticketreport tells the tickets of tasks what became of them: that work
// has begun, the pull request, the merge. It works from the stored state, so a
// step that failed or that a restart cut off is simply done on a later pass.
package ticketreport

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/db/tickets"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const (
	interval = time.Minute
	// pullRequestInterval is how often an open pull request is asked for its merge.
	pullRequestInterval = 5 * time.Minute
	maxRetryWait        = time.Hour
	stepTimeout         = time.Minute
)

// Reporter writes into the tickets of tasks whose project has that turned on.
type Reporter struct {
	Reports  *repo.TicketReportRepo
	Projects interface {
		List(ctx context.Context) ([]*ent.Project, error)
	}
	Audit repo.AuditEventRepo
	// Writer opens a task's ticket. It is what checks who may use the connection.
	Writer func(ctx context.Context, t *ent.Task) (tracker.TicketWriter, error)
	// PullRequest is pipeline.LoadPullRequestState.
	PullRequest func(ctx context.Context, t *ent.Task) (*pipeline.PullRequest, error)
	// Changed tells the open pages that the task changed.
	Changed func(taskID string)

	failures map[string]int
	next     map[string]time.Time // a task is left alone until then
}

// Run reports until ctx ends.
func (r *Reporter) Run(ctx context.Context) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pass(ctx, time.Now())
		}
	}
}

func (r *Reporter) pass(ctx context.Context, now time.Time) {
	projects, err := r.Projects.List(ctx)
	if err != nil {
		slog.Warn("ticket report: listing the projects failed", "err", err)
		return
	}
	modes := map[string]string{}
	for _, p := range projects {
		modes[p.ID] = p.TicketUpdates
	}
	all, err := r.Reports.ListLinked(ctx)
	if err != nil {
		slog.Warn("ticket report: listing the tasks failed", "err", err)
		return
	}
	if r.next == nil {
		r.failures, r.next = map[string]int{}, map[string]time.Time{}
	}
	for _, t := range all {
		mode := tickets.UpdatesOff
		if t.ProjectID != nil {
			mode = modes[*t.ProjectID]
		}
		if ctx.Err() != nil || mode == tickets.UpdatesOff || now.Before(r.next[t.ID]) {
			continue
		}
		// Older work is not reported when the setting is turned on.
		if t.TicketReport == nil && !working(t) {
			continue
		}
		r.update(ctx, t, mode, all, now)
	}
}

// update takes t's ticket as far as t is.
func (r *Reporter) update(ctx context.Context, t *ent.Task, mode string, all []*ent.Task, now time.Time) {
	before := t.TicketReport
	s := &session{Reporter: r, task: t, now: now}
	if before != nil {
		s.report = *before
	}
	err := s.steps(ctx, mode, all)
	s.report.Error = ""
	if ctx.Err() != nil {
		return // Kontor is stopping
	}
	if err != nil {
		s.report.Error = sentence(err)
		n := r.failures[t.ID]
		r.failures[t.ID] = n + 1
		r.next[t.ID] = now.Add(min(interval<<min(n, 10), maxRetryWait))
		slog.Warn("ticket report: a ticket could not be updated", "taskID", t.ID, "ticket", t.TicketURL, "err", err)
	} else {
		delete(r.failures, t.ID)
	}
	if before == nil || *before != s.report {
		s.save(ctx)
	}
}

// session is one pass over one task.
type session struct {
	*Reporter
	task   *ent.Task
	now    time.Time
	report tickets.Report
	writer tracker.TicketWriter
}

func (s *session) steps(ctx context.Context, mode string, all []*ent.Task) error {
	rep, full := &s.report, mode == tickets.UpdatesFull
	if working(s.task) {
		if !full || rep.Started {
			return nil
		}
		return s.do(ctx, "started", tracker.TicketWriter.Start, func() { rep.Started = true })
	}
	if s.task.CurrentStage != "done" {
		return nil
	}

	merged, comment, err := s.mergedAs(ctx)
	if err != nil {
		return err
	}
	if merged == "" {
		return nil
	}
	if merged != rep.Merged {
		err := s.do(ctx, "merged", func(w tracker.TicketWriter, ctx context.Context) error {
			return w.Comment(ctx, comment, s.task.CreatedAt)
		}, func() { rep.Merged = merged })
		if err != nil {
			return err
		}
	}
	if !full || rep.Closed {
		return nil
	}
	if rep.Waiting = othersOpen(s.task, all); rep.Waiting {
		return nil
	}
	return s.do(ctx, "finished", tracker.TicketWriter.Finish, func() { rep.Closed = true })
}

// mergedAs names the merge of the task's work and what to say about it, or returns
// "" as long as there is none. On the way it reports the pull request.
func (s *session) mergedAs(ctx context.Context) (string, tracker.Comment, error) {
	rep := &s.report
	if l := taskwork.LandingOf(s.task); l != nil {
		if l.Kind != taskwork.KindMerged {
			return "", tracker.Comment{}, nil
		}
		// A branch that was merged before the click has no merge commit of its own.
		sha := cmp.Or(l.MergeSHA, l.HeadSHA)
		return sha, tracker.Comment{Text: "The work on this ticket was merged as commit " + sha + "."}, nil
	}
	recorded, _ := s.task.Metadata["pr_url"].(string)
	text := "The pull request for this ticket was merged:"
	switch recorded {
	case "", rep.Rejected:
		// shortcut: one that is reopened after it was closed is not read again.
		return "", tracker.Comment{}, nil
	case rep.Merged:
		return recorded, tracker.Comment{Text: text, URL: recorded}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	pr, err := s.PullRequest(ctx, s.task)
	if errors.Is(err, pipeline.ErrNoPullRequest) {
		return "", tracker.Comment{}, nil
	}
	if err != nil {
		return "", tracker.Comment{}, &unread{err}
	}
	s.next[s.task.ID] = s.now.Add(pullRequestInterval)
	if pr.URL != rep.PullRequest {
		err := s.do(ctx, "pull_request", func(w tracker.TicketWriter, ctx context.Context) error {
			return w.Comment(ctx, tracker.Comment{Text: "Kontor opened a pull request for this ticket:", URL: pr.URL}, s.task.CreatedAt)
		}, func() { rep.PullRequest = pr.URL })
		if err != nil {
			return "", tracker.Comment{}, err
		}
	}
	switch pr.State {
	case "merged":
		return pr.URL, tracker.Comment{Text: text, URL: pr.URL}, nil
	case "closed":
		rep.Rejected = pr.URL
	}
	return "", tracker.Comment{}, nil
}

// do takes one step in the ticket and stores it at once, so that no later failure
// or restart repeats it.
func (s *session) do(ctx context.Context, step string, act func(tracker.TicketWriter, context.Context) error, done func()) error {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	if s.writer == nil {
		w, err := s.Writer(ctx, s.task)
		if err != nil {
			return &refused{err}
		}
		s.writer = w
	}
	if err := act(s.writer, ctx); err != nil {
		return err
	}
	done()
	s.save(ctx)
	if err := s.Audit.RecordTaskAudit(context.WithoutCancel(ctx), s.task.ID, nil, repo.AuditActionTicketReport, "task:"+s.task.ID,
		map[string]any{"ticket": s.task.TicketURL, "step": step}); err != nil {
		slog.Warn("ticket report: audit write failed", "taskID", s.task.ID, "err", err)
	}
	return nil
}

func (s *session) save(ctx context.Context) {
	if err := s.Reports.Save(context.WithoutCancel(ctx), s.task, s.report); err != nil {
		slog.Warn("ticket report: saving failed", "taskID", s.task.ID, "err", err)
		return
	}
	s.Changed(s.task.ID)
}

// working reports whether agents are at work on t: from the first stage they run
// until the task ends.
func working(t *ent.Task) bool {
	switch t.CurrentStage {
	case "backlog", "ready", "on_hold":
		return false
	}
	return !pipeline.IsTerminalStage(t.CurrentStage)
}

// othersOpen reports whether another task still has work for t's ticket. A done
// one without a report is older than the reports, and nobody knows if it landed.
func othersOpen(t *ent.Task, all []*ent.Task) bool {
	for _, o := range all {
		if o.ID == t.ID || o.TicketURL != t.TicketURL || o.CurrentStage == "cancelled" || taskwork.LandingOf(o) != nil {
			continue
		}
		if o.CurrentStage != "done" {
			return true
		}
		if rep := o.TicketReport; rep != nil && rep.Merged == "" && rep.Rejected == "" {
			return true
		}
	}
	return false
}

// unread is a pull request that could not be read, refused a ticket that Kontor
// may not write to.
type (
	unread  struct{ error }
	refused struct{ error }
)

func (e *unread) Unwrap() error  { return e.error }
func (e *refused) Unwrap() error { return e.error }

// sentence says to the user what went wrong. What a server answered stays in the log.
func sentence(err error) string {
	var status *tracker.StatusError
	var pr *unread
	var no *refused
	switch {
	case errors.As(err, &status):
		return status.Message
	case errors.As(err, &pr):
		return "Kontor could not read the pull request: " + pr.Error()
	case errors.As(err, &no):
		return strings.ToUpper(no.Error()[:1]) + no.Error()[1:] + "."
	case errors.Is(err, tracker.ErrTrackerAuth):
		return "The account may not write to this ticket. Check its token and what the token may do."
	case errors.Is(err, tracker.ErrIssueNotFound):
		return "The ticket was not found."
	}
	return "The ticket could not be reached."
}
