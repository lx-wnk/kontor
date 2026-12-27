package parser

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func said(role, text string) string {
	quoted, _ := json.Marshal(text)
	if role == "user" {
		return `{"type":"user","message":{"role":"user","content":` + string(quoted) + `}}`
	}
	return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":` + string(quoted) + `}]}}`
}

func TestTextSearch_First(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"only in tool output"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"only in thinking"}]}}`,
		`{"type":"user","cwd":"/only/in/metadata","message":{"role":"user","content":"` + strings.Repeat("x", 5<<20) + `"}}`,
		said("user", "Bitte die Änderung am\nCache prüfen"),
		`not json`,
		said("assistant", strings.Repeat("a", 100)+` He said "Stop\now" today `+strings.Repeat("b", 300)),
		said("user", "last line without a newline"),
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600))

	for query, want := range map[string]*Snippet{
		"only in":       nil,
		"nowhere":       nil,
		"\xff":          nil,
		"am cache":      {Before: "Bitte die Änderung ", Match: "am Cache", After: " prüfen"},
		"CACHE":         {Before: "Bitte die Änderung am ", Match: "Cache", After: " prüfen"},
		"änderung":      {Before: "Bitte die ", Match: "Änderung", After: " am Cache prüfen"},
		"ÄÖ":            nil,
		"Ä":             {Before: "Bitte die ", Match: "Ä", After: "nderung am Cache prüfen"},
		`said "stop\no`: {Before: "…" + strings.Repeat("a", 56) + " He ", Match: `said "Stop\no`, After: `w" today ` + strings.Repeat("b", 151) + "…"},
		"a newline":     {Before: "last line without ", Match: "a newline"},
		"a.newline":     nil,
	} {
		got, err := NewTextSearch(query).First(context.Background(), path)
		require.NoError(t, err, query)
		require.Equal(t, want, got, query)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewTextSearch("nowhere").First(ctx, path)
	require.ErrorIs(t, err, context.Canceled)
}
