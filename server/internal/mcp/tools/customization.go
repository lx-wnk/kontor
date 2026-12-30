package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/owntiles"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

// recentChanges is how many changes get_customization lists; Settings shows all.
const recentChanges = 10

// RegisterCustomizationTools registers the tools the Kontor session changes
// Kontor's looks and harmless settings with.
func RegisterCustomizationTools(registry mcp.ToolRegistry, changes *settings.Changes, tiles *owntiles.Store) {
	registry.Register(&mcp.ToolDef{
		Name: "get_customization",
		Description: "How Kontor is set up for the user, and what change_setting can change: each setting with its value, " +
			"the workspace layout with the widgets it can show, and the latest changes with their ids.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Handler: func(ctx context.Context, _ map[string]any) (*mcp.ToolResult, error) {
			list, err := changes.List(ctx)
			if err != nil {
				return nil, err
			}
			layout := changes.Current(settings.LayoutKey)
			if strings.TrimSpace(layout) == "" {
				layout = settings.DefaultLayout
			}
			own, err := tiles.List(ctx)
			if err != nil {
				return nil, err
			}
			values := []map[string]any{}
			for _, d := range settings.Adjustables() {
				v := map[string]any{"key": d.Key, "type": d.Type, "description": d.Adjustable}
				if d.Key != settings.LayoutKey {
					v["value"], v["default"] = changes.Current(d.Key), d.Default
				}
				if len(d.Enum) > 0 {
					v["options"] = d.Enum
				}
				values = append(values, v)
			}
			return mcp.OK(map[string]any{
				"settings": values,
				"layout":   json.RawMessage(layout),
				"layoutRules": "A page is a grid of 12 columns; col and row start at 1. Tiles must not overlap, a widget appears at most once per page, " +
					"and no tile may be smaller than its widget's minimum. Page ids use lowercase letters, digits and dashes. " +
					"Own tiles (see get_own_tile) are placed by their widget id and need at least 2 columns and 2 rows. " +
					"The page with id zentrale (shown as Ops board) must stay.",
				"widgets":       settings.Widgets,
				"ownTiles":      tileSummaries(own),
				"recentChanges": changeSummaries(list[:min(len(list), recentChanges)]),
			})
		},
	})
	registry.Register(&mcp.ToolDef{
		Name: "change_setting",
		Description: "Change one setting listed by get_customization, because the user asked for it. It applies at once and can be undone. " +
			"For workspace.layout pass the whole layout, not only the changed page; an empty string brings the built-in layout back.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"key":   map[string]any{"type": "string", "description": "Setting key, e.g. appearance.mode"},
				"value": map[string]any{"type": []string{"string", "number", "boolean", "object"}, "description": "New value; for workspace.layout the layout object"},
			},
			"required": []string{"key", "value"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			key, err := mcp.StringArg(args, "key")
			if err != nil {
				return nil, err
			}
			raw, ok := args["value"]
			if !ok || raw == nil {
				return nil, mcp.Fail("value is required")
			}
			value, ok := raw.(string)
			if !ok { // numbers, booleans and the layout are stored in their JSON form
				b, err := json.Marshal(raw)
				if err != nil {
					return nil, mcp.Fail("value: " + err.Error())
				}
				value = string(b)
			}
			return changeResult(changes.Set(ctx, key, value))
		},
	})
	registry.Register(&mcp.ToolDef{
		Name: "undo_setting_change",
		Description: "Undo a change made with change_setting. Without an id, the newest one still in force. " +
			"With the id of an older change, it brings back the value from before that change, also over later edits.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"id": map[string]any{"type": "string", "description": "Change id from get_customization or change_setting"}},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			id, err := mcp.OptionalStringArg(args, "id")
			if err != nil {
				return nil, err
			}
			return changeResult(changes.Undo(ctx, id, settings.BySession))
		},
	})
}

func changeResult(ch *settings.Change, err error) (*mcp.ToolResult, error) {
	var verr *settings.ValidationError
	switch {
	case errors.As(err, &verr):
		return nil, mcp.Fail(verr.Error())
	case errors.Is(err, settings.ErrChangeNotFound):
		return nil, mcp.Fail("there is no such change to undo")
	case err != nil:
		return nil, err
	case ch == nil:
		return mcp.OK(map[string]any{"changed": false, "note": "the setting already has this value"})
	}
	return mcp.OK(map[string]any{"changed": true, "change": changeSummaries([]settings.Change{*ch})[0]})
}

// changeSummaries leaves out the layouts themselves: undoing needs only the id.
func changeSummaries(list []settings.Change) []settings.Change {
	out := make([]settings.Change, len(list))
	for i, c := range list {
		if c.Key == settings.LayoutKey {
			c.Before, c.After = "", ""
		}
		out[i] = c
	}
	return out
}
