package tracker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	trackerapi "github.com/lx-wnk/kontor/server/internal/api/tracker"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func searchSite(t *testing.T, status int, key, updated string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"issues": []any{map[string]any{
			"key": key, "fields": map[string]any{"summary": "About " + key, "updated": updated},
		}}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTickets_OneFailingConnectionDoesNotHideTheOthers(t *testing.T) {
	h, _ := newTestHandler(t)
	var out struct {
		Configured bool
		Tickets    []struct {
			Key, ConnectionID string
			AllowedProjects   []string
		}
		Failures []struct{ ConnectionName, Message string }
	}
	list := func() {
		w := doRequest(t, h, http.MethodGet, "/api/tracker/jira-tickets", nil)
		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "tok-")
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	list()
	require.False(t, out.Configured)

	addJira(t, h, "Old", searchSite(t, 200, "AA-1", "2026-12-01T10:00:00.000+0000"))
	fresh := addJira(t, h, "Fresh", searchSite(t, 200, "BB-1", "2026-12-02T10:00:00.000+0000"), "p1")
	addJira(t, h, "Locked", searchSite(t, 401, "", ""))
	list()
	require.True(t, out.Configured)
	require.Len(t, out.Tickets, 2)
	require.Equal(t, "BB-1", out.Tickets[0].Key, "the latest change comes first")
	require.Equal(t, fresh.ID, out.Tickets[0].ConnectionID)
	require.Equal(t, []string{"p1"}, out.Tickets[0].AllowedProjects)
	require.Len(t, out.Failures, 1)
	require.Equal(t, "Locked", out.Failures[0].ConnectionName)
}

func TestLinkTask(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	tasks := repo.NewTaskRepo(bundle.Client)
	project := "p1"
	task, err := tasks.Create(context.Background(), repo.CreateTaskInput{Slug: "s", Title: "t", Cwd: "/x", CurrentStage: "backlog", Priority: "medium", ProjectID: &project})
	require.NoError(t, err)

	h, _ := newTestHandler(t)
	var changed []string
	h.SetLinks(trackerapi.Links{Tasks: tasks, Audit: repo.NewAuditEventRepo(bundle.Client), Changed: func(id string) { changed = append(changed, id) }})
	site := jiraSite(t)
	a := addJira(t, h, "A", site)
	addJira(t, h, "B", site)
	other := addJira(t, h, "Other", site, "p2")

	path := "/api/tasks/" + task.ID + "/ticket"
	put := func(body map[string]any) int { return doRequest(t, h, http.MethodPut, path, body).Code }
	stored := func() [2]string {
		got, err := tasks.GetByID(context.Background(), task.ID)
		require.NoError(t, err)
		return [2]string{got.TicketURL, got.TicketConnectionID}
	}

	require.Equal(t, http.StatusConflict, put(map[string]any{"ref": "AB-1"}), "A and B both fit")
	require.Equal(t, http.StatusBadRequest, put(map[string]any{"ref": "AB-1", "connectionId": other.ID}), "limited to another project")
	require.Equal(t, [2]string{}, stored())
	require.Empty(t, changed)

	require.Equal(t, http.StatusNoContent, put(map[string]any{"ref": "AB-1", "connectionId": a.ID}))
	require.Equal(t, [2]string{site + "/browse/AB-1", a.ID}, stored())
	require.Equal(t, []string{task.ID}, changed)

	require.Equal(t, http.StatusBadRequest, put(map[string]any{}), "a body without ref must not unlink")
	require.Equal(t, http.StatusNoContent, put(map[string]any{"ref": ""}))
	require.Equal(t, [2]string{}, stored())

	require.Equal(t, http.StatusNotFound, doRequest(t, h, http.MethodPut, "/api/tasks/nope/ticket", map[string]any{"ref": ""}).Code)
}

// The link is no permission: a connection limited to other projects writes nothing.
func TestTicketWriter_KeepsToTheLimits(t *testing.T) {
	h, _ := newTestHandler(t)
	site := jiraSite(t)
	conn := addJira(t, h, "A", site, "p1")
	for project, ok := range map[string]bool{"p1": true, "p2": false} {
		_, err := h.TicketWriter(t.Context(), &ent.Task{ProjectID: &project, TicketURL: site + "/browse/AB-1", TicketConnectionID: conn.ID})
		require.Equal(t, ok, err == nil, "%s: %v", project, err)
	}
	_, err := h.TicketWriter(t.Context(), &ent.Task{TicketURL: "https://github.com/o/r/issues/7"})
	require.ErrorContains(t, err, "GitHub token")
}
