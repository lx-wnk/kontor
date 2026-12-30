// Package owntiles serves the tiles the Kontor session wrote: the list, the
// sandboxed page each one runs in, and the user's decisions about them.
package owntiles

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/owntiles"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
)

// framePolicy keeps a tile from everything but its own page. sandbox without
// allow-same-origin gives it an origin of its own, also when the address is
// opened directly: no cookies, no storage, no way into Kontor's page. Only the
// page's own script runs in it; the tile's code runs in the worker that script
// starts, which inherits this policy and so reaches no network.
var framePolicy = "sandbox allow-scripts; default-src 'none'; script-src " + owntiles.PageScript + "; worker-src blob:; " +
	"style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// Handler serves /api/own-tiles.
type Handler struct {
	store   *owntiles.Store
	enabled func() bool
}

// NewHandler builds a Handler. enabled is the switch for all own tiles.
func NewHandler(store *owntiles.Store, enabled func() bool) *Handler {
	return &Handler{store: store, enabled: enabled}
}

// Mount registers what needs no pairing: reading, and what only takes a tile away
// from view or drops code nobody approved.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/own-tiles", apierr.ErrorMiddleware(h.list))
	r.Get("/api/own-tiles/{id}/versions/{version}", apierr.ErrorMiddleware(h.source))
	r.Get("/api/own-tiles/{id}/versions/{version}/frame", apierr.ErrorMiddleware(h.frame))
	r.Post("/api/own-tiles/{id}/off", apierr.ErrorMiddleware(h.off))
	r.Post("/api/own-tiles/{id}/versions/{version}/discard", apierr.ErrorMiddleware(h.discard))
}

// MountDecisions registers what decides which code runs, or cannot be undone. r
// must let only a logged-in or paired browser through: the session that wrote the
// tile has a shell and could approve it itself.
func (h *Handler) MountDecisions(r chi.Router) {
	r.Post("/api/own-tiles/{id}/versions/{version}/approve", apierr.ErrorMiddleware(h.approve))
	r.Post("/api/own-tiles/{id}/delete", apierr.ErrorMiddleware(h.remove))
}

// versionView and tileView are OwnTileVersion and OwnTile in src/features/workspace/ownTiles.ts.
type versionView struct {
	ID         string   `json:"id"`
	N          int      `json:"n"`
	Title      string   `json:"title"`
	Reads      []string `json:"reads"`
	ColSpan    int      `json:"colSpan"`
	RowSpan    int      `json:"rowSpan"`
	At         string   `json:"at"`
	ApprovedAt string   `json:"approvedAt,omitempty"`
}

type tileView struct {
	ID       string        `json:"id"`
	Active   string        `json:"active"`
	Versions []versionView `json:"versions"`
}

func newTileView(t owntiles.Tile) tileView {
	v := tileView{ID: t.ID, Active: t.Active, Versions: make([]versionView, len(t.Versions))}
	for i, ver := range t.Versions {
		v.Versions[i] = versionView{ID: ver.ID, N: ver.N, Title: ver.Title, Reads: ver.Reads, ColSpan: ver.ColSpan, RowSpan: ver.RowSpan, At: ver.At.Format(time.RFC3339)}
		if ver.ApprovedAt != nil {
			v.Versions[i].ApprovedAt = ver.ApprovedAt.Format(time.RFC3339)
		}
	}
	return v
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	tiles, err := h.store.List(r.Context())
	if err != nil {
		return err
	}
	views := make([]tileView, len(tiles))
	for i, t := range tiles {
		views[i] = newTileView(t)
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"enabled": h.enabled(), "tiles": views})
	return nil
}

func (h *Handler) version(r *http.Request) (owntiles.Version, error) {
	t, err := h.store.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return owntiles.Version{}, userError(err)
	}
	v, ok := t.Version(chi.URLParam(r, "version"))
	if !ok {
		return v, userError(owntiles.ErrNotFound)
	}
	return v, nil
}

// source is the code for the person who decides about it, hidden characters written out.
func (h *Handler) source(w http.ResponseWriter, r *http.Request) error {
	v, err := h.version(r)
	if err != nil {
		return err
	}
	code, hidden := sanitize.Reveal(v.HTML, true)
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"code": code, "hidden": hidden})
	return nil
}

func (h *Handler) frame(w http.ResponseWriter, r *http.Request) error {
	v, err := h.version(r)
	if err != nil {
		return err
	}
	page, err := owntiles.Page(v.HTML)
	if err != nil {
		return err
	}
	head := w.Header()
	head.Set("Content-Security-Policy", framePolicy)
	head.Del("X-Frame-Options") // DENY everywhere else; frame-ancestors says it here
	head.Set("X-DNS-Prefetch-Control", "off")
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("Cache-Control", "no-store")
	head.Set("Content-Type", "text/html; charset=utf-8")
	_, err = io.Copy(w, strings.NewReader(page))
	return err
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) error {
	t, err := h.store.Approve(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "version"))
	return reply(w, t, err)
}

func (h *Handler) off(w http.ResponseWriter, r *http.Request) error {
	t, err := h.store.Off(r.Context(), chi.URLParam(r, "id"))
	return reply(w, t, err)
}

func (h *Handler) discard(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.store.Discard(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "version")))
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) error {
	return noContent(w, h.store.Delete(r.Context(), chi.URLParam(r, "id")))
}

func reply(w http.ResponseWriter, t owntiles.Tile, err error) error {
	if err != nil {
		return userError(err)
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(newTileView(t))
}

func noContent(w http.ResponseWriter, err error) error {
	if err != nil {
		return userError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func userError(err error) error {
	if errors.Is(err, owntiles.ErrNotFound) {
		return apierr.NewAppError(http.StatusNotFound, "This version of the tile is gone. The Kontor session may have replaced it.")
	}
	return err
}
