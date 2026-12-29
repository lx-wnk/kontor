// Package calendar serves the user's appointments and where they come from. It is
// mounted only without a login: the calendars belong to whoever runs Kontor.
package calendar

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/calendar"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

// agendaDays is today and tomorrow.
const agendaDays = 2

// Handler serves /api/calendar.
type Handler struct{ service *calendar.Service }

// NewHandler builds a Handler.
func NewHandler(service *calendar.Service) *Handler { return &Handler{service: service} }

// Mount registers the routes on r.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/calendar/agenda", apierr.ErrorMiddleware(h.agenda))
	r.Get("/api/calendar/sources", apierr.ErrorMiddleware(h.sources))
	r.Post("/api/calendar/mac/connect", apierr.ErrorMiddleware(h.connectMac))
	r.Post("/api/calendar/feeds", apierr.ErrorMiddleware(h.addFeed))
	r.Delete("/api/calendar/feeds/{id}", apierr.ErrorMiddleware(h.removeFeed))
}

// agenda takes the zone of the browser: the server can run in a container that has none.
func (h *Handler) agenda(w http.ResponseWriter, r *http.Request) error {
	loc := time.Local
	if tz := r.URL.Query().Get("tz"); tz != "" {
		var err error
		if loc, err = time.LoadLocation(tz); err != nil {
			return apierr.NewAppError(http.StatusBadRequest, "tz: unknown time zone")
		}
	}
	y, m, d := time.Now().In(loc).Date()
	agenda, err := h.service.Agenda(r.Context(), time.Date(y, m, d, 0, 0, 0, 0, loc), time.Date(y, m, d+agendaDays, 0, 0, 0, 0, loc), loc)
	if err != nil {
		return userError(err)
	}
	return reply(w, agenda)
}

func (h *Handler) sources(w http.ResponseWriter, r *http.Request) error {
	sources, err := h.service.Sources(r.Context())
	if err != nil {
		return userError(err)
	}
	return reply(w, sources)
}

func (h *Handler) connectMac(w http.ResponseWriter, r *http.Request) error {
	if err := h.service.ConnectMac(r.Context()); err != nil {
		return userError(err)
	}
	return h.sources(w, r)
}

func (h *Handler) addFeed(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	if err := h.service.AddFeed(r.Context(), body.Name, body.URL); err != nil {
		return userError(err)
	}
	return h.sources(w, r)
}

func (h *Handler) removeFeed(w http.ResponseWriter, r *http.Request) error {
	if err := h.service.RemoveFeed(r.Context(), chi.URLParam(r, "id")); err != nil {
		return userError(err)
	}
	return h.sources(w, r)
}

func userError(err error) error {
	if input := (calendar.InputError{}); errors.As(err, &input) {
		return apierr.NewAppError(http.StatusBadRequest, input.Error())
	}
	if errors.Is(err, settings.ErrNoSecretBox) {
		return apierr.NewAppError(http.StatusServiceUnavailable, "Calendar links are stored encrypted, and this Kontor has no key for that.")
	}
	return err
}

func reply(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}
