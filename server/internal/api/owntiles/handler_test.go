package owntiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/owntiles"
	"github.com/lx-wnk/kontor/server/internal/pairing"
)

type memRepo map[string]string

func (m memRepo) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memRepo) Set(_ context.Context, k, v string) error           { m[k] = v; return nil }
func (m memRepo) ListAll(context.Context) (map[string]string, error) { return m, nil }

func TestHandler(t *testing.T) {
	store := owntiles.NewStore(memRepo{}, nil)
	tile, err := store.Propose(t.Context(), "todo", owntiles.Draft{Title: "To do", HTML: "<p>a\u200bb</p>"})
	require.NoError(t, err)
	h := NewHandler(store, func() bool { return true })
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Frame-Options", "DENY")
			next.ServeHTTP(w, r)
		})
	})
	h.Mount(r)
	gate := pairing.NewHandler(pairing.New(filepath.Join(t.TempDir(), "secret"), "1"), false)
	h.MountDecisions(r.With(gate.Require))
	do := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	base := "/api/own-tiles/todo/versions/" + tile.Versions[0].ID

	frame := do(http.MethodGet, base+"/frame")
	csp := frame.Header().Get("Content-Security-Policy")
	assert.Contains(t, csp, "sandbox allow-scripts;", "an origin of its own, also when opened directly")
	assert.NotContains(t, csp, "allow-same-origin")
	assert.Contains(t, csp, "default-src 'none'")
	assert.Empty(t, frame.Header().Get("X-Frame-Options"))
	assert.Contains(t, csp, "script-src 'sha256-", "only the page's own script runs in it")
	assert.NotContains(t, csp, "script-src 'unsafe-inline'")
	assert.Contains(t, frame.Body.String(), `>"\u003cp\u003ea`, "the code is a string in the page, not a part of it")
	assert.NotContains(t, frame.Body.String(), "<p>a")

	assert.Contains(t, do(http.MethodGet, base).Body.String(), `\\u{200b}`, "hidden characters are written out for the reader")
	assert.NotContains(t, do(http.MethodGet, "/api/own-tiles").Body.String(), "<p>")

	// The session has a shell: without a paired browser nothing is approved or deleted.
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPost, base+"/approve").Code)
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPost, "/api/own-tiles/todo/delete").Code)
	now, err := store.Get(t.Context(), "todo")
	require.NoError(t, err)
	assert.Empty(t, now.Active)

	assert.Equal(t, http.StatusNoContent, do(http.MethodPost, base+"/discard").Code)
	assert.Equal(t, http.StatusNotFound, do(http.MethodGet, base+"/frame").Code)
}
