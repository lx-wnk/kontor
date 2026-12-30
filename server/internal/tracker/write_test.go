package tracker_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/tracker"
)

// site answers GETs from pages and records every write as "METHOD path body".
func site(t *testing.T, pages map[string]string) (url string, writes *[]string) {
	t.Helper()
	writes = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			*writes = append(*writes, r.Method+" "+r.URL.Path+" "+string(body))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		page, ok := pages[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, writes
}

const issue = "/rest/api/3/issue/AB-1"

func jiraTicket(t *testing.T, url, start, done string) tracker.TicketWriter {
	t.Helper()
	conn := tracker.NewJiraConnection("J", url, "u@example.com", "tok", nil)
	conn.StartStatus, conn.DoneStatus = start, done
	w, err := conn.Ticket(url+"/browse/AB-1", http.DefaultClient)
	require.NoError(t, err)
	return w
}

func TestJiraStatus(t *testing.T) {
	const offered = `{"transitions":[
		{"id":"1","to":{"name":"In Arbeit","statusCategory":{"key":"indeterminate"}}},
		{"id":"2","to":{"name":"QA","statusCategory":{"key":"indeterminate"}}},
		{"id":"3","to":{"name":"Fertig","statusCategory":{"key":"done"}}},
		{"id":"4","to":{"name":"Fertig","statusCategory":{"key":"done"}}},
		{"id":"5","isAvailable":false,"to":{"name":"Verworfen","statusCategory":{"key":"done"}}}]}`
	for name, tc := range map[string]struct {
		category, start, done string
		finish                bool
		id, says              string
	}{
		"the only done status":           {category: "indeterminate", finish: true, id: "3"},
		"several fit, so none is taken":  {category: "new", says: "In Arbeit, QA"},
		"the named one":                  {category: "new", start: "in arbeit", id: "1"},
		"after the merge to QA":          {category: "indeterminate", done: "QA", finish: true, id: "2"},
		"a name that Jira does not have": {category: "new", start: "Doing", says: `"Doing"`},
		"somebody started already":       {category: "indeterminate"},
		"somebody finished already":      {category: "done", done: "QA", finish: true},
	} {
		t.Run(name, func(t *testing.T) {
			url, writes := site(t, map[string]string{
				issue:                  `{"fields":{"status":{"name":"Now","statusCategory":{"key":"` + tc.category + `"}}}}`,
				issue + "/transitions": offered,
			})
			ticket := jiraTicket(t, url, tc.start, tc.done)
			act := ticket.Start
			if tc.finish {
				act = ticket.Finish
			}
			err := act(context.Background())
			if tc.says != "" {
				var status *tracker.StatusError
				require.ErrorAs(t, err, &status)
				require.Contains(t, status.Message, tc.says)
			} else {
				require.NoError(t, err)
			}
			if tc.id == "" {
				require.Empty(t, *writes)
				return
			}
			require.Equal(t, []string{"POST " + issue + `/transitions {"transition":{"id":"` + tc.id + `"}}`}, *writes)
		})
	}
}

func TestComment_IsNotRepeated(t *testing.T) {
	c := tracker.Comment{Text: "It was merged:", URL: "https://github.com/o/r/pull/3"}
	pages := map[string]string{issue + "/comment": `{"comments":[]}`, "/repos/o/r/issues/7/comments": `[]`}
	url, writes := site(t, pages)
	github, err := tracker.NewGitHubClientWithBase(url, "tok", "", http.DefaultClient).Ticket("https://github.com/o/r/issues/7")
	require.NoError(t, err)
	jira := jiraTicket(t, url, "", "")

	require.NoError(t, jira.Comment(context.Background(), c, time.Now()))
	require.NoError(t, github.Comment(context.Background(), c, time.Now()))
	require.Len(t, *writes, 2)
	require.Contains(t, (*writes)[1], `/repos/o/r/issues/7/comments {"body":"It was merged: https://github.com/o/r/pull/3"}`)

	// What Jira got is what it answers with the next time.
	var sent struct{ Body json.RawMessage }
	require.NoError(t, json.Unmarshal([]byte((*writes)[0][strings.Index((*writes)[0], "{"):]), &sent))
	pages[issue+"/comment"] = `{"comments":[{"body":` + string(sent.Body) + `}]}`
	pages["/repos/o/r/issues/7/comments"] = `[{"body":"It was merged: https://github.com/o/r/pull/3"}]`
	require.NoError(t, jira.Comment(context.Background(), c, time.Now()))
	require.NoError(t, github.Comment(context.Background(), c, time.Now()))
	require.Len(t, *writes, 2)

	// Another task's pull request, whose number only begins the same.
	for page, body := range pages {
		pages[page] = strings.ReplaceAll(body, "/pull/3", "/pull/31")
	}
	require.NoError(t, jira.Comment(context.Background(), c, time.Now()))
	require.NoError(t, github.Comment(context.Background(), c, time.Now()))
	require.Len(t, *writes, 4)
}

func TestGitHubFinish(t *testing.T) {
	for state, want := range map[string][]string{
		"open":   {`PATCH /repos/o/r/issues/7 {"state":"closed","state_reason":"completed"}`},
		"closed": {},
	} {
		url, writes := site(t, map[string]string{"/repos/o/r/issues/7": `{"state":"` + state + `"}`})
		w, err := tracker.NewGitHubClientWithBase(url, "tok", "", http.DefaultClient).Ticket("o/r#7")
		require.NoError(t, err)
		require.NoError(t, w.Finish(context.Background()))
		require.Equal(t, want, *writes, state)
	}
}
