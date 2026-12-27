package notifications

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"

	"github.com/lx-wnk/kontor/server/internal/notify"
)

func TestStatusAndTest(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(notify.New(notify.Options{Channels: []notify.Channel{
		{Name: "desktop", Unavailable: func() string { return "no desktop" }},
		{Name: "webhook", Send: func(context.Context, notify.Message) error { return errors.New("HTTP 404") }},
	}})).Mount(r)
	call := func(method, path, body string) (int, string) {
		rr := httptest.NewRecorder()
		r.ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rr.Code, rr.Body.String()
	}

	code, body := call(http.MethodPost, "/api/notifications/test", `{"channel":"webhook"}`)
	assert.Equal(t, http.StatusOK, code, "a failed delivery is a result")
	assert.Contains(t, body, `"ok":false,"error":"HTTP 404"`)

	_, body = call(http.MethodGet, "/api/notifications", "")
	assert.Contains(t, body, `{"channel":"desktop","unavailable":"no desktop"}`)
	assert.Contains(t, body, `"error":"HTTP 404"`)

	for _, bad := range []string{`{"channel":"email"}`, `{}`, `nonsense`} {
		code, _ = call(http.MethodPost, "/api/notifications/test", bad)
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}
