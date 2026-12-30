package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api"
)

func TestSPAHandler_FallsBackToIndexButNotForTheAPI(t *testing.T) {
	h := api.NewSPAHandler(fstest.MapFS{
		"index.html":    {Data: []byte("app")},
		"assets/app.js": {Data: []byte("js")},
	})
	for path, want := range map[string]struct {
		code int
		body string
	}{
		"/":                    {http.StatusOK, "app"},
		"/fleet/one":           {http.StatusOK, "app"},
		"/assets":              {http.StatusOK, "app"},
		"/assets/app.js":       {http.StatusOK, "js"},
		"/assets/gone.js":      {http.StatusNotFound, "404 page not found\n"},
		"/api/calendar/agenda": {http.StatusNotFound, "404 page not found\n"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, want.code, rec.Code, path)
		require.Equal(t, want.body, rec.Body.String(), path)
	}
}
