package insights

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"golang.org/x/sync/errgroup"
)

// PreviewFn describes a session file the history importer has not stored yet.
type PreviewFn func(ctx context.Context, file parser.SessionFile) (repo.AgentCostRow, error)

// WithPreview sets how the History list titles sessions the importer has not stored yet.
func (h *Handler) WithPreview(fn PreviewFn) *Handler {
	h.preview = fn
	return h
}

// historyRow is one past session. CostSource is "" while the importer has no
// usage for it, so its zero cost and time mean "not known", not "free".
type historyRow struct {
	sessionRow
	Cwd           string `json:"cwd"` // where the session started: the folder to resume it in
	HasTranscript bool   `json:"hasTranscript"`
	// Snippet is where the conversation has the searched text; nil without a search in it.
	Snippet *parser.Snippet `json:"snippet"`
}

type historyResponse struct {
	Rows   []historyRow `json:"rows"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

// contentSearch remembers what the last search found in which transcript, so that
// a refresh or the next page reads only the files that changed.
// shortcut: one search for all windows, keep more once two at a time are common.
type contentSearch struct {
	mu    sync.Mutex
	query string
	found map[string]foundIn // by path
}

type foundIn struct {
	modTime time.Time
	snippet *parser.Snippet // nil: not in this file
}

// run returns the first match per session ID.
func (c *contentSearch) run(ctx context.Context, query string, files map[string]parser.SessionFile) (map[string]*parser.Snippet, error) {
	c.mu.Lock()
	var known map[string]foundIn
	if c.query == query {
		known = c.found
	}
	c.mu.Unlock()

	search := parser.NewTextSearch(query)
	var mu sync.Mutex // guards found
	found := make(map[string]foundIn, len(files))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(min(runtime.NumCPU(), 4))
	for _, f := range files {
		if hit, ok := known[f.Path]; ok && hit.modTime.Equal(f.ModTime) {
			mu.Lock()
			found[f.Path] = hit
			mu.Unlock()
			continue
		}
		g.Go(func() error {
			snippet, err := search.First(ctx, f.Path)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				slog.Debug("history.sessions: transcript not searched", "err", err)
				return nil
			}
			mu.Lock()
			found[f.Path] = foundIn{modTime: f.ModTime, snippet: snippet}
			mu.Unlock()
			return nil
		})
	}
	err := g.Wait()

	// Also after a cancelled request: what it read need not be read again.
	c.mu.Lock()
	c.query, c.found = query, found
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	hits := make(map[string]*parser.Snippet)
	for id, f := range files {
		if hit := found[f.Path]; hit.snippet != nil {
			hits[id] = hit.snippet
		}
	}
	return hits, nil
}

// MountHistory registers the History page's list. running returns the session IDs
// of the live agents, which are not history yet. With content=1 the search also
// reads the conversations, which takes a while; without it, titles and projects.
func (h *Handler) MountHistory(r chi.Router, running func(context.Context) (map[string]bool, error)) {
	r.Get("/api/history/sessions", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, limitOK := intParam(q.Get("limit"), defaultLimit, 1, maxLimit)
		offset, offsetOK := intParam(q.Get("offset"), 0, 0, 1<<31-1)
		if !limitOK || !offsetOK {
			apierr.JSONError(w, http.StatusBadRequest, "invalid limit or offset")
			return
		}
		live, err := running(r.Context())
		if err != nil {
			slog.Warn("history.sessions: live agents unknown, showing every session as past", "err", err)
		}
		rows, total, err := h.pastSessions(r.Context(), strings.TrimSpace(q.Get("q")), q.Get("content") == "1", live, limit, offset)
		if err != nil {
			apierr.JSONError(w, http.StatusInternalServerError, fmt.Sprintf("history.sessions: %v", err))
			return
		}
		apierr.WriteJSON(w, http.StatusOK, historyResponse{Rows: rows, Total: total, Limit: limit, Offset: offset})
	})
}

// pastSessions merges the imported sessions with the transcripts the importer has
// not stored, newest first, and returns one page plus the number of matches.
//
// shortcut: reads every imported row per call, because SQLite's LIKE ignores case
// for ASCII only; move search and paging into SQL when lists pass ~50k sessions.
func (h *Handler) pastSessions(ctx context.Context, query string, content bool, live map[string]bool, limit, offset int) ([]historyRow, int, error) {
	var imported []sessionRow
	if h.db != nil {
		var err error
		if imported, _, err = h.querySessions(ctx, rangeParams{}, sortExprs["recorded_at"], "desc", -1, 0); err != nil {
			return nil, 0, err
		}
	}
	files := make(map[string]parser.SessionFile)
	for _, f := range parser.SessionFiles() {
		files[f.SessionID] = f
	}

	rows := make([]historyRow, 0, len(imported))
	known := make(map[string]bool, len(imported))
	for _, s := range imported {
		known[s.SessionID] = true
		// Old Claude versions kept subagent logs (agent-….jsonl) next to the sessions; those are no sessions.
		if !live[s.SessionID] && parser.IsSessionID(s.SessionID) {
			f, onDisk := files[s.SessionID]
			if onDisk && s.sourceMtime != 0 && f.ModTime.UnixNano() > s.sourceMtime {
				s.RecordedAt = f.ModTime.UTC().Format(time.RFC3339) // went on after the last import
			}
			rows = append(rows, historyRow{sessionRow: s, HasTranscript: onDisk})
		}
	}
	for id, f := range files {
		if !known[id] && !live[id] {
			rows = append(rows, historyRow{HasTranscript: true, sessionRow: sessionRow{
				SessionID: id, RecordedAt: f.ModTime.UTC().Format(time.RFC3339), ModelCosts: map[string]float64{},
			}})
		}
	}

	if query != "" {
		h.describeNew(ctx, rows, files)
		if content {
			past := maps.Clone(files)
			maps.DeleteFunc(past, func(id string, _ parser.SessionFile) bool { return live[id] })
			hits, err := h.content.run(ctx, query, past)
			if err != nil {
				return nil, 0, err
			}
			for i := range rows {
				rows[i].Snippet = hits[rows[i].SessionID]
			}
		}
		needle := strings.ToLower(query)
		rows = slices.DeleteFunc(rows, func(r historyRow) bool {
			return r.Snippet == nil && !strings.HasPrefix(r.SessionID, needle) && !slices.ContainsFunc([]string{r.Title, r.ProjectName, r.ProjectPath}, func(field string) bool {
				return strings.Contains(strings.ToLower(field), needle)
			})
		})
	}
	slices.SortFunc(rows, func(a, b historyRow) int {
		return cmp.Or(cmp.Compare(b.RecordedAt, a.RecordedAt), cmp.Compare(a.SessionID, b.SessionID))
	})

	total := len(rows)
	page := rows[min(offset, total):min(offset+limit, total)]
	if query == "" {
		h.describeNew(ctx, page, files)
	}
	for i := range page {
		if page[i].HasTranscript {
			page[i].Cwd = parser.SessionCWD(files[page[i].SessionID].Path)
		}
	}
	return page, total, nil
}

// describeNew fills title and project of the rows the importer has not stored.
func (h *Handler) describeNew(ctx context.Context, rows []historyRow, files map[string]parser.SessionFile) {
	if h.preview == nil {
		return
	}
	for i := range rows {
		if ctx.Err() != nil {
			return // nobody waits for the answer
		}
		if rows[i].CostSource != "" || !rows[i].HasTranscript {
			continue
		}
		p, err := h.preview(ctx, files[rows[i].SessionID])
		if err != nil {
			slog.Debug("history.sessions: preview failed", "err", err)
			continue
		}
		rows[i].Title, rows[i].ProjectPath, rows[i].ProjectName = p.Title, p.ProjectPath, p.ProjectName
	}
}
