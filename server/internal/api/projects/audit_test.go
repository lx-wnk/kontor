package projects

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestProjectWritesLeaveAnAuditEvent(t *testing.T) {
	h := newTestHandler(t, true)
	r := chi.NewRouter()
	h.Mount(r)
	do := func(method, path, body string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Less(t, rec.Code, 300, rec.Body.String())
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	id := do("POST", "/api/projects", `{"name":"Web","slug":"web"}`)["id"].(string)
	base := "/api/projects/" + id
	do("PATCH", base, `{"name":"Web 2","setupCommand":"npm ci --token=hunter2","slug":"web"}`)
	do("PATCH", base, `{"name":"Web 2"}`) // changes nothing, so it leaves no event
	folder := do("POST", base+"/folders", `{"path":"/tmp/web"}`)["id"].(string)
	do("PATCH", base+"/folders/"+folder, `{"label":"main"}`)
	do("DELETE", base+"/folders/"+folder, "")
	do("DELETE", base, "")

	events, err := h.audit.List(context.Background(), repo.AuditEventFilters{})
	require.NoError(t, err)
	type entry struct {
		action string
		fields any
	}
	var got []entry
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		require.Equal(t, "project:"+id, e.Target)
		require.Nil(t, e.TaskID)
		require.NotNil(t, e.UserID)
		require.Equal(t, "web", e.Metadata["slug"])
		require.Equal(t, repo.AuditSourceUI, e.Metadata["source"])
		require.NotContains(t, e.Metadata, "setup_command")
		got = append(got, entry{e.Action, e.Metadata["fields"]})
	}
	folders := []any{"folders"}
	require.ElementsMatch(t, []entry{
		{"project_created", nil},
		{"project_updated", []any{"name", "setup_command"}},
		{"project_updated", folders},
		{"project_updated", folders},
		{"project_updated", folders},
		{"project_deleted", nil},
	}, got)
}
