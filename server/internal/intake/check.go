package intake

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const (
	// shortcut: of more new mails than this between two checks the oldest are
	// not looked at; page through the folder once someone needs that.
	maxNewMails = 500
	// ticketOverlap is looked at again, because Jira's search lags behind.
	ticketOverlap = 10 * time.Minute
	maxKnown      = 5000
	maxTasks      = 100
)

var errFull = errors.New("intake: too many tasks wait")

// checker is one check of one rule.
type checker struct {
	s     *Service
	rule  Rule
	state State
}

// save stores the state unless the user changed or removed the rule meanwhile.
func (c *checker) save(ctx context.Context) error {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	rules, err := c.s.load(ctx)
	if err != nil {
		return err
	}
	i := indexOf(rules, c.rule.ID)
	if i < 0 || rules[i].Rule != c.rule {
		return errRuleChanged
	}
	rules[i].State = c.state
	return c.s.store(ctx, rules)
}

func (c *checker) mail(ctx context.Context) error {
	app, err := c.s.d.Apps.GetByResourceID(ctx, c.rule.SourceID)
	if ent.IsNotFound(err) {
		return userError("The mailbox is gone. Choose another one or remove the rule.")
	}
	if err != nil {
		return err
	}
	// Checked every time: the limit may be younger than the rule.
	limits := mcpapps.LimitsOf(app)
	if !limits.AllowsProject(&c.rule.ProjectID) {
		return userError("The mailbox is no longer allowed for this project.")
	}
	box, err := c.s.d.OpenInbox(ctx, c.rule.SourceID, c.rule.Account, c.rule.Folder)
	if err != nil {
		return errors.Join(userError("The mailbox could not be opened. Check it under Applications."), err)
	}
	defer box.Close()
	status, err := box.Status(ctx)
	if err != nil {
		return errors.Join(userError("The folder could not be read. Check the folder and the account of the rule."), err)
	}
	// Another validity means that the server numbered the folder anew.
	if !c.state.Ready || c.state.Mail.Validity != status.Validity {
		c.state.Ready, c.state.Mail = true, status
		return nil
	}
	if status.Next <= c.state.Mail.Next {
		return nil
	}
	mails, err := box.Latest(ctx, int(min(status.Next-c.state.Mail.Next, maxNewMails)))
	if err != nil {
		return errors.Join(userError("The new mails could not be read."), err)
	}
	slices.SortFunc(mails, func(a, b mailapproval.InboxMail) int { return cmp.Compare(a.UID, b.UID) })
	for _, m := range mails {
		if m.UID < c.state.Mail.Next || m.UID >= status.Next || !c.matches(m) {
			continue
		}
		text, err := box.Text(ctx, m.UID, maxText)
		if ctx.Err() != nil {
			return err
		}
		if err != nil {
			// The folder answers, so it is this mail. It must not hold up the others.
			slog.Warn("intake: mail not readable", "rule", c.rule.ID, "err", err)
			text = "(Kontor could not read the text of this mail. Open it in your mail program.)"
		}
		ref := fmt.Sprintf("%s/%s/%s/%d/%d", c.rule.SourceID, c.rule.Account, c.rule.Folder, status.Validity, m.UID)
		task := NewTask{
			Slug:        "mail-" + hash(ref),
			Title:       cmp.Or(titleOf(m.Subject), "Mail without a subject"),
			Description: describeMail(app.ServerName, m, text),
		}
		if len(limits.Spawners) > 0 {
			// The text of a limited mailbox stays with the spawners that may use it.
			task.SpawnerID = limits.Spawners[0]
		}
		if err := c.create(ctx, task); err != nil {
			return c.full(err)
		}
		c.state.Mail.Next = m.UID + 1
		if err := c.save(ctx); err != nil {
			return err
		}
	}
	c.state.Mail.Next = status.Next
	return nil
}

func (c *checker) matches(m mailapproval.InboxMail) bool {
	return contains(addressOf(m.From), c.rule.From) && contains(m.Subject, c.rule.Subject)
}

func contains(s, part string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(part))
}

// addressOf leaves out the display name, which anyone can fill with another
// address. The address itself can be forged too; no rule is a proof of the sender.
func addressOf(from string) string {
	if a, err := mail.ParseAddress(from); err == nil {
		return a.Address
	}
	if i := strings.LastIndex(from, "<"); i >= 0 {
		return strings.TrimSuffix(from[i+1:], ">")
	}
	return from
}

func (c *checker) jira(ctx context.Context) error {
	conns, err := c.s.d.Jira.List(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(conns, func(conn tracker.JiraConnection) bool { return conn.ID == c.rule.SourceID })
	if i < 0 {
		return userError("The Jira connection is gone. Choose another one or remove the rule.")
	}
	conn := conns[i]
	if !conn.Limits().AllowsProject(&c.rule.ProjectID) {
		return userError("The Jira connection is no longer allowed for this project.")
	}
	client := tracker.NewJiraClient(conn.BaseURL, conn.Email, conn.Token, c.s.d.HTTP)
	started := c.s.now().UTC()
	q := tracker.OpenQuery{Everyone: c.rule.Everyone, Project: c.rule.JiraProject}
	if c.state.Ready {
		q.Minutes = int(math.Ceil((started.Sub(c.state.Since) + ticketOverlap).Minutes()))
	} else if q.Everyone {
		q.Minutes = int(ticketOverlap.Minutes())
	}
	tickets, err := client.Open(ctx, q)
	if errors.Is(err, tracker.ErrTrackerAuth) {
		return errors.Join(userError("Jira rejected the email or token."), err)
	}
	if err != nil {
		return errors.Join(userError("Jira could not be searched. Check the Jira project of the rule."), err)
	}
	known := make(map[string]bool, len(c.state.Known))
	for _, key := range c.state.Known {
		known[key] = true
	}
	for _, t := range tickets {
		if known[t.Key] {
			continue
		}
		if c.state.Ready {
			if err := c.ticket(ctx, client, t); err != nil {
				return c.full(err)
			}
		}
		c.state.Known = append(c.state.Known, t.Key)
		if c.state.Ready {
			if err := c.save(ctx); err != nil {
				return err
			}
		}
	}
	if n := len(c.state.Known); n > maxKnown {
		c.state.Known = c.state.Known[n-maxKnown:]
	}
	c.state.Ready, c.state.Since = true, started
	return nil
}

func (c *checker) ticket(ctx context.Context, client *tracker.JiraClient, t tracker.Ticket) error {
	// The user may have made a task for it by hand.
	tasks, err := c.s.d.Tasks.ListForUser(ctx, "", true)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(tasks, func(task *ent.Task) bool { return task.TicketURL == t.URL }) {
		return nil
	}
	issue, err := client.FetchIssue(ctx, t.Key)
	if errors.Is(err, tracker.ErrIssueNotFound) || errors.Is(err, tracker.ErrBadRef) {
		slog.Warn("intake: ticket skipped", "rule", c.rule.ID, "err", err)
		return nil
	}
	if err != nil {
		return errors.Join(userError("A new ticket could not be read from Jira."), err)
	}
	return c.create(ctx, NewTask{
		Slug:        strings.ToLower(t.Key) + "-" + hash(c.rule.SourceID+"/"+t.Key),
		Title:       cmp.Or(titleOf(issue.Title), t.Key),
		Description: describeTicket(issue),
		Ticket:      repo.TaskTicket{URL: issue.URL, ConnectionID: c.rule.SourceID},
	})
}

// create makes the task, or finds the one an interrupted check made: the slug
// follows from the mail or ticket.
func (c *checker) create(ctx context.Context, t NewTask) error {
	id := ""
	existing, err := c.s.d.Tasks.GetBySlug(ctx, t.Slug)
	switch {
	case err == nil:
		id = existing.ID
	case !ent.IsNotFound(err):
		return err
	default:
		if err := c.room(ctx); err != nil {
			return err
		}
		folders, err := c.s.d.Folders.Suggest(ctx, c.rule.ProjectID)
		if err != nil {
			return err
		}
		if len(folders) == 0 {
			return userError("The project has no folder, so no task can be made in it.")
		}
		t.Cwd, t.ProjectID, t.UserID = folders[0].Path, c.rule.ProjectID, c.rule.UserID
		if id, err = c.s.d.Create(ctx, t); err != nil {
			return errors.Join(userError("The task could not be created."), err)
		}
	}
	if !slices.Contains(c.state.Tasks, id) {
		c.state.Tasks = append(c.state.Tasks, id)
	}
	if n := len(c.state.Tasks); n > maxTasks {
		c.state.Tasks = c.state.Tasks[n-maxTasks:]
	}
	return nil
}

// room answers errFull while maxWaiting tasks of the rule are in the backlog.
func (c *checker) room(ctx context.Context) error {
	tasks, err := c.s.d.Tasks.ListByIDs(ctx, c.state.Tasks)
	if err != nil {
		return err
	}
	waiting := 0
	for _, t := range tasks {
		if t.CurrentStage == "backlog" {
			waiting++
		}
	}
	if waiting >= maxWaiting {
		return errFull
	}
	return nil
}

// full turns errFull into a note on the rule. The next check goes on from here.
func (c *checker) full(err error) error {
	if errors.Is(err, errFull) {
		c.state.Waiting = true
		return nil
	}
	return err
}

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:10] }
