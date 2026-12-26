// Package notifications serves the state of the notification channels. The
// switches themselves are the notify.* settings.
package notifications

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/notify"
)

// Handler serves /api/notifications.
type Handler struct{ sender *notify.Sender }

// NewHandler builds a Handler.
func NewHandler(sender *notify.Sender) *Handler { return &Handler{sender: sender} }

// Mount registers the routes on r, inside the protected group.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/notifications", apierr.ErrorMiddleware(h.status))
	r.Post("/api/notifications/test", apierr.ErrorMiddleware(h.test))
}

func (h *Handler) status(w http.ResponseWriter, _ *http.Request) error {
	return reply(w, h.sender.Status())
}

// test answers 200 with the outcome: a channel that failed is a result, not a server error.
func (h *Handler) test(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Channel string `json:"channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	result, ok := h.sender.Test(r.Context(), body.Channel)
	if !ok {
		return apierr.NewAppError(http.StatusBadRequest, "unknown channel")
	}
	return reply(w, result)
}

func reply(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}
