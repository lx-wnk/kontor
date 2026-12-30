package owntiles

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/settings"
)

type memRepo map[string]string

func (m memRepo) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memRepo) Set(_ context.Context, k, v string) error           { m[k] = v; return nil }
func (m memRepo) ListAll(context.Context) (map[string]string, error) { return m, nil }

func draft(html string) Draft {
	return Draft{Title: "Costs", HTML: html, Reads: []string{"tasks", "costs", "tasks"}}
}

func TestStore_ApproveUpdateAndGoBack(t *testing.T) {
	ctx := t.Context()
	s := NewStore(memRepo{"workspace.layout": "x"}, nil)

	first, err := s.Propose(ctx, "costs", draft("one"))
	require.NoError(t, err)
	assert.Empty(t, first.Active, "nothing runs before the approval")
	v1 := first.Versions[0]
	assert.Equal(t, []string{"costs", "tasks"}, v1.Reads)
	_, err = s.Approve(ctx, "costs", v1.ID)
	require.NoError(t, err)

	second, err := s.Propose(ctx, "costs", draft("two"))
	require.NoError(t, err)
	assert.Equal(t, v1.ID, second.Active, "the approved version stays until the next one is approved")
	third, err := s.Propose(ctx, "costs", draft("three"))
	require.NoError(t, err)
	require.Len(t, third.Versions, 2, "a version nobody approved is replaced")
	assert.Equal(t, 3, third.Versions[0].N)

	// The user looked at version 2 while the session handed in version 3.
	_, err = s.Approve(ctx, "costs", second.Versions[0].ID)
	require.ErrorIs(t, err, ErrNotFound)

	_, err = s.Approve(ctx, "costs", third.Versions[0].ID)
	require.NoError(t, err)
	back, err := s.Approve(ctx, "costs", v1.ID)
	require.NoError(t, err)
	assert.Equal(t, "one", back.Current().HTML)
	_, waits := back.Waiting()
	assert.False(t, waits, "a version that was approved once does not wait again")
	assert.ErrorIs(t, s.Discard(ctx, "costs", third.Versions[0].ID), ErrNotFound)

	off, err := s.Off(ctx, "costs")
	require.NoError(t, err)
	assert.Empty(t, off.Active)
	assert.Len(t, off.Versions, 2)
}

func TestStore_DiscardAndDeleteRemoveTheTile(t *testing.T) {
	ctx := t.Context()
	s := NewStore(memRepo{}, nil)
	for _, remove := range []func(Tile) error{
		func(t Tile) error { return s.Discard(ctx, "a", t.Versions[0].ID) },
		func(Tile) error { return s.Delete(ctx, "a") },
	} {
		tile, err := s.Propose(ctx, "a", draft("x"))
		require.NoError(t, err)
		require.NoError(t, remove(tile))
		list, err := s.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, list)
		is, err := s.IsWidget(ctx, "own-a")
		require.NoError(t, err)
		assert.False(t, is)
	}
}

func TestStore_KeepsTheActiveVersion(t *testing.T) {
	ctx := t.Context()
	s := NewStore(memRepo{}, nil)
	var first string
	for i := range maxVersions + 5 {
		tile, err := s.Propose(ctx, "a", draft(strconv.Itoa(i)))
		require.NoError(t, err)
		_, err = s.Approve(ctx, "a", tile.Versions[0].ID)
		require.NoError(t, err)
		if i == 0 {
			first = tile.Versions[0].ID
		}
		_, err = s.Approve(ctx, "a", first)
		require.NoError(t, err)
	}
	tile, err := s.Get(ctx, "a")
	require.NoError(t, err)
	assert.Len(t, tile.Versions, maxVersions)
	assert.Equal(t, "0", tile.Current().HTML)
}

func TestStore_RefusesBadDrafts(t *testing.T) {
	s := NewStore(memRepo{}, nil)
	big := make([]byte, maxHTMLBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	for name, d := range map[string]Draft{
		"no title": {HTML: "x"}, "no code": {Title: "t"}, "too much code": {Title: "t", HTML: string(big)},
		"unknown data": {Title: "t", HTML: "x", Reads: []string{"grants"}}, "too narrow": {Title: "t", HTML: "x", ColSpan: 1},
	} {
		_, err := s.Propose(t.Context(), "a", d)
		assert.ErrorIs(t, err, ErrInvalid, name)
	}
	_, err := s.Propose(t.Context(), "../a", draft("x"))
	assert.ErrorIs(t, err, ErrInvalid)
}

func TestMatchesTheClient(t *testing.T) {
	read := func(path string) string {
		raw, err := os.ReadFile("../../../src/features/workspace/" + path)
		require.NoError(t, err)
		return string(raw)
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z]+): \{ label:`).FindAllStringSubmatch(read("ownTileData.ts"), -1) {
		names = append(names, m[1])
	}
	assert.Equal(t, Sources, names)
	for _, name := range Sources {
		assert.Contains(t, Guide, "| `"+name+"` |")
	}
	specs := read("widgetSpecs.ts")
	assert.Contains(t, specs, "OWN_WIDGET_PREFIX = '"+WidgetPrefix+"'")
	assert.Contains(t, specs, "OWN_TILE_MIN = ["+strconv.Itoa(settings.OwnTileMinColSpan)+", "+strconv.Itoa(settings.OwnTileMinRowSpan)+"]")
}

func TestPage_RunsOnlyItsOwnScript(t *testing.T) {
	page, err := Page(`</script><script>alert(1)</script>`)
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(page, "</script>"), "the code cannot end the element it is in")
	_, script, _ := strings.Cut(page, "\n<script>")
	script, _, _ = strings.Cut(script, "</script>")
	sum := sha256.Sum256([]byte(script))
	assert.Equal(t, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'", PageScript)
}
