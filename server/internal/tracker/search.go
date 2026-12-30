package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// maxTickets is how many tickets one connection contributes to a list.
const maxTickets = 50

// jiraTime is how Jira writes a time; its zone has no colon, so it is not RFC 3339.
const jiraTime = "2006-01-02T15:04:05.000-0700"

var errJiraBadRequest = errors.New("HTTP 400")

// Ticket is one row of the ticket list.
type Ticket struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Type   string `json:"type"`
	Status string `json:"status"`
	// StatusCategory is Jira's own grouping: new, indeterminate or done.
	StatusCategory string    `json:"statusCategory"`
	Priority       string    `json:"priority"`
	Assignee       string    `json:"assignee"`
	Updated        time.Time `json:"updated"`
}

// TicketQuery says which tickets to list.
type TicketQuery struct {
	// Everyone also lists open tickets that are not assigned to the account.
	Everyone bool
	Text     string
}

// jql never contains what the user typed as it is: of the text only letters and
// digits are left, because any other character can be an operator of the search.
// A ticket key finds that ticket, whoever has it and whether it is done or not.
func (q TicketQuery) jql() (jql string, isKey bool) {
	if key := strings.ToUpper(strings.TrimSpace(q.Text)); jiraKeyRe.MatchString(key) {
		return `issuekey = "` + key + `"`, true
	}
	clauses := []string{"statusCategory != Done"}
	if !q.Everyone {
		clauses = append(clauses, "assignee = currentUser()")
	}
	// Lower case, because AND, OR and NOT are operators.
	words := strings.FieldsFunc(strings.ToLower(q.Text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > 0 {
		clauses = append(clauses, `text ~ "`+strings.Join(words, " ")+`*"`)
	}
	return strings.Join(clauses, " AND ") + " ORDER BY updated DESC", false
}

// Search lists tickets, the most recently changed first. more says that there
// are further ones than were returned.
func (j *JiraClient) Search(ctx context.Context, q TicketQuery) (tickets []Ticket, more bool, err error) {
	jql, isKey := q.jql()
	body, err := json.Marshal(map[string]any{
		"jql":        jql,
		"maxResults": maxTickets,
		"fields":     []string{"summary", "status", "issuetype", "priority", "assignee", "updated"},
	})
	if err != nil {
		return nil, false, err
	}
	type named struct {
		Name string `json:"name"`
	}
	var page struct {
		NextPageToken string `json:"nextPageToken"`
		Issues        []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary string `json:"summary"`
				Status  struct {
					Name     string `json:"name"`
					Category struct {
						Key string `json:"key"`
					} `json:"statusCategory"`
				} `json:"status"`
				Type     named `json:"issuetype"`
				Priority named `json:"priority"`
				Assignee struct {
					DisplayName string `json:"displayName"`
				} `json:"assignee"`
				Updated string `json:"updated"`
			} `json:"fields"`
		} `json:"issues"`
	}
	err = j.do(ctx, http.MethodPost, "/search/jql", bytes.NewReader(body), &page)
	if isKey && errors.Is(err, errJiraBadRequest) {
		return nil, false, nil // how Jira says that there is no such key
	}
	if err != nil {
		return nil, false, err
	}
	for _, is := range page.Issues {
		f := is.Fields
		updated, _ := time.Parse(jiraTime, f.Updated)
		tickets = append(tickets, Ticket{
			Key: is.Key, Title: f.Summary, URL: j.browseURL(is.Key), Type: f.Type.Name,
			Status: f.Status.Name, StatusCategory: f.Status.Category.Key,
			Priority: f.Priority.Name, Assignee: f.Assignee.DisplayName, Updated: updated.UTC(),
		})
	}
	return tickets, page.NextPageToken != "", nil
}
