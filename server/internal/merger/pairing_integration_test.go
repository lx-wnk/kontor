package merger_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/scanner"
)

// TestGetAgents_GuessNeverTakesARecordedSession: a younger process without a
// record used to claim the newest transcript of the folder, and the session that
// owns it was then listed under an older conversation's ID.
func TestGetAgents_GuessNeverTakesARecordedSession(t *testing.T) {
	const (
		current = "9dbb8e1d-0000-4000-8000-000000000001"
		older   = "a8162d35-0000-4000-8000-000000000002"
		session = 7431
		other   = 7732
	)
	cases := []struct {
		name    string
		command string // of the younger process without a record
		dir     bool   // it names the config dir explicitly, so it is resolved in another group
		want    map[int]string
	}{
		{"an unnamed session gets what is left", "claude", false, map[int]string{session: current, other: older}},
		{"also when it is resolved in a group of its own", "claude", true, map[int]string{session: current, other: older}},
		{"an MCP server is no session", "claude mcp serve", false, map[int]string{session: current}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			const cwd = "/work/project"
			cfg := filepath.Join(home, ".claude")
			projects := filepath.Join(cfg, "projects", parser.EncodePath(cwd))
			require.NoError(t, os.MkdirAll(projects, 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(cfg, "sessions"), 0o755))
			for id, age := range map[string]time.Duration{current: 0, older: time.Minute} {
				at := time.Now().Add(-age)
				line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}}`, at.UTC().Format(time.RFC3339))
				path := filepath.Join(projects, id+".jsonl")
				require.NoError(t, os.WriteFile(path, []byte(line+"\n"), 0o600))
				require.NoError(t, os.Chtimes(path, at, at))
			}
			record := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"status":"busy","statusUpdatedAt":%d}`, session, current, time.Now().UnixMilli())
			require.NoError(t, os.WriteFile(filepath.Join(cfg, "sessions", fmt.Sprintf("%d.json", session)), []byte(record), 0o600))

			young := scanner.ProcessInfo{PID: other, CWD: cwd, Uptime: 5, Command: tc.command}
			if tc.dir {
				young.ClaudeConfigDir, young.ClaudeConfigDirKnown = cfg, true
			}
			m := merger.New(merger.WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) {
				return []scanner.ProcessInfo{young, {PID: session, CWD: cwd, Uptime: 600, Command: "claude"}}, nil
			}))
			agents, err := m.GetAgents(context.Background(), merger.GetAgentsOpts{})
			require.NoError(t, err)
			got := map[int]string{}
			for _, a := range agents {
				got[a.PID] = a.SessionID
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
