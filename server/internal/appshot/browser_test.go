package appshot_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/appshot"
)

func TestTake(t *testing.T) {
	browser, err := appshot.FindBrowser()
	if err != nil {
		t.Skip(err)
	}
	var drawn atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<script>location.href = '/app'</script>`))
	})
	mux.HandleFunc("/app", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<script>setTimeout(() => fetch('/drawn'), 300)</script>`))
	})
	mux.HandleFunc("/drawn", func(http.ResponseWriter, *http.Request) { drawn.Store(true) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	img, err := appshot.Take(t.Context(), browser, os.Environ(), srv.URL)
	require.NoError(t, err)
	require.Equal(t, "image/webp", http.DetectContentType(img))
	require.True(t, drawn.Load(), "it follows the page to where it goes on and waits for what comes after loading")

	srv.Close()
	_, err = appshot.Take(t.Context(), browser, os.Environ(), srv.URL)
	require.ErrorContains(t, err, "ERR_CONNECTION_REFUSED")
}
