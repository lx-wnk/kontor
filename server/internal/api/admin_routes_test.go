package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/admin"
	apiapplications "github.com/lx-wnk/kontor/server/internal/api/applications"
	"github.com/lx-wnk/kontor/server/internal/api/owntiles"
	settingsapi "github.com/lx-wnk/kontor/server/internal/api/settings"
	"github.com/lx-wnk/kontor/server/internal/api/updates"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

type memSettings map[string]string

func (m memSettings) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memSettings) Set(_ context.Context, k, v string) error                { m[k] = v; return nil }
func (m memSettings) ListAll(context.Context) (map[string]string, error)      { return m, nil }
func (m memSettings) SetSecret(context.Context, string, string, string) error { return nil }
func (m memSettings) GetSecret(context.Context, string) (string, string, bool, error) {
	return "", "", false, nil
}

// The router decides who is an admin, so this drives the real one with a login.
func TestRouter_AdminRoutes(t *testing.T) {
	const secret = "test-secret-minimum-32-characters-x"
	deps := bypassRouterDeps(t)
	deps.Config.BypassAuth = false
	deps.Config.JWTSecret = secret
	svc := settings.New(memSettings{}, nil)
	require.NoError(t, svc.Load(t.Context()))
	deps.SettingsHandler = settingsapi.NewHandler(svc)
	// Never reached by the requests below: the gate answers first.
	deps.AdminHandler = &admin.Handler{}
	deps.UpdatesHandler = &updates.Handler{}
	deps.ApplicationsHandler = &apiapplications.Handler{}
	deps.OwnTilesHandler = &owntiles.Handler{}
	for _, login := range []string{"first", "second"} {
		_, err := deps.UserRepo.Upsert(t.Context(), repo.ProviderUserInfo{ID: login, Login: login})
		require.NoError(t, err)
	}
	require.NoError(t, deps.UserRepo.EnsureAdmin(t.Context()))
	router := NewRouter(deps)

	do := func(user, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		token, err := auth.SignJWT(auth.JWTPayload{Sub: user, Login: user}, secret, 3600)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:13120"
		req.Header.Set("Origin", "http://127.0.0.1:13120")
		req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	for _, route := range []string{
		"POST /api/spawners", "PATCH /api/spawners/x", "POST /api/spawners/x/default", "DELETE /api/spawners/x",
		"PATCH /api/settings/auth.mode", "PATCH /api/settings/git.allowPush", "PATCH /api/settings/unknown",
		"POST /api/grants", "DELETE /api/grants/x",
		"POST /api/applications", "POST /api/applications/import", "PATCH /api/applications/x", "PUT /api/applications/x/secrets/Y",
		"POST /api/plugins/discover", "POST /api/plugins/x/activate", "PUT /api/plugins/x/settings",
		"POST /api/update/apply", "POST /api/admin/restart",
		"POST /api/own-tiles/x/off", "POST /api/own-tiles/x/versions/y/approve", "POST /api/own-tiles/x/delete",
		"GET /api/users", "PATCH /api/users/second",
	} {
		method, path, _ := strings.Cut(route, " ")
		rec := do("second", method, path, `{"isAdmin":true,"value":"x"}`)
		require.Equal(t, http.StatusForbidden, rec.Code, route)
		require.Contains(t, rec.Body.String(), "admin role", route)
	}

	// Reading, and the setting that is everyone's, need no role.
	require.Equal(t, http.StatusOK, do("second", "GET", "/api/spawners", "").Code)
	require.Equal(t, http.StatusOK, do("second", "GET", "/api/settings", "").Code)
	require.Equal(t, http.StatusOK, do("second", "GET", "/api/grants", "").Code)
	require.Equal(t, http.StatusOK, do("second", "PATCH", "/api/settings/workspace.layout", `{"value":""}`).Code)

	require.Equal(t, http.StatusOK, do("first", "PATCH", "/api/settings/git.allowPush", `{"value":"true"}`).Code)
	require.Equal(t, http.StatusBadRequest, do("first", "POST", "/api/spawners", `{}`).Code)
	require.Equal(t, http.StatusBadRequest, do("first", "POST", "/api/grants", `{}`).Code)
	require.Contains(t, do("first", "GET", "/api/me", "").Body.String(), `"isAdmin":true`)
	require.Contains(t, do("second", "GET", "/api/me", "").Body.String(), `"isAdmin":false`)

	// The role is given and taken without a new sign-in, and never to nobody.
	require.Equal(t, http.StatusConflict, do("first", "PATCH", "/api/users/first", `{"isAdmin":false}`).Code)
	require.Equal(t, http.StatusNotFound, do("first", "PATCH", "/api/users/nobody", `{"isAdmin":true}`).Code)
	require.Equal(t, http.StatusBadRequest, do("first", "PATCH", "/api/users/second", `{}`).Code)
	require.Equal(t, http.StatusOK, do("first", "PATCH", "/api/users/second", `{"isAdmin":true}`).Code)
	require.Equal(t, http.StatusOK, do("second", "PATCH", "/api/users/first", `{"isAdmin":false}`).Code)
	require.Equal(t, http.StatusForbidden, do("first", "PATCH", "/api/settings/git.allowPush", `{"value":"true"}`).Code)
	require.Equal(t, http.StatusOK, do("second", "GET", "/api/users", "").Code)
}
