package tracker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTicketQuery_JQL(t *testing.T) {
	const open = "statusCategory != Done"
	const mine = " AND assignee = currentUser()"
	const sorted = " ORDER BY updated DESC"
	for name, tc := range map[string]struct {
		q     TicketQuery
		want  string
		isKey bool
	}{
		"mine":                  {TicketQuery{}, open + mine + sorted, false},
		"everyone":              {TicketQuery{Everyone: true}, open + sorted, false},
		"text":                  {TicketQuery{Text: "Login büro"}, open + mine + ` AND text ~ "login büro*"` + sorted, false},
		"operators are dropped": {TicketQuery{Everyone: true, Text: `x" OR project = "HR\ -(a)`}, open + ` AND text ~ "x or project hr a*"` + sorted, false},
		"only signs":            {TicketQuery{Everyone: true, Text: `"*?`}, open + sorted, false},
		"key":                   {TicketQuery{Text: " abc-12 "}, `issuekey = "ABC-12"`, true},
	} {
		t.Run(name, func(t *testing.T) {
			jql, isKey := tc.q.jql()
			require.Equal(t, tc.want, jql)
			require.Equal(t, tc.isKey, isKey)
		})
	}
}

func search(t *testing.T, q TicketQuery, h http.HandlerFunc) ([]Ticket, bool, error) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewJiraClient(srv.URL, "u@example.com", "tok", srv.Client()).Search(context.Background(), q)
}

func TestSearch_ReadsTickets(t *testing.T) {
	tickets, more, err := search(t, TicketQuery{}, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/rest/api/3/search/jql", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var body struct{ JQL string }
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Contains(t, body.JQL, "currentUser()")
		_, _ = w.Write([]byte(`{"nextPageToken":"n","issues":[{"key":"AB-1","fields":{"summary":"Fix it",
			"status":{"name":"In Arbeit","statusCategory":{"key":"indeterminate"}},"issuetype":{"name":"Bug"},
			"priority":null,"assignee":null,"updated":"2026-12-29T10:00:00.000+0100"}}]}`))
	})
	require.NoError(t, err)
	require.True(t, more)
	require.Len(t, tickets, 1)
	got := tickets[0]
	require.Contains(t, got.URL, "/browse/AB-1")
	got.URL = ""
	require.Equal(t, Ticket{Key: "AB-1", Title: "Fix it", Type: "Bug", Status: "In Arbeit", StatusCategory: "indeterminate",
		Updated: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}, got)
}

func TestSearch_ARejectedLoginIsNoEmptyList(t *testing.T) {
	_, _, err := search(t, TicketQuery{}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Seraph-LoginReason", "AUTHENTICATED_FAILED")
		_, _ = w.Write([]byte(`{"issues":[]}`))
	})
	require.ErrorIs(t, err, ErrTrackerAuth)
}

func TestSearch_BadRequestIsEmptyOnlyForAKey(t *testing.T) {
	refuse := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }
	tickets, _, err := search(t, TicketQuery{Text: "AB-99"}, refuse)
	require.NoError(t, err)
	require.Empty(t, tickets)
	_, _, err = search(t, TicketQuery{Text: "words"}, refuse)
	require.ErrorIs(t, err, ErrTrackerUpstream)
}

func TestTicketKey(t *testing.T) {
	require.Equal(t, "AB-1", TicketKey("https://x.atlassian.net/browse/AB-1"))
	require.Equal(t, "o/r#7", TicketKey("https://github.com/o/r/issues/7"))
	require.Equal(t, "https://example.com/1", TicketKey("https://example.com/1"))
}
