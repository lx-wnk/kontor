package merger

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/parser"
)

// WithNotePathFn sets how a vault-relative note path becomes the graph's
// root-relative form; ok false drops the note. Without it agents carry no notes.
func WithNotePathFn(fn func(vaultPath string) (string, bool)) Option {
	return func(m *Merger) { m.notePath = fn }
}

// notePathOf maps a touch onto the graph's form. A root-relative touch is
// already in it. An absolute path (Read/Edit/
// Write) is on disk, where the vault's own location is unknown: the vault
// folder it names is found by trying its suffixes, leftmost first.
// shortcut: a non-vault folder named like the vault root also matches; the
// references route keeps only notes the vault graph lists.
func notePathOf(notePath func(string) (string, bool), t parser.NoteTouch) (string, bool) {
	p := t.Path
	if t.RootRelative {
		// Already in graph form; cleaned so "x/../a.md" names a.md, and anything escaping the root is dropped.
		rel := path.Clean(p)
		if path.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			return "", false
		}
		return rel, true
	}
	if !path.IsAbs(p) {
		return notePath(p)
	}
	rest := strings.TrimPrefix(path.Clean(p), "/")
	for {
		if rel, ok := notePath(rest); ok {
			return rel, true
		}
		var found bool
		if _, rest, found = strings.Cut(rest, "/"); !found {
			return "", false
		}
	}
}

// The parser keeps the whole session, so an agent's recent notes are cut to the window here.
func agentNotes(touches []parser.NoteTouch, notePath func(string) (string, bool), now time.Time) []sdk.NoteTouch {
	if notePath == nil {
		return nil
	}
	cutoff := now.Add(-parser.NoteWindow)
	var out []sdk.NoteTouch
	for _, t := range touches {
		if t.At.Before(cutoff) {
			continue
		}
		rel, ok := notePathOf(notePath, t)
		if !ok {
			continue
		}
		out = append(out, sdk.NoteTouch{Path: rel, Kind: t.Kind, At: t.At.Format(time.RFC3339)})
	}
	return out
}

// NoteRef is one vault note a tracked session read or wrote, root-relative like the vault graph.
type NoteRef struct {
	SessionID string
	Path      string
	Kind      sdk.NoteTouchKind
	At        time.Time
}

// NoteRefs builds the roster as GetAgents does and returns the vault notes
// its sessions (live and finished) touched over their whole life, newest
// first, one per session, note and kind.
func (m *Merger) NoteRefs(ctx context.Context) ([]NoteRef, error) {
	if m.notePath == nil {
		return nil, nil
	}
	_, notes, err := m.roster(ctx, GetAgentsOpts{})
	if err != nil {
		return nil, err
	}
	newest := make(map[NoteRef]time.Time)
	for sessionID, touches := range notes {
		for _, t := range touches {
			rel, ok := notePathOf(m.notePath, t)
			if !ok {
				continue
			}
			// A vault path and its on-disk path can both name the same note.
			k := NoteRef{SessionID: sessionID, Path: rel, Kind: t.Kind}
			if t.At.After(newest[k]) {
				newest[k] = t.At
			}
		}
	}
	out := make([]NoteRef, 0, len(newest))
	for k, at := range newest {
		k.At = at
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		if a.SessionID != b.SessionID {
			return a.SessionID < b.SessionID
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Kind < b.Kind
	})
	return out, nil
}
