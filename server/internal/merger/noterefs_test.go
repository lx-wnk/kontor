package merger_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/scanner"
)

func toolLine(t *testing.T, sessionID string, at time.Time, name string, input map[string]string) string {
	t.Helper()
	in, err := json.Marshal(input)
	require.NoError(t, err)
	line, err := json.Marshal(map[string]any{
		"type": "assistant", "sessionId": sessionID, "timestamp": at.UTC().Format(time.RFC3339Nano),
		"message": map[string]any{
			"role":    "assistant",
			"content": []map[string]any{{"type": "tool_use", "id": "t", "name": name, "input": json.RawMessage(in)}},
		},
	})
	require.NoError(t, err)
	return string(line) + "\n"
}

// NoteRefs covers the whole session, not the ten-minute hub window, and both
// live and finished (tracked) sessions.
func TestNoteRefs_ListsTheVaultNotesOfEveryTrackedSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	const sessionID = "33333333-2222-3333-4444-555555555555"
	const pid = 6262
	cwd := filepath.Join(home, "work", "project")
	projectDir := filepath.Join(home, ".claude", "projects", parser.EncodePath(cwd))
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	hourAgo := time.Now().Add(-time.Hour)
	now := time.Now()
	lines := toolLine(t, sessionID, hourAgo, "Read", map[string]string{"file_path": "/Users/me/Vault/claude-memory/a.md"}) +
		toolLine(t, sessionID, now, "mcp__obsidian__obsidian_edit_note", map[string]string{"path": "claude-memory/b.md"}) +
		toolLine(t, sessionID, now, "mcp__obsidian__obsidian_read_note", map[string]string{"path": "other/c.md"}) +
		toolLine(t, sessionID, now, "Read", map[string]string{"file_path": "/Users/me/repo/README.md"}) +
		toolLine(t, sessionID, hourAgo.Add(time.Minute), "mcp__kontor__obsidian_write", map[string]string{"path": "c.md", "content": "x"})
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, sessionID+".jsonl"), []byte(lines), 0o644))
	discDir := filepath.Join(home, ".claude", "dashboard-channel")
	require.NoError(t, os.MkdirAll(discDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(discDir, "6262.json"), []byte(`{"port":1}`), 0o644))

	var procs []scanner.ProcessInfo
	m := merger.New(
		merger.WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) { return procs, nil }),
		merger.WithNotePathFn(func(p string) (string, bool) { return strings.CutPrefix(p, "claude-memory/") }),
	)
	want := []merger.NoteRef{
		{SessionID: sessionID, Path: "b.md", Kind: sdk.NoteTouchKindWrite},
		{SessionID: sessionID, Path: "c.md", Kind: sdk.NoteTouchKindWrite},
		{SessionID: sessionID, Path: "a.md", Kind: sdk.NoteTouchKindRead},
	}
	strip := func(refs []merger.NoteRef) []merger.NoteRef {
		out := make([]merger.NoteRef, len(refs))
		for i, r := range refs {
			assert.False(t, r.At.IsZero())
			r.At = time.Time{}
			out[i] = r
		}
		return out
	}

	procs = []scanner.ProcessInfo{{PID: pid, CWD: cwd, Uptime: 30, Provider: sdk.ProviderClaude}}
	live, err := m.NoteRefs(context.Background())
	require.NoError(t, err)
	assert.Equal(t, want, strip(live), "live session: every vault note of the session, newest first")

	procs = nil
	finished, err := m.NoteRefs(context.Background())
	require.NoError(t, err)
	assert.Equal(t, want, strip(finished), "a finished tracked session keeps its notes")
}

func TestNoteRefs_WithoutANotePathThereAreNone(t *testing.T) {
	m := merger.New(merger.WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) { return nil, nil }))
	refs, err := m.NoteRefs(context.Background())
	require.NoError(t, err)
	assert.Empty(t, refs)
}
