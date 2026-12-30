package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/owntiles"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

type memSettingsRepo map[string]string

func (m memSettingsRepo) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := m[k]
	return v, ok, nil
}
func (m memSettingsRepo) Set(_ context.Context, k, v string) error                { m[k] = v; return nil }
func (m memSettingsRepo) SetSecret(context.Context, string, string, string) error { return nil }
func (m memSettingsRepo) GetSecret(context.Context, string) (string, string, bool, error) {
	return "", "", false, nil
}
func (m memSettingsRepo) ListAll(context.Context) (map[string]string, error) { return m, nil }

func TestCustomizationTools(t *testing.T) {
	svc := settings.New(memSettingsRepo{}, nil)
	registry := mcp.ToolRegistry{}
	RegisterCustomizationTools(registry, settings.NewChanges(svc, nil), owntiles.NewStore(memSettingsRepo{}, nil))
	call := func(tool, args string) (map[string]any, error) {
		t.Helper()
		var in map[string]any
		require.NoError(t, json.Unmarshal([]byte(args), &in))
		res, err := registry[tool].Handler(t.Context(), in)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(res.Content[0].Text), &out))
		return out, nil
	}

	got, err := call("get_customization", `{}`)
	require.NoError(t, err)
	layout := got["layout"].(map[string]any)
	assert.Len(t, layout["pages"], 1, "an unset layout reads as the built-in one")

	// What was read, changed and sent back as an object, is stored as a layout.
	layout["pages"] = append(layout["pages"].([]any), map[string]any{"id": "money", "title": "Money", "tiles": []any{
		map[string]any{"widget": "cost-today", "col": 1, "row": 1, "colSpan": 4, "rowSpan": 3},
	}})
	arg, err := json.Marshal(map[string]any{"key": settings.LayoutKey, "value": layout})
	require.NoError(t, err)
	_, err = call("change_setting", string(arg))
	require.NoError(t, err)
	assert.Contains(t, svc.String(settings.LayoutKey), `"money"`)

	_, err = call("change_setting", `{"key":"notify.taskFailed","value":true}`)
	require.NoError(t, err)
	assert.True(t, svc.Bool("notify.taskFailed"))
	_, err = call("change_setting", `{"key":"usage.budget.weekly","value":25000000}`)
	require.NoError(t, err)
	assert.Equal(t, 25_000_000, svc.Int("usage.budget.weekly"))

	same, err := call("change_setting", `{"key":"notify.taskFailed","value":true}`)
	require.NoError(t, err)
	assert.Equal(t, false, same["changed"])

	var refused *mcp.MCPError
	_, err = call("change_setting", `{"key":"git.allowPush","value":true}`)
	require.ErrorAs(t, err, &refused)
	_, err = call("change_setting", `{"key":"appearance.mode"}`)
	require.ErrorAs(t, err, &refused)

	for range 3 {
		_, err = call("undo_setting_change", `{}`)
		require.NoError(t, err)
	}
	assert.Empty(t, svc.String(settings.LayoutKey))
	assert.False(t, svc.Bool("notify.taskFailed"))
	assert.Zero(t, svc.Int("usage.budget.weekly"))
	_, err = call("undo_setting_change", `{}`)
	require.ErrorAs(t, err, &refused)
}
