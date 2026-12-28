package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/update"
)

// Without a newer release there is nothing to install or cancel; both say so
// with a conflict instead of pretending to have started.
func TestApplyAndCancelRefuseWhenNothingCanRun(t *testing.T) {
	off := func() bool { return false }
	restarted := false
	h := New(update.New("0.1.0", off, off, func() string { return "" }), func(context.Context) error {
		restarted = true
		return nil
	})
	r := chi.NewRouter()
	h.Mount(r)
	for _, path := range []string{"/api/update/apply", "/api/update/cancel"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusConflict {
			t.Errorf("%s = %d %s, want 409", path, rec.Code, rec.Body)
		}
	}
	if restarted {
		t.Error("restarted without an update")
	}
}
