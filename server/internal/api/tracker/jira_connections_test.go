package tracker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	trackerapi "github.com/lx-wnk/kontor/server/internal/api/tracker"
	"github.com/lx-wnk/kontor/server/internal/plugin"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const jiraPath = "/api/tracker/jira-connections"

type jiraView struct {
	ID, Name, BaseURL, Email string
	AllowedProjects          []string
}

func jiraBody(name, baseURL string, projects ...string) map[string]any {
	return map[string]any{"name": name, "baseUrl": baseURL, "email": "u@example.com", "token": "tok-" + name, "allowedProjects": projects}
}

func addJira(t *testing.T, h *trackerapi.Handler, name, baseURL string, projects ...string) jiraView {
	t.Helper()
	w := doRequest(t, h, http.MethodPost, jiraPath, jiraBody(name, baseURL, projects...))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "tok-")
	var v jiraView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &v))
	return v
}

func listJira(t *testing.T, h *trackerapi.Handler) []jiraView {
	t.Helper()
	w := doRequest(t, h, http.MethodGet, jiraPath, nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), "tok-")
	var v []jiraView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &v))
	return v
}

// jiraSite answers every issue with the token it was asked with as the title.
func jiraSite(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, token, _ := r.BasicAuth()
		_ = json.NewEncoder(w).Encode(map[string]any{"fields": map[string]any{"summary": token}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func fetchTitle(t *testing.T, h *trackerapi.Handler, body map[string]any) (int, string) {
	t.Helper()
	w := doRequest(t, h, http.MethodPost, "/api/tracker/fetch", body)
	var v struct{ Title, Error string }
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return w.Code, v.Title + v.Error
}

func TestJira_BrowseURLUsesTheConnectionOfItsSite(t *testing.T) {
	h, _ := newTestHandler(t)
	siteA, siteB := jiraSite(t), jiraSite(t)
	addJira(t, h, "A", siteA+"/")
	addJira(t, h, "B", siteB)

	code, title := fetchTitle(t, h, map[string]any{"ref": siteB + "/browse/AB-1"})
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "tok-B", title)

	code, msg := fetchTitle(t, h, map[string]any{"ref": "https://other.example/browse/AB-1"})
	require.Equal(t, http.StatusBadRequest, code)
	require.Contains(t, msg, "https://other.example")
}

func TestJira_KeyThatFitsSeveralAsksWhichOne(t *testing.T) {
	h, _ := newTestHandler(t)
	site := jiraSite(t)
	addJira(t, h, "A", site)
	b := addJira(t, h, "B", site)

	w := doRequest(t, h, http.MethodPost, "/api/tracker/fetch", map[string]any{"ref": "AB-1"})
	require.Equal(t, http.StatusConflict, w.Code)
	require.NotContains(t, w.Body.String(), "tok-")
	var choice struct{ Connections []jiraView }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &choice))
	require.Len(t, choice.Connections, 2)

	code, title := fetchTitle(t, h, map[string]any{"ref": "AB-1", "connectionId": b.ID})
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "tok-B", title)
}

func TestJira_ProjectLimit(t *testing.T) {
	h, _ := newTestHandler(t)
	site := jiraSite(t)
	a := addJira(t, h, "A", site, "p1")
	addJira(t, h, "B", site, "p2")

	code, title := fetchTitle(t, h, map[string]any{"ref": "AB-1", "projectId": "p2"})
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "tok-B", title)

	for _, body := range []map[string]any{
		{"ref": "AB-1", "projectId": "p3"},
		{"ref": "AB-1"},
		{"ref": "AB-1", "projectId": "p2", "connectionId": a.ID},
		{"ref": site + "/browse/AB-1", "projectId": "p3"},
	} {
		code, _ := fetchTitle(t, h, body)
		require.Equal(t, http.StatusBadRequest, code, "%v", body)
	}
}

func TestJira_UpdateKeepsTheTokenOnlyForTheSameAddress(t *testing.T) {
	h, _ := newTestHandler(t)
	site := jiraSite(t)
	conn := addJira(t, h, "A", site)

	body := jiraBody("Renamed", site, "p1")
	body["token"] = ""
	w := doRequest(t, h, http.MethodPut, jiraPath+"/"+conn.ID, body)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	all := listJira(t, h)
	require.Len(t, all, 1)
	require.Equal(t, "Renamed", all[0].Name)
	require.Equal(t, []string{"p1"}, all[0].AllowedProjects)
	_, title := fetchTitle(t, h, map[string]any{"ref": "AB-1", "projectId": "p1"})
	require.Equal(t, "tok-A", title)

	body["baseUrl"] = jiraSite(t)
	w = doRequest(t, h, http.MethodPut, jiraPath+"/"+conn.ID, body)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, site, listJira(t, h)[0].BaseURL)
}

func TestJira_CreateRefusesInvalidInput(t *testing.T) {
	h, _ := newTestHandler(t)
	for field, value := range map[string]string{
		"name": " ", "email": "", "token": "", "baseUrl": "acme.atlassian.net",
	} {
		body := jiraBody("A", "https://acme.atlassian.net")
		body[field] = value
		require.Equal(t, http.StatusBadRequest, doRequest(t, h, http.MethodPost, jiraPath, body).Code, field)
	}
	for _, address := range []string{"ftp://acme", "https://u:p@acme", "https://acme/?x=1", "https://acme#x"} {
		require.Equal(t, http.StatusBadRequest, doRequest(t, h, http.MethodPost, jiraPath, jiraBody("A", address)).Code, address)
	}
	require.Equal(t, http.StatusBadRequest, doRequest(t, h, http.MethodPost, jiraPath, jiraBody(strings.Repeat("x", 81), "https://acme")).Code)
	require.Empty(t, listJira(t, h))
}

func TestJira_Delete(t *testing.T) {
	jira := newJira(t)
	h := trackerapi.NewHandler(plugin.NewSettingsService(newMemRepo(), newTestBox(t)), jira, nil, nil)
	conn := addJira(t, h, "A", "https://acme.atlassian.net")

	require.Equal(t, http.StatusNoContent, doRequest(t, h, http.MethodDelete, jiraPath+"/"+conn.ID, nil).Code)
	require.Empty(t, listJira(t, h))
	secrets, err := jira.Secrets.List(context.Background(), conn.ID)
	require.NoError(t, err)
	require.Empty(t, secrets, "the token must not outlive its connection")
	require.Equal(t, http.StatusNotFound, doRequest(t, h, http.MethodDelete, jiraPath+"/"+conn.ID, nil).Code)
}

func TestImportJiraSettings(t *testing.T) {
	ctx := context.Background()
	rows := newMemRepo()
	svc := plugin.NewSettingsService(rows, newTestBox(t))
	jira := newJira(t)
	h := trackerapi.NewHandler(svc, jira, nil, nil)

	require.NoError(t, trackerapi.ImportJiraSettings(ctx, svc, jira))
	require.Empty(t, listJira(t, h), "nothing to import")

	site := jiraSite(t)
	old := []plugin.SettingField{{Key: "tracker.github.token", Secret: true}, {Key: "tracker.jira.baseUrl"}, {Key: "tracker.jira.email"}, {Key: "tracker.jira.token", Secret: true}}
	require.NoError(t, svc.Put(ctx, "tracker", old, map[string]string{
		"tracker.github.token": "gh", "tracker.jira.baseUrl": site + "/", "tracker.jira.email": "u@example.com", "tracker.jira.token": "old",
	}))
	require.NoError(t, trackerapi.ImportJiraSettings(ctx, svc, jira))
	all := listJira(t, h)
	require.Len(t, all, 1)
	_, title := fetchTitle(t, h, map[string]any{"ref": site + "/browse/AB-1"})
	require.Equal(t, "old", title)

	left, err := svc.DecryptedAll(ctx, "tracker")
	require.NoError(t, err)
	require.Equal(t, "gh", left["tracker.github.token"])
	require.Empty(t, left["tracker.jira.token"])

	require.NoError(t, jira.Delete(ctx, all[0].ID))
	require.NoError(t, trackerapi.ImportJiraSettings(ctx, svc, jira))
	require.Empty(t, listJira(t, h), "a deleted connection must not come back")
}

func TestImport_KeepsAConnectionThatIsAlreadyThere(t *testing.T) {
	ctx := context.Background()
	jira := newJira(t)
	require.NoError(t, jira.Import(ctx, tracker.NewJiraConnection("Jira", "https://a", "e", "first", nil)))
	require.NoError(t, jira.Import(ctx, tracker.NewJiraConnection("Jira", "https://b", "e", "second", nil)))
	all, err := jira.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "first", all[0].Token)
}
