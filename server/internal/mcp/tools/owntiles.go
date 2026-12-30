package tools

import (
	"context"
	"errors"

	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/owntiles"
)

// RegisterOwnTileTools registers the tools the Kontor session writes tiles with.
// Approving one is no tool: that is the user's decision.
func RegisterOwnTileTools(registry mcp.ToolRegistry, store *owntiles.Store) {
	registry.Register(&mcp.ToolDef{
		Name: "get_own_tile",
		Description: "How to write a tile of the user's own for the Kontor workspace, and the tiles that exist. " +
			"With an id, also the code of that tile: the version shown, or the newest one. Read it before build_own_tile.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":      map[string]any{"type": "string", "description": "Tile id"},
				"version": map[string]any{"type": "integer", "description": "Number of the version whose code to return; default: the one shown, else the newest"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			id, err := mcp.OptionalStringArg(args, "id")
			if err != nil {
				return nil, err
			}
			if id == "" {
				list, err := store.List(ctx)
				if err != nil {
					return nil, err
				}
				return mcp.OK(map[string]any{"guide": owntiles.Guide, "tiles": tileSummaries(list)})
			}
			t, err := store.Get(ctx, id)
			if errors.Is(err, owntiles.ErrNotFound) {
				return nil, mcp.Fail("there is no own tile " + id)
			}
			if err != nil {
				return nil, err
			}
			v := t.Current()
			if n, ok := args["version"].(float64); ok {
				found := false
				for _, other := range t.Versions {
					if other.N == int(n) {
						v, found = other, true
					}
				}
				if !found {
					return nil, mcp.Fail("this version is not kept")
				}
			}
			return mcp.OK(map[string]any{"guide": owntiles.Guide, "tile": tileSummaries([]owntiles.Tile{t})[0], "version": v})
		},
	})
	registry.Register(&mcp.ToolDef{
		Name: "build_own_tile",
		Description: "Write a new tile for the Kontor workspace, or a new version of one, because the user asked for it. " +
			"It shows only after the user looked at a preview and approved it in Kontor; until then an earlier approved version stays. " +
			"Place it with change_setting on workspace.layout, using the returned widget id; that works before the approval too. " +
			"A page of the user's own is a layout page with one wide tile, or several.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":      map[string]any{"type": "string", "description": "Lowercase letters, digits and dashes. An existing id makes a new version of that tile"},
				"title":   map[string]any{"type": "string", "description": "Name of the tile, up to 60 characters"},
				"html":    map[string]any{"type": "string", "description": "Markup, <style> and <script> of the tile, up to 100,000 bytes. The script has no document; read the guide in get_own_tile first"},
				"reads":   map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": owntiles.Sources}, "description": "The data the tile needs; the user sees this list. Ask for nothing it does not use"},
				"colSpan": map[string]any{"type": "integer", "description": "Columns of 12 when the user adds it by hand, default 4"},
				"rowSpan": map[string]any{"type": "integer", "description": "Rows when the user adds it by hand, default 4"},
			},
			"required": []string{"id", "title", "html"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			var d owntiles.Draft
			id, err := mcp.StringArg(args, "id")
			if err != nil {
				return nil, err
			}
			if d.Title, err = mcp.StringArg(args, "title"); err != nil {
				return nil, err
			}
			if d.HTML, err = mcp.StringArg(args, "html"); err != nil {
				return nil, err
			}
			if raw, ok := args["reads"]; ok && raw != nil {
				list, ok := raw.([]any)
				if !ok {
					return nil, mcp.Fail("reads must be a list")
				}
				for _, r := range list {
					s, ok := r.(string)
					if !ok {
						return nil, mcp.Fail("reads must be a list of names")
					}
					d.Reads = append(d.Reads, s)
				}
			}
			if n, ok := args["colSpan"].(float64); ok {
				d.ColSpan = int(n)
			}
			if n, ok := args["rowSpan"].(float64); ok {
				d.RowSpan = int(n)
			}
			t, err := store.Propose(ctx, id, d)
			if errors.Is(err, owntiles.ErrInvalid) {
				return nil, mcp.Fail(err.Error())
			}
			if err != nil {
				return nil, err
			}
			return mcp.OK(map[string]any{
				"widget": owntiles.WidgetPrefix + t.ID,
				"tile":   tileSummaries([]owntiles.Tile{t})[0],
				"note":   "It waits for the user's approval: Settings › General › Own tiles, or the button on the tile. Tell them.",
			})
		},
	})
}

type tileSummary struct {
	ID             string `json:"id"`
	Widget         string `json:"widget"`
	Title          string `json:"title"`
	ShownVersion   int    `json:"shownVersion,omitempty"`
	WaitingVersion int    `json:"waitingVersion,omitempty"`
	Versions       []int  `json:"versions"`
}

func tileSummaries(list []owntiles.Tile) []tileSummary {
	out := make([]tileSummary, len(list))
	for i, t := range list {
		out[i] = tileSummary{ID: t.ID, Widget: owntiles.WidgetPrefix + t.ID, Title: t.Current().Title}
		for _, v := range t.Versions {
			out[i].Versions = append(out[i].Versions, v.N)
			if v.ID == t.Active {
				out[i].ShownVersion = v.N
			}
		}
		if v, ok := t.Waiting(); ok {
			out[i].WaitingVersion = v.N
		}
	}
	return out
}
