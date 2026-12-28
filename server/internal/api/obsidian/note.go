package obsidian

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	obsidianapp "github.com/lx-wnk/kontor/server/internal/apps/obsidian"
	"github.com/lx-wnk/kontor/server/internal/merger"
)

// NoteRefsFn lists the vault notes the tracked sessions read or wrote (merger.Merger.NoteRefs).
type NoteRefsFn func(ctx context.Context) ([]merger.NoteRef, error)

// SetNoteRefs wires the references route; without it the route lists none.
func (h *Handler) SetNoteRefs(fn NoteRefsFn) { h.noteRefs = fn }

// noteRefView mirrors NoteRef in src/features/knowhow/noteRefs.ts; keep the two in step by hand.
type noteRefView struct {
	Path      string `json:"path"`
	SessionID string `json:"sessionId"`
	Kind      string `json:"kind"`
	AtMs      int64  `json:"atMs"`
}

// noteView mirrors VaultNote in src/features/knowhow/noteRefs.ts.
type noteView struct {
	Path    string `json:"path"`
	Body    string `json:"body"`
	MtimeMs int64  `json:"mtimeMs"`
}

// graphNotes serves the cached graph's notes by path, behind the read gate.
func (h *Handler) graphNotes(r *http.Request, client *obsidianapp.Client) (map[string]obsidianapp.GraphNote, error) {
	if err := h.authorizeRead(r); err != nil {
		return nil, err
	}
	h.invalidateGraphCacheOnSwap(client)
	g, err := upstreamGraph(h.graphs.get(r.Context(), client.Graph))
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]obsidianapp.GraphNote, len(g.Notes))
	for _, n := range g.Notes {
		byPath[n.Path] = n
	}
	return byPath, nil
}

// references lists which tracked sessions read or wrote which vault notes;
// a note the graph does not list is left out.
func (h *Handler) references(w http.ResponseWriter, r *http.Request) error {
	client := h.clients.Get()
	if client == nil {
		apierr.WriteJSON(w, http.StatusOK, map[string]any{"configured": false, "refs": []noteRefView{}})
		return nil
	}
	notes, err := h.graphNotes(r, client)
	if err != nil {
		return err
	}
	refs := []noteRefView{}
	if h.noteRefs != nil {
		all, err := h.noteRefs(r.Context())
		if err != nil {
			return err
		}
		for _, ref := range all {
			if _, ok := notes[ref.Path]; !ok {
				continue
			}
			kind := "read"
			if ref.Kind == sdk.NoteTouchKindWrite {
				kind = "wrote"
			}
			refs = append(refs, noteRefView{Path: ref.Path, SessionID: ref.SessionID, Kind: kind, AtMs: ref.At.UnixMilli()})
		}
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"configured": true, "refs": refs})
	return nil
}

// plainNotePath refuses an empty, absolute or traversing path before anything else runs.
func plainNotePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// note reads one note's body; only a note the graph lists is read.
func (h *Handler) note(w http.ResponseWriter, r *http.Request) error {
	client := h.clients.Get()
	if client == nil {
		return apierr.NewAppError(http.StatusServiceUnavailable, "obsidian vault not configured")
	}
	p := r.URL.Query().Get("path")
	if !plainNotePath(p) {
		return apierr.NewAppError(http.StatusBadRequest, "not a vault note path")
	}
	notes, err := h.graphNotes(r, client)
	if err != nil {
		return err
	}
	n, ok := notes[p]
	if !ok {
		return apierr.NewAppError(http.StatusNotFound, "note is not in the vault graph")
	}
	body, err := client.Read(r.Context(), p)
	if errors.Is(err, obsidianapp.ErrNotFound) {
		return apierr.NewAppError(http.StatusNotFound, "note not found")
	}
	if err != nil {
		slog.Warn("obsidian note read failed", "err", err)
		return apierr.NewAppError(http.StatusBadGateway, "obsidian read failed")
	}
	apierr.WriteJSON(w, http.StatusOK, noteView{Path: p, Body: body, MtimeMs: n.MtimeMs})
	return nil
}

// maxSearchRunes bounds a search text; a longer one is no search but a paste.
const maxSearchRunes = 200

// noteHitView mirrors NoteHit in src/features/knowhow/noteRefs.ts.
type noteHitView struct {
	Path    string `json:"path"`
	Snippet string `json:"snippet"`
}

// search finds notes by what they say; only notes the graph lists are named.
func (h *Handler) search(w http.ResponseWriter, r *http.Request) error {
	client := h.clients.Get()
	if client == nil {
		return apierr.NewAppError(http.StatusServiceUnavailable, "obsidian vault not configured")
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || utf8.RuneCountInString(q) > maxSearchRunes {
		return apierr.NewAppError(http.StatusBadRequest, "q must hold 1 to 200 characters")
	}
	notes, err := h.graphNotes(r, client)
	if err != nil {
		return err
	}
	results, err := client.SearchUnderRoot(r.Context(), q)
	if err != nil {
		slog.Warn("obsidian note search failed", "err", err)
		return apierr.NewAppError(http.StatusBadGateway, "obsidian search failed")
	}
	hits := []noteHitView{}
	for _, res := range results {
		if _, ok := notes[res.Path]; ok {
			hits = append(hits, noteHitView{Path: res.Path, Snippet: strings.Join(strings.Fields(res.Context), " ")})
		}
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]any{"hits": hits})
	return nil
}
