package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/secretbox"
	settingssvc "github.com/lx-wnk/kontor/server/internal/settings"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

// Handler serves the DB-backed settings registry.
type Handler struct {
	svc         *settingssvc.Service
	changes     *settingssvc.Changes
	broadcaster *sse.TypedBroadcaster[sse.SettingsEvent]
}

// NewHandler builds the settings Handler.
func NewHandler(svc *settingssvc.Service) *Handler {
	b := sse.NewTypedBroadcaster[sse.SettingsEvent](sse.NewBroadcaster())
	return &Handler{
		svc:         svc,
		broadcaster: b,
		changes: settingssvc.NewChanges(svc, func(c settingssvc.Change) {
			b.Broadcast(sse.SettingsEvent{Type: sse.SettingChanged, Change: newChangeView(c)})
		}),
	}
}

// Changes is what the MCP tools change settings through, so that every browser hears of it.
func (h *Handler) Changes() *settingssvc.Changes { return h.changes }

// AnnounceTile tells every browser that an own tile changed. proposed is true
// when the session handed in a version that waits for the user.
func (h *Handler) AnnounceTile(id, title string, proposed bool) {
	h.broadcaster.Broadcast(sse.SettingsEvent{Type: sse.OwnTileChanged, Tile: map[string]any{"id": id, "title": title, "proposed": proposed}})
}

// Topic puts changed settings on the combined stream.
func (h *Handler) Topic() sse.Topic {
	return sse.Topic{Name: sse.TopicSettings, Source: h.broadcaster}
}

// MountRead registers the read-only settings route on r.
func (h *Handler) MountRead(r chi.Router) {
	r.Get("/api/settings", apierr.ErrorMiddleware(h.list))
	r.Get("/api/settings/changes", apierr.ErrorMiddleware(h.listChanges))
}

// MountWrite registers PATCH /api/settings/{key} and the undo route. Every key
// needs requireAdmin, apart from the ones whose definition says AnyUser: settings
// include auth.mode, git.allowPush and worktree.force, which are RCE- or
// lockout-equivalent.
func (h *Handler) MountWrite(r chi.Router, requireAdmin func(http.Handler) http.Handler) {
	gate := func(handler http.Handler, key func(*http.Request) string) http.HandlerFunc {
		gated := requireAdmin(handler)
		return func(w http.ResponseWriter, r *http.Request) {
			if def, ok := settingssvc.Lookup(key(r)); ok && def.AnyUser {
				handler.ServeHTTP(w, r)
				return
			}
			gated.ServeHTTP(w, r)
		}
	}
	r.Patch("/api/settings/{key}", gate(apierr.ErrorMiddleware(h.patch), func(r *http.Request) string { return chi.URLParam(r, "key") }))
	r.Post("/api/settings/changes/{id}/undo", gate(apierr.ErrorMiddleware(h.undoChange), h.changedKey))
}

// changedKey names the setting a recorded change is about; "" stays closed.
func (h *Handler) changedKey(r *http.Request) string {
	list, err := h.changes.List(r.Context())
	if err != nil {
		return ""
	}
	for _, c := range list {
		if c.ID == chi.URLParam(r, "id") {
			return c.Key
		}
	}
	return ""
}

type settingView struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"`
	Value    string   `json:"value"`
	Default  string   `json:"default"`
	Apply    string   `json:"apply"`
	Category string   `json:"category"`
	Enum     []string `json:"enum,omitempty"`
}

func (h *Handler) list(w http.ResponseWriter, _ *http.Request) error {
	eff := h.svc.Effective()
	defs := settingssvc.All()
	out := make([]settingView, 0, len(defs))
	for _, d := range defs {
		out = append(out, settingView{
			Key:      d.Key,
			Type:     string(d.Type),
			Value:    eff[d.Key],
			Default:  d.Default,
			Apply:    string(d.Apply),
			Category: d.Category,
			Enum:     d.Enum,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(out)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) error {
	key := chi.URLParam(r, "key")
	def, ok := settingssvc.Lookup(key)
	if !ok {
		return fmt.Errorf("%w: unknown setting %q", apierr.ErrBadRequest, key)
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return fmt.Errorf("%w: invalid JSON", apierr.ErrBadRequest)
	}
	if err := h.svc.Set(r.Context(), key, body.Value); err != nil {
		var verr *settingssvc.ValidationError
		if errors.As(err, &verr) {
			return &apierr.AppError{Status: http.StatusBadRequest, Message: verr.Error()}
		}
		return fmt.Errorf("settings.patch: %w", err)
	}
	// A secret value is never echoed back, even the one just submitted: the
	// caller already has it, and a response body is more places for it to
	// leak (logs, proxies, devtools history) than it needs to be. An empty
	// value is the exception: it cleared the secret (settings.Service.Set),
	// so masking it would report a configured secret where there is none.
	respValue := body.Value
	if def.Secret && respValue != "" {
		respValue = secretbox.MaskedSentinel
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]string{
		"key":     key,
		"value":   respValue,
		"applied": string(h.svc.ApplyOf(key)),
	})
}

// changeView is SettingChange in src/features/settings/composables/useSettingChanges.ts.
type changeView struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Before string `json:"before"`
	After  string `json:"after"`
	By     string `json:"by"`
	At     string `json:"at"`
	Undoes string `json:"undoes,omitempty"`
	State  string `json:"state"`
}

func newChangeView(c settingssvc.Change) changeView {
	v := changeView{ID: c.ID, Key: c.Key, Before: c.Before, After: c.After, By: c.By, At: c.At.Format(time.RFC3339Nano), Undoes: c.Undoes, State: c.State}
	if c.Key == settingssvc.LayoutKey {
		v.Before, v.After = "", "" // kilobytes of JSON nobody reads
	}
	return v
}

func (h *Handler) listChanges(w http.ResponseWriter, r *http.Request) error {
	list, err := h.changes.List(r.Context())
	if err != nil {
		return err
	}
	out := make([]changeView, len(list))
	for i, c := range list {
		out[i] = newChangeView(c)
	}
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

// undoChange answers 204 also when the setting already had the value from before.
func (h *Handler) undoChange(w http.ResponseWriter, r *http.Request) error {
	_, err := h.changes.Undo(r.Context(), chi.URLParam(r, "id"), settingssvc.ByUser)
	var verr *settingssvc.ValidationError
	switch {
	case errors.Is(err, settingssvc.ErrChangeNotFound):
		return apierr.NewAppError(http.StatusNotFound, "This change is no longer in the list.")
	case errors.As(err, &verr):
		return apierr.NewAppError(http.StatusBadRequest, verr.Error())
	case err != nil:
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
