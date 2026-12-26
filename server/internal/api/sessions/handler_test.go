// Package sessions_test provides smoke tests for the sessions HTTP handlers.
package sessions_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/lx-wnk/kontor/server/internal/api/sessions"
)

// TestSessionsList_DoesNotPanic is a smoke test that the List handler does not panic
// and returns a valid HTTP status code.
func TestSessionsList_DoesNotPanic(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	rec := httptest.NewRecorder()

	// A failing process scan must not cost the user the list.
	sessions.List(func(context.Context) (map[string]bool, error) { return nil, errors.New("ps failed") })(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}
