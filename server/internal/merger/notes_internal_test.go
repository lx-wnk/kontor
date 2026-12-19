package merger

import (
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/scanner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rootRelative(p string) (string, bool) { return strings.CutPrefix(p, "claude-memory/") }

func TestAgentNotes(t *testing.T) {
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	touches := []parser.NoteTouch{
		{Path: "claude-memory/a.md", Kind: sdk.NoteTouchKindRead, At: now.Add(-time.Minute)},
		{Path: "other/b.md", Kind: sdk.NoteTouchKindWrite, At: now.Add(-time.Minute)},
		{Path: "claude-memory/old.md", Kind: sdk.NoteTouchKindRead, At: now.Add(-parser.NoteWindow - time.Second)},
	}

	t.Run("keeps in-window notes under the root, root-relative", func(t *testing.T) {
		assert.Equal(t, []sdk.NoteTouch{
			{Path: "a.md", Kind: sdk.NoteTouchKindRead, At: now.Add(-time.Minute).Format(time.RFC3339)},
		}, agentNotes(touches, rootRelative, now))
	})

	t.Run("maps an absolute file path through the vault folder it names", func(t *testing.T) {
		disk := []parser.NoteTouch{
			{Path: "/Users/me/Vault/claude-memory/x/a.md", Kind: sdk.NoteTouchKindWrite, At: now},
			{Path: "/Users/me/repo/docs/a.md", Kind: sdk.NoteTouchKindRead, At: now},
		}
		assert.Equal(t, []sdk.NoteTouch{
			{Path: "x/a.md", Kind: sdk.NoteTouchKindWrite, At: now.Format(time.RFC3339)},
		}, agentNotes(disk, rootRelative, now))
	})

	t.Run("takes a root-relative touch as it is, cleaned, and refuses one that escapes", func(t *testing.T) {
		rootRel := []parser.NoteTouch{
			{Path: "x/../b.md", Kind: sdk.NoteTouchKindWrite, At: now, RootRelative: true},
			{Path: "../outside.md", Kind: sdk.NoteTouchKindRead, At: now, RootRelative: true},
			{Path: "/abs.md", Kind: sdk.NoteTouchKindRead, At: now, RootRelative: true},
		}
		assert.Equal(t, []sdk.NoteTouch{
			{Path: "b.md", Kind: sdk.NoteTouchKindWrite, At: now.Format(time.RFC3339)},
		}, agentNotes(rootRel, rootRelative, now))
	})

	t.Run("no path function means no notes", func(t *testing.T) {
		assert.Nil(t, agentNotes(touches, nil, now))
	})
}

func TestBuildAgentCarriesRecentNotes(t *testing.T) {
	m := New(WithNotePathFn(rootRelative))
	session := &parser.SessionData{
		SessionID:    "s1",
		LastActivity: time.Now(),
		Notes:        []parser.NoteTouch{{Path: "claude-memory/a.md", Kind: sdk.NoteTouchKindRead, At: time.Now()}},
	}
	a := m.buildAgent(scanner.ProcessInfo{PID: 999999, CWD: "/repo/p"}, session, resolveExtra{}, 0)
	require.Len(t, a.RecentNotes, 1)
	assert.Equal(t, "a.md", a.RecentNotes[0].Path)
}
