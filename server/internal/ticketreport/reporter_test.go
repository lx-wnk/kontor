package ticketreport

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/db/tickets"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const prURL = "https://github.com/o/r/pull/3"

type fixture struct {
	*Reporter
	t       *testing.T
	client  *ent.Client
	tasks   repo.TaskRepo
	project string
	now     time.Time
	written []string // what reached the ticket
	fail    error
	prState string
	prReads int
}

func (f *fixture) act(what string) error {
	if f.fail != nil {
		return f.fail
	}
	f.written = append(f.written, what)
	return nil
}

func (f *fixture) Comment(_ context.Context, c tracker.Comment, _ time.Time) error {
	return f.act(c.String())
}
func (f *fixture) Start(context.Context) error  { return f.act("start") }
func (f *fixture) Finish(context.Context) error { return f.act("finish") }

func setup(t *testing.T, mode string) *fixture {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	projects := repo.NewProjectRepo(bundle.Client)
	p, err := projects.Create(t.Context(), "P", "p", nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	f := &fixture{t: t, client: bundle.Client, tasks: repo.NewTaskRepo(bundle.Client), project: p.ID, now: time.Now(), prState: "open"}
	f.Reporter = &Reporter{
		Reports: repo.NewTicketReportRepo(bundle.Client), Projects: projects, Audit: repo.NewAuditEventRepo(bundle.Client),
		Writer: func(context.Context, *ent.Task) (tracker.TicketWriter, error) { return f, nil },
		PullRequest: func(context.Context, *ent.Task) (*pipeline.PullRequest, error) {
			f.prReads++
			return &pipeline.PullRequest{URL: prURL, State: f.prState}, nil
		},
		Changed: func(string) {},
	}
	f.mode(mode)
	return f
}

func (f *fixture) mode(mode string) {
	_, err := repo.NewProjectRepo(f.client).SetTicketUpdates(f.t.Context(), f.project, mode)
	require.NoError(f.t, err)
}

func (f *fixture) task(slug, stage string) string {
	task, err := f.tasks.Create(f.t.Context(), repo.CreateTaskInput{Slug: slug, Title: slug, Cwd: "/x", CurrentStage: stage, Priority: "medium", ProjectID: &f.project})
	require.NoError(f.t, err)
	f.edit(task.ID, repo.UpdateTaskInput{Ticket: &repo.TaskTicket{URL: "https://github.com/o/r/issues/7"}})
	return task.ID
}

func (f *fixture) edit(id string, in repo.UpdateTaskInput) {
	_, err := f.tasks.Update(f.t.Context(), id, in)
	require.NoError(f.t, err)
}

func (f *fixture) move(id, stage string, metadata map[string]any) {
	f.edit(id, repo.UpdateTaskInput{CurrentStage: &stage, Metadata: metadata})
}

// after runs a pass that much later and returns what it wrote into the ticket.
func (f *fixture) after(d time.Duration) []string {
	f.now = f.now.Add(d)
	f.written = nil
	f.pass(f.t.Context(), f.now)
	return f.written
}

func (f *fixture) report(id string) *tickets.Report {
	task, err := f.tasks.GetByID(f.t.Context(), id)
	require.NoError(f.t, err)
	return task.TicketReport
}

func merged(sha string) map[string]any {
	sha = strings.Repeat(sha, 40)
	return map[string]any{taskwork.LandingKey: taskwork.Landing{Kind: taskwork.KindMerged, Branch: "b", Target: "main", BaseSHA: sha, HeadSHA: sha, MergeSHA: sha, At: time.Now()}}
}

func TestPullRequest_FromStartToMerge(t *testing.T) {
	f := setup(t, tickets.UpdatesFull)
	id := f.task("a", "backlog")
	require.Empty(t, f.after(time.Minute))

	f.move(id, "implementation", nil)
	require.Equal(t, []string{"start"}, f.after(time.Minute))
	require.Empty(t, f.after(time.Minute))

	f.move(id, "done", map[string]any{"pr_url": prURL})
	require.Equal(t, []string{"Kontor opened a pull request for this ticket: " + prURL}, f.after(time.Minute))
	f.prState = "merged"
	require.Empty(t, f.after(time.Minute), "GitHub is asked only every few minutes")
	require.Equal(t, 1, f.prReads)
	require.Equal(t, []string{"The pull request for this ticket was merged: " + prURL, "finish"}, f.after(pullRequestInterval))
	require.Empty(t, f.after(time.Hour))
	require.Equal(t, 2, f.prReads, "a merged one is not asked again")
	require.Equal(t, &tickets.Report{Started: true, PullRequest: prURL, Merged: prURL, Closed: true}, f.report(id))

	events, err := repo.NewAuditEventRepo(f.client).ListForTask(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, events, 4)
}

func TestCommentsOnly_LeavesTheStatus(t *testing.T) {
	f := setup(t, tickets.UpdatesComments)
	id := f.task("a", "implementation")
	require.Empty(t, f.after(time.Minute))
	f.move(id, "done", merged("a"))
	require.Equal(t, []string{"The work on this ticket was merged as commit " + strings.Repeat("a", 40) + "."}, f.after(time.Minute))
	require.Empty(t, f.after(time.Minute))
}

func TestOff_AndOlderWork_WriteNothing(t *testing.T) {
	f := setup(t, tickets.UpdatesOff)
	id := f.task("a", "implementation")
	require.Empty(t, f.after(time.Minute))
	f.move(id, "done", merged("a"))
	f.mode(tickets.UpdatesFull)
	require.Empty(t, f.after(time.Minute), "it was finished before the setting was turned on")
	require.Nil(t, f.report(id))
}

func TestTicketStaysOpenForItsOtherTask(t *testing.T) {
	f := setup(t, tickets.UpdatesFull)
	f.task("older", "done")
	a, b := f.task("a", "implementation"), f.task("b", "implementation")
	f.after(time.Minute)
	f.move(a, "done", merged("a"))
	require.NotContains(t, f.after(time.Minute), "finish")
	require.True(t, f.report(a).Waiting)
	require.Empty(t, f.after(time.Minute))
	f.move(b, "cancelled", nil)
	require.Equal(t, []string{"finish"}, f.after(time.Minute))
	require.False(t, f.report(a).Waiting)
}

func TestFailure_IsShownAndTriedAgain(t *testing.T) {
	f := setup(t, tickets.UpdatesFull)
	id := f.task("a", "implementation")
	f.fail = errors.Join(tracker.ErrTrackerAuth)
	f.after(time.Minute)
	require.Contains(t, f.report(id).Error, "may not write")
	f.after(time.Minute)
	f.fail = nil
	require.Empty(t, f.after(time.Minute), "it waits longer after the second failure")
	require.Equal(t, []string{"start"}, f.after(2*time.Minute))
	require.Equal(t, &tickets.Report{Started: true}, f.report(id))
}

func TestRelinking_StartsOver(t *testing.T) {
	f := setup(t, tickets.UpdatesFull)
	id := f.task("a", "implementation")
	f.after(time.Minute)
	stale, err := f.tasks.GetByID(t.Context(), id)
	require.NoError(t, err)
	f.edit(id, repo.UpdateTaskInput{Ticket: &repo.TaskTicket{URL: "https://github.com/o/r/issues/8"}})
	require.NoError(t, f.Reports.Save(t.Context(), stale, tickets.Report{Closed: true}))
	require.Nil(t, f.report(id), "a late report of the old ticket is dropped")
	require.Equal(t, []string{"start"}, f.after(time.Minute))
}
