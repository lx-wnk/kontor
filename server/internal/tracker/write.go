package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Comment is one sentence that Kontor writes into a ticket. URL becomes a link
// and may be empty.
type Comment struct{ Text, URL string }

func (c Comment) String() string { return strings.TrimSpace(c.Text + " " + c.URL) }

// TicketWriter changes one ticket. Every method can be repeated: what the ticket
// says already is not written again.
type TicketWriter interface {
	// Comment looks for the same comment from since on before it writes.
	Comment(ctx context.Context, c Comment, since time.Time) error
	// Start says that the work on a ticket nobody has started yet has begun.
	Start(ctx context.Context) error
	// Finish moves the ticket on after its work was merged.
	Finish(ctx context.Context) error
}

// StatusError says that the ticket's status could not be changed and what to do.
type StatusError struct{ Message string }

func (e *StatusError) Error() string { return e.Message }

// Jira's own grouping of statuses, the same in every language and workflow.
const (
	categoryNew        = "new"
	categoryInProgress = "indeterminate"
	categoryDone       = "done"
)

type jiraTicket struct {
	client *JiraClient
	key    string
	// The statuses the user named; empty means the only one of the category.
	startStatus, doneStatus string
}

// Ticket returns the writer for the ticket at ref, a key or browse URL.
func (c JiraConnection) Ticket(ref string, client *http.Client) (TicketWriter, error) {
	j := NewJiraClient(c.BaseURL, c.Email, c.Token, client)
	key, err := j.parseRef(ref)
	if err != nil {
		return nil, err
	}
	return jiraTicket{client: j, key: key, startStatus: c.StartStatus, doneStatus: c.DoneStatus}, nil
}

func (t jiraTicket) Comment(ctx context.Context, c Comment, _ time.Time) error {
	path := "/issue/" + t.key + "/comment"
	var page struct {
		Comments []struct {
			Body json.RawMessage `json:"body"`
		} `json:"comments"`
	}
	if err := t.client.do(ctx, http.MethodGet, path+"?orderBy=-created&maxResults=100", nil, &page); err != nil {
		return err
	}
	for _, old := range page.Comments {
		if body := string(old.Body); strings.Contains(body, c.Text) && strings.Contains(body, c.URL+`"`) { // up to the quote: /pull/3 is not /pull/31
			return nil
		}
	}
	type node = map[string]any
	content := []node{{"type": "text", "text": c.Text}}
	if c.URL != "" {
		content = []node{
			{"type": "text", "text": c.Text + " "},
			{"type": "text", "text": c.URL, "marks": []node{{"type": "link", "attrs": node{"href": c.URL}}}},
		}
	}
	return t.client.send(ctx, path, node{"body": node{
		"type": "doc", "version": 1, "content": []node{{"type": "paragraph", "content": content}},
	}})
}

func (t jiraTicket) Start(ctx context.Context) error {
	return t.move(ctx, categoryInProgress, t.startStatus, "Status when Kontor starts")
}

func (t jiraTicket) Finish(ctx context.Context) error {
	return t.move(ctx, categoryDone, t.doneStatus, "Status after the merge")
}

type jiraStatus struct {
	Name     string `json:"name"`
	Category struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

// move takes the ticket to the status called name, or to the only one of category
// that Jira offers. It never guesses between several: "Done" and "Won't do" are
// both done.
func (t jiraTicket) move(ctx context.Context, category, name, field string) error {
	var issue struct {
		Fields struct {
			Status jiraStatus `json:"status"`
		} `json:"fields"`
	}
	if err := t.client.do(ctx, http.MethodGet, "/issue/"+t.key+"?fields=status", nil, &issue); err != nil {
		return err
	}
	now := issue.Fields.Status
	if now.Category.Key == categoryDone || strings.EqualFold(now.Name, name) ||
		category == categoryInProgress && now.Category.Key != categoryNew {
		return nil // people have moved it on already
	}
	path := "/issue/" + t.key + "/transitions"
	var offered struct {
		Transitions []struct {
			ID        string     `json:"id"`
			Available *bool      `json:"isAvailable"`
			To        jiraStatus `json:"to"`
		} `json:"transitions"`
	}
	if err := t.client.do(ctx, http.MethodGet, path, nil, &offered); err != nil {
		return err
	}
	id := ""
	var names, all []string
	for _, tr := range offered.Transitions {
		if tr.Available != nil && !*tr.Available {
			continue
		}
		if !slices.Contains(all, tr.To.Name) {
			all = append(all, tr.To.Name)
		}
		fits := tr.To.Category.Key == category
		if name != "" {
			fits = strings.EqualFold(tr.To.Name, name)
		}
		// Two ways into the same status are one choice.
		if fits && !slices.Contains(names, tr.To.Name) {
			id = tr.ID
			names = append(names, tr.To.Name)
		}
	}
	switch {
	case len(all) == 0:
		return &StatusError{fmt.Sprintf("Jira offers no change from the status %q. The account may lack the permission to change it.", now.Name)}
	case len(names) == 0 && name != "":
		return &StatusError{fmt.Sprintf("Jira offers no change from %q to %q, only to %s.", now.Name, name, strings.Join(all, ", "))}
	case len(names) == 0:
		return &StatusError{fmt.Sprintf("Jira offers only %s from the status %q. Enter yours under \"%s\" in the Jira connection.", strings.Join(all, ", "), now.Name, field)}
	case len(names) > 1:
		return &StatusError{fmt.Sprintf("Several statuses fit: %s. Enter yours under \"%s\" in the Jira connection.", strings.Join(names, ", "), field)}
	}
	err := t.client.send(ctx, path, map[string]any{"transition": map[string]string{"id": id}})
	if errors.Is(err, errJiraBadRequest) {
		return &StatusError{fmt.Sprintf("Jira refused the change to %q. It may ask for a field, such as a resolution.", names[0])}
	}
	return err
}

func (j *JiraClient) send(ctx context.Context, path string, body any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return j.do(ctx, http.MethodPost, path, bytes.NewReader(raw), nil)
}

type gitHubTicket struct {
	client *GitHubClient
	path   string // repos/owner/name/issues/12
}

// Ticket returns the writer for the issue at ref.
func (g *GitHubClient) Ticket(ref string) (TicketWriter, error) {
	owner, repo, num, err := g.parseRef(ref)
	if err != nil {
		return nil, err
	}
	return gitHubTicket{client: g, path: fmt.Sprintf("repos/%s/%s/issues/%d", owner, repo, num)}, nil
}

func (t gitHubTicket) Comment(ctx context.Context, c Comment, since time.Time) error {
	var old []struct {
		Body string `json:"body"`
	}
	// shortcut: the first 100 comments since then, page through them when issues get more.
	query := url.Values{"per_page": {"100"}, "since": {since.UTC().Format(time.RFC3339)}}
	if err := t.client.do(ctx, http.MethodGet, t.path+"/comments?"+query.Encode(), nil, &old); err != nil {
		return err
	}
	for _, o := range old {
		if strings.TrimSpace(o.Body) == c.String() {
			return nil
		}
	}
	return t.client.do(ctx, http.MethodPost, t.path+"/comments", map[string]string{"body": c.String()}, nil)
}

// Start does nothing: an issue on GitHub is only open or closed.
func (t gitHubTicket) Start(context.Context) error { return nil }

func (t gitHubTicket) Finish(ctx context.Context) error {
	var issue struct {
		State string `json:"state"`
	}
	if err := t.client.do(ctx, http.MethodGet, t.path, nil, &issue); err != nil {
		return err
	}
	if issue.State == "closed" {
		return nil // also when it was closed as not planned
	}
	return t.client.do(ctx, http.MethodPatch, t.path, map[string]string{"state": "closed", "state_reason": "completed"}, nil)
}

// do calls GitHub's REST API at path and decodes the answer into out, unless nil.
func (g *GitHubClient) do(ctx context.Context, method, path string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.apiBase()+"/"+path, payload)
	if err != nil {
		return fmt.Errorf("%w: build request: %s", ErrTrackerUpstream, err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrTrackerUpstream, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: HTTP %d", ErrTrackerAuth, resp.StatusCode)
	case http.StatusNotFound:
		return ErrIssueNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: HTTP %d", ErrTrackerUpstream, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: decode: %s", ErrTrackerUpstream, err)
	}
	return nil
}
