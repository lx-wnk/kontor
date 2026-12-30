// Package owntiles keeps the tiles the Kontor session writes for the user: every
// version of their code, and which one the user approved. Only an approved
// version shows in the workspace.
package owntiles

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/sanitize"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

const (
	// WidgetPrefix marks an own tile in a workspace layout: "own-" + tile id. It
	// mirrors OWN_WIDGET_PREFIX in src/features/workspace/widgetSpecs.ts.
	WidgetPrefix = "own-"
	// EnabledKey is the setting that turns every own tile off.
	EnabledKey = "workspace.ownTiles"

	keyPrefix    = "own-tile:" // no registry entry, so no settings surface lists or writes it
	maxTiles     = 30
	maxVersions  = 10
	maxHTMLBytes = 100_000
	maxTitle     = 60
	maxColSpan   = 12
	maxRowSpan   = 50
)

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Guide tells the session how to write a tile.
//
//go:embed guide.md
var Guide string

// Sources are the data a tile can ask for. They mirror TILE_SOURCES in
// src/features/workspace/ownTileData.ts, where each has its address.
var Sources = []string{"agents", "calendar", "costs", "github", "limits", "projects", "schedules", "tasks"}

var (
	// ErrNotFound reports an unknown tile or version.
	ErrNotFound = errors.New("owntiles: no such tile or version")
	// ErrInvalid wraps what is wrong with a proposed tile.
	ErrInvalid = errors.New("invalid tile")
)

// Draft is what the session hands in.
type Draft struct {
	Title   string   `json:"title"`
	HTML    string   `json:"html"`
	Reads   []string `json:"reads"`
	ColSpan int      `json:"colSpan"`
	RowSpan int      `json:"rowSpan"`
}

// Version is one state of a tile's code. It never changes, so what the user
// approved is what runs.
type Version struct {
	ID string `json:"id"`
	// N counts the versions of a tile, for people.
	N int `json:"n"`
	Draft
	At         time.Time  `json:"at"`
	ApprovedAt *time.Time `json:"approvedAt,omitempty"`
}

// Tile is an own tile with its versions, newest first.
type Tile struct {
	ID string `json:"id"`
	// Active is the version shown, empty while none is.
	Active   string    `json:"active"`
	Versions []Version `json:"versions"`
}

// Version returns the version with this id.
func (t Tile) Version(id string) (Version, bool) {
	i := slices.IndexFunc(t.Versions, func(v Version) bool { return v.ID == id })
	if i < 0 {
		return Version{}, false
	}
	return t.Versions[i], true
}

// Waiting returns the newest version if the user has not decided about it yet.
func (t Tile) Waiting() (Version, bool) {
	if len(t.Versions) == 0 || t.Versions[0].ApprovedAt != nil {
		return Version{}, false
	}
	return t.Versions[0], true
}

// Current is the version shown, else the newest one.
func (t Tile) Current() Version {
	if v, ok := t.Version(t.Active); ok {
		return v
	}
	return t.Versions[0]
}

// Title is what the tile is called now; a deleted tile has only its id left.
func (t Tile) Title() string {
	if len(t.Versions) == 0 {
		return t.ID
	}
	return t.Current().Title
}

// Repo is the persistence the store needs, a subset of settings.Repo.
type Repo interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
	ListAll(ctx context.Context) (map[string]string, error)
}

// Store reads and changes own tiles.
type Store struct {
	repo     Repo
	onChange func(t Tile, proposed bool)
	mu       sync.Mutex
}

// NewStore builds a Store. onChange runs after every change; proposed is true
// when the session handed in a new version.
func NewStore(repo Repo, onChange func(t Tile, proposed bool)) *Store {
	return &Store{repo: repo, onChange: onChange}
}

// List returns every tile, by id.
func (s *Store) List(ctx context.Context) ([]Tile, error) {
	all, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("owntiles: list: %w", err)
	}
	out := []Tile{}
	for key, raw := range all {
		id, ok := strings.CutPrefix(key, keyPrefix)
		if !ok || raw == "" {
			continue
		}
		t, err := decode(id, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Tile) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Get returns one tile.
func (s *Store) Get(ctx context.Context, id string) (Tile, error) {
	raw, ok, err := s.repo.Get(ctx, keyPrefix+id)
	if err != nil {
		return Tile{}, fmt.Errorf("owntiles: read %s: %w", id, err)
	}
	if !ok || raw == "" { // Delete leaves an empty row
		return Tile{}, ErrNotFound
	}
	return decode(id, raw)
}

// IsWidget reports whether widget, as a layout names it, is an own tile.
func (s *Store) IsWidget(ctx context.Context, widget string) (bool, error) {
	id, ok := strings.CutPrefix(widget, WidgetPrefix)
	if !ok {
		return false, nil
	}
	_, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func decode(id, raw string) (Tile, error) {
	var t Tile
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return Tile{}, fmt.Errorf("owntiles: read %s: %w", id, err)
	}
	if len(t.Versions) == 0 {
		return Tile{}, fmt.Errorf("owntiles: read %s: no versions", id)
	}
	return t, nil
}

// Propose stores a new version that waits for the user. An earlier one that
// still waited is dropped: nobody approved it, so nobody can want it back.
func (s *Store) Propose(ctx context.Context, id string, d Draft) (Tile, error) {
	d, err := checked(id, d)
	if err != nil {
		return Tile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		all, listErr := s.List(ctx)
		if listErr != nil {
			return Tile{}, listErr
		}
		if len(all) >= maxTiles {
			return Tile{}, fmt.Errorf("%w: there are already %d own tiles; the user can delete some in Settings", ErrInvalid, maxTiles)
		}
		t, err = Tile{ID: id}, nil
	}
	if err != nil {
		return Tile{}, err
	}
	n := 1
	if len(t.Versions) > 0 {
		n = t.Versions[0].N + 1
	}
	if _, ok := t.Waiting(); ok {
		t.Versions = t.Versions[1:]
	}
	t.Versions = append([]Version{{ID: uuid.NewString(), N: n, Draft: d, At: time.Now().UTC()}}, t.Versions...)
	for len(t.Versions) > maxVersions {
		last := len(t.Versions) - 1
		if t.Versions[last].ID == t.Active {
			last--
		}
		t.Versions = slices.Delete(t.Versions, last, last+1)
	}
	return t, s.save(ctx, t, true)
}

func checked(id string, d Draft) (Draft, error) {
	fail := func(format string, args ...any) (Draft, error) {
		return d, fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
	}
	d.Title = strings.TrimSpace(sanitize.ForDisplay(d.Title))
	if d.ColSpan == 0 {
		d.ColSpan = 4
	}
	if d.RowSpan == 0 {
		d.RowSpan = 4
	}
	reads := []string{}
	for _, r := range d.Reads {
		if !slices.Contains(Sources, r) {
			return fail("there is no data source %q, only %s", r, strings.Join(Sources, ", "))
		}
		if !slices.Contains(reads, r) {
			reads = append(reads, r)
		}
	}
	slices.Sort(reads)
	d.Reads = reads
	switch n := utf8.RuneCountInString(d.Title); {
	case !idPattern.MatchString(id):
		return fail("the id needs 1 to 40 lowercase letters, digits or dashes")
	case n == 0 || n > maxTitle:
		return fail("the title needs 1 to %d characters", maxTitle)
	case strings.TrimSpace(d.HTML) == "" || len(d.HTML) > maxHTMLBytes || !utf8.ValidString(d.HTML):
		return fail("the HTML needs 1 to %d bytes of UTF-8 text", maxHTMLBytes)
	case d.ColSpan < settings.OwnTileMinColSpan || d.ColSpan > maxColSpan || d.RowSpan < settings.OwnTileMinRowSpan || d.RowSpan > maxRowSpan:
		return fail("the size is %d to %d columns and %d to %d rows", settings.OwnTileMinColSpan, maxColSpan, settings.OwnTileMinRowSpan, maxRowSpan)
	}
	return d, nil
}

// Approve shows a version: the one that waits, or an earlier one again.
func (s *Store) Approve(ctx context.Context, id, version string) (Tile, error) {
	return s.change(ctx, id, func(t *Tile) error {
		i := slices.IndexFunc(t.Versions, func(v Version) bool { return v.ID == version })
		if i < 0 {
			return ErrNotFound
		}
		if t.Versions[i].ApprovedAt == nil {
			now := time.Now().UTC()
			t.Versions[i].ApprovedAt = &now
		}
		t.Active = version
		return nil
	})
}

// Off stops showing the tile and keeps its versions.
func (s *Store) Off(ctx context.Context, id string) (Tile, error) {
	return s.change(ctx, id, func(t *Tile) error { t.Active = ""; return nil })
}

// Discard drops the version that waits. A tile without another version goes with it.
func (s *Store) Discard(ctx context.Context, id, version string) error {
	_, err := s.change(ctx, id, func(t *Tile) error {
		if v, ok := t.Waiting(); !ok || v.ID != version {
			return ErrNotFound
		}
		t.Versions = t.Versions[1:]
		return nil
	})
	return err
}

// Delete removes the tile with all its versions.
func (s *Store) Delete(ctx context.Context, id string) error {
	_, err := s.change(ctx, id, func(t *Tile) error { t.Active, t.Versions = "", nil; return nil })
	return err
}

func (s *Store) change(ctx context.Context, id string, apply func(*Tile) error) (Tile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.Get(ctx, id)
	if err != nil {
		return Tile{}, err
	}
	if err := apply(&t); err != nil {
		return Tile{}, err
	}
	return t, s.save(ctx, t, false)
}

func (s *Store) save(ctx context.Context, t Tile, proposed bool) error {
	raw := ""
	if len(t.Versions) > 0 {
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Errorf("owntiles: write %s: %w", t.ID, err)
		}
		raw = string(b)
	}
	if err := s.repo.Set(ctx, keyPrefix+t.ID, raw); err != nil {
		return fmt.Errorf("owntiles: write %s: %w", t.ID, err)
	}
	if s.onChange != nil {
		s.onChange(t, proposed)
	}
	return nil
}

//go:embed frame.html
var frame string

const frameCode = "CODE"

// Page is the document that draws a tile. The code is in it as a JSON string,
// which holds no "<", and frame.html runs it in a worker.
func Page(html string) (string, error) {
	code, err := json.Marshal(html)
	if err != nil {
		return "", err
	}
	return strings.Replace(frame, frameCode, string(code), 1), nil
}

// PageScript is the one script Page may run, as a source for its script-src.
var PageScript = func() string {
	_, script, _ := strings.Cut(frame, "\n<script>")
	script, _, _ = strings.Cut(script, "</script>")
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()
