package admin_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/admin"
	"github.com/lx-wnk/kontor/server/internal/auth"
)

const testAdminJWTSecret = "test-sp8-admin-secret"

// TestRestart_UnauthenticatedIsRejected: with auth enabled, no token means no
// restart. That it also takes the admin role is the router's, see
// TestRouter_AdminRoutes.
func TestRestart_UnauthenticatedIsRejected(t *testing.T) {
	h := admin.New(fakeValidator{}, "reexec", &fakeRestarter{}, func() { t.Fatal("must not trigger") })

	r := chi.NewRouter()
	r.Use(auth.RequireAuth(testAdminJWTSecret))
	h.Mount(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/admin/restart", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestRestart_BypassModeAllowsAnyRequest documents the loopback single-user
// mode, where no JWT middleware is mounted at all.
func TestRestart_BypassModeAllowsAnyRequest(t *testing.T) {
	triggered := make(chan struct{}, 1)
	h := admin.New(fakeValidator{}, "reexec", &fakeRestarter{}, func() { triggered <- struct{}{} })

	r := chi.NewRouter()
	h.Mount(r)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/admin/restart", nil))
	require.Equal(t, http.StatusAccepted, rec.Code)
	select {
	case <-triggered:
	default:
		t.Fatal("trigger must fire in bypass mode")
	}
}
