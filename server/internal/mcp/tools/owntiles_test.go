package tools

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/owntiles"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

func TestOwnTileTools_BuildThenPlaceBeforeTheApproval(t *testing.T) {
	repo := memSettingsRepo{}
	store := owntiles.NewStore(repo, nil)
	changes := settings.NewChanges(settings.New(repo, nil), nil)
	changes.OwnTile = store.IsWidget
	registry := mcp.ToolRegistry{}
	RegisterCustomizationTools(registry, changes, store)
	RegisterOwnTileTools(registry, store)
	call := func(tool string, args map[string]any) (string, error) {
		res, err := registry[tool].Handler(t.Context(), args)
		if err != nil {
			return "", err
		}
		return res.Content[0].Text, nil
	}
	place := func(widget string) error {
		layout := map[string]any{"version": 1, "pages": []any{map[string]any{"id": "zentrale", "title": "Z", "tiles": []any{
			map[string]any{"widget": widget, "col": 1, "row": 1, "colSpan": 12, "rowSpan": 4},
		}}}}
		_, err := call("change_setting", map[string]any{"key": settings.LayoutKey, "value": layout})
		return err
	}
	require.Error(t, place("own-todo"), "a tile that does not exist cannot be placed")

	out, err := call("build_own_tile", map[string]any{"id": "todo", "title": "To do", "html": "<p>1</p>", "reads": []any{"tasks"}})
	require.NoError(t, err)
	var built struct {
		Widget string
		Tile   tileSummary
	}
	require.NoError(t, json.Unmarshal([]byte(out), &built))
	assert.Equal(t, "own-todo", built.Widget)
	assert.Equal(t, 1, built.Tile.WaitingVersion)
	assert.Zero(t, built.Tile.ShownVersion)
	require.NoError(t, place("own-todo"))

	_, err = call("build_own_tile", map[string]any{"id": "todo", "title": "To do", "html": "<p>1</p>", "reads": []any{"secrets"}})
	require.ErrorContains(t, err, "no data source")

	out, err = call("get_own_tile", map[string]any{"id": "todo", "version": float64(1)})
	require.NoError(t, err)
	assert.Contains(t, out, "1\\u003c/p")
	_, err = call("get_own_tile", map[string]any{"id": "todo", "version": float64(7)})
	require.Error(t, err)
}

// The session must not be able to approve what it wrote.
func TestOwnTileTools_NoToolApproves(t *testing.T) {
	registry := mcp.ToolRegistry{}
	RegisterOwnTileTools(registry, owntiles.NewStore(memSettingsRepo{}, nil))
	assert.Len(t, registry, 2)
	for name := range registry {
		assert.Contains(t, []string{"get_own_tile", "build_own_tile"}, name)
	}
}
