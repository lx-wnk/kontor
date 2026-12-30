package tracker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const listTimeout = 15 * time.Second

// Links is what linking a task to its ticket needs. Without Tasks the route is
// not mounted.
type Links struct {
	Tasks repo.TaskRepo
	Audit repo.AuditEventRepo
	// Changed tells the open pages that the task changed.
	Changed func(taskID string)
}

// SetLinks enables PUT /api/tasks/{id}/ticket. Call it before Mount.
func (h *Handler) SetLinks(l Links) { h.links = l }

type ticketView struct {
	tracker.Ticket
	ConnectionID   string `json:"connectionId"`
	ConnectionName string `json:"connectionName"`
	// AllowedProjects are the projects a task for this ticket can be in; empty means any.
	AllowedProjects []string `json:"allowedProjects"`
}

type ticketFailure struct {
	ConnectionName string `json:"connectionName"`
	Message        string `json:"message"`
}

type ticketsResponse struct {
	// Configured is false while there is no Jira connection at all.
	Configured bool            `json:"configured"`
	Tickets    []ticketView    `json:"tickets"`
	More       bool            `json:"more"`
	Failures   []ticketFailure `json:"failures"`
}

// listTickets asks every Jira connection at once. One that fails is named in the
// answer and does not hide the tickets of the others.
func (h *Handler) listTickets(w http.ResponseWriter, r *http.Request) error {
	conns, err := h.jira.List(r.Context())
	if err != nil {
		return err
	}
	conns = slices.DeleteFunc(conns, func(c tracker.JiraConnection) bool { return c.Token == "" })
	q := tracker.TicketQuery{Everyone: r.URL.Query().Get("everyone") == "true", Text: r.URL.Query().Get("q")}

	type result struct {
		tickets []tracker.Ticket
		more    bool
		err     error
	}
	// A site that hangs must not hold back the others for long.
	ctx, cancel := context.WithTimeout(r.Context(), listTimeout)
	defer cancel()
	results := make([]result, len(conns))
	var wg sync.WaitGroup
	for i, c := range conns {
		wg.Go(func() {
			res := &results[i]
			res.tickets, res.more, res.err = tracker.NewJiraClient(c.BaseURL, c.Email, c.Token, h.httpCli).Search(ctx, q)
		})
	}
	wg.Wait()

	out := ticketsResponse{Configured: len(conns) > 0, Tickets: []ticketView{}, Failures: []ticketFailure{}}
	for i, res := range results {
		conn := jiraViewOf(conns[i])
		if res.err != nil {
			slog.Warn("tracker: listing tickets failed", "connection", conn.Name, "err", res.err)
			msg := "Jira could not be searched"
			if errors.Is(res.err, tracker.ErrTrackerAuth) {
				msg = "Jira rejected the email or token"
			}
			out.Failures = append(out.Failures, ticketFailure{ConnectionName: conn.Name, Message: msg})
			continue
		}
		out.More = out.More || res.more
		for _, t := range res.tickets {
			out.Tickets = append(out.Tickets, ticketView{
				Ticket: t, ConnectionID: conn.ID, ConnectionName: conn.Name, AllowedProjects: conn.AllowedProjects,
			})
		}
	}
	slices.SortStableFunc(out.Tickets, func(a, b ticketView) int {
		return cmp.Or(b.Updated.Compare(a.Updated), cmp.Compare(a.Key, b.Key))
	})
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

// linkTask ties a task to its ticket, or unties it when ref is empty. The ticket
// is read first, so a link always names one that exists and that this task's
// project may use.
func (h *Handler) linkTask(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		// Required, so that a body without it does not unlink.
		Ref          *string `json:"ref"`
		ConnectionID string  `json:"connectionId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Ref == nil {
		return apierr.NewAppError(http.StatusBadRequest, "ref is required")
	}
	id := chi.URLParam(r, "id")
	task, err := h.links.Tasks.GetByID(r.Context(), id)
	if ent.IsNotFound(err) {
		return apierr.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("tracker.linkTask: %w", err)
	}
	var link repo.TaskTicket
	if *body.Ref != "" {
		iss, err := h.fetchIssue(r.Context(), *body.Ref, task.ProjectID, body.ConnectionID)
		if err != nil {
			return fetchError(w, err)
		}
		link = repo.TaskTicket{URL: iss.URL, ConnectionID: iss.ConnectionID}
	}
	if _, err := h.links.Tasks.Update(r.Context(), id, repo.UpdateTaskInput{Ticket: &link}); err != nil {
		return fmt.Errorf("tracker.linkTask: %w", err)
	}
	origin := repo.UIAuditOrigin(auth.PayloadOrBypass(r.Context()).Sub)
	meta := origin.Metadata()
	meta["from"], meta["to"] = task.TicketURL, link.URL
	if err := h.links.Audit.RecordTaskAudit(r.Context(), id, origin.UserID, repo.AuditActionTaskTicket, "task:"+id, meta); err != nil {
		slog.Warn("tracker.linkTask: audit write failed", "taskID", id, "err", err)
	}
	h.links.Changed(id)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// TicketWriter returns what writes into t's ticket, if t's project may use the
// connection. Its errors are sentences for the user.
func (h *Handler) TicketWriter(ctx context.Context, t *ent.Task) (tracker.TicketWriter, error) {
	if !tracker.IsJiraRef(t.TicketURL) {
		cfg, err := h.loadConfig(ctx)
		if err != nil {
			return nil, err
		}
		if cfg.GitHubToken == "" {
			return nil, errors.New("configure the GitHub token in Settings › Integrations › Tracker")
		}
		return tracker.NewGitHubClient(cfg.GitHubToken, "", h.httpCli).Ticket(t.TicketURL)
	}
	all, err := h.jira.List(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := tracker.PickJira(t.TicketURL, all, t.ProjectID, t.TicketConnectionID)
	if err != nil {
		return nil, err
	}
	return conn.Ticket(t.TicketURL, h.httpCli)
}
