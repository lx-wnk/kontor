package intake_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	intakeapi "github.com/lx-wnk/kontor/server/internal/api/intake"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/intake"
	"github.com/lx-wnk/kontor/server/internal/pairing"
	"github.com/lx-wnk/kontor/server/internal/secretbox"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

func TestRules_OnlyAConfirmedBrowserMakesOne(t *testing.T) {
	bundle, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	c := bundle.Client
	box, err := secretbox.New(make([]byte, 32))
	require.NoError(t, err)
	_, err = c.Project.Create().SetID("p1").SetSlug("shop").SetName("Shop").Save(t.Context())
	require.NoError(t, err)
	jira := tracker.JiraConnections{Resources: repo.NewResourceRepo(c), Secrets: repo.NewApplicationSecretRepo(c, box)}
	conn, err := jira.Create(t.Context(), tracker.NewJiraConnection("ACME", "https://acme.example", "a@b.c", "tok-secret", nil))
	require.NoError(t, err)
	svc := intake.New(intake.Deps{Settings: repo.NewAppSettingRepo(c), Projects: repo.NewProjectRepo(c), Apps: repo.NewMCPApplicationRepo(c), Jira: jira})
	r := chi.NewRouter()
	intakeapi.NewHandler(svc).Mount(r)

	do := func(method, path, body string, confirmed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if confirmed {
			req = req.WithContext(pairing.WithConfirmed(req.Context()))
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	rule := `{"id":"x","userId":"someone","enabled":true,"kind":"jira","sourceId":"` + conn.ID + `","projectId":"p1"}`

	require.Equal(t, http.StatusUnauthorized, do("POST", "/api/intake/rules", rule, false).Code)
	require.Equal(t, http.StatusBadRequest, do("POST", "/api/intake/rules", `{"kind":"jira"}`, true).Code)
	require.Equal(t, http.StatusOK, do("POST", "/api/intake/rules", rule, true).Code)
	rules, err := svc.List(t.Context())
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.NotEqual(t, "x", rules[0].ID)
	require.NotEqual(t, "someone", rules[0].UserID)

	path := "/api/intake/rules/" + rules[0].ID
	require.Equal(t, http.StatusUnauthorized, do("PATCH", path, rule, false).Code)
	require.Equal(t, http.StatusNotFound, do("PATCH", "/api/intake/rules/gone", rule, true).Code)
	list := do("GET", "/api/intake", "", false)
	require.Contains(t, list.Body.String(), `"checkedAt":null`)
	require.NotContains(t, list.Body.String(), "tok-secret")
	require.Equal(t, http.StatusNoContent, do("DELETE", path, "", false).Code)
}
