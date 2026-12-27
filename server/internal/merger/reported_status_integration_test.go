package merger_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/testsupport/fakespawn"
)

// TestGetAgents_ReportedStatus: what Claude Code says about a session beats the age of its last log line.
func TestGetAgents_ReportedStatus(t *testing.T) {
	openCall := `{"type":"assistant","timestamp":"TS","message":{"role":"assistant","model":"claude-opus-5-6","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"sleep 900"}}]}}`
	answered := `{"type":"assistant","timestamp":"TS","message":{"role":"assistant","model":"claude-opus-5-6","stop_reason":"end_turn","content":[{"type":"text","text":"Done."}]}}`
	interrupted := `{"type":"user","timestamp":"TS","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`

	cases := []struct {
		name   string
		log    string
		age    time.Duration
		record string // "" = the CLI writes none

		status     sdk.AgentStatus
		working    bool
		waitingFor sdk.AgentWaitReason
		permission bool
		dialog     bool
	}{
		{name: "a tool that runs for ten minutes is active", log: openCall, age: 10 * time.Minute, record: `"status":"busy"`, status: sdk.AgentStatusActive, working: true},
		{name: "at a permission prompt", log: openCall, record: `"status":"waiting","waitingFor":"permission prompt"`, status: sdk.AgentStatusWaiting, waitingFor: sdk.AgentWaitReasonPermission, permission: true},
		{name: "at a permission prompt for an hour", log: openCall, age: time.Hour, record: `"status":"waiting","waitingFor":"permission prompt"`, status: sdk.AgentStatusWaiting, waitingFor: sdk.AgentWaitReasonPermission, permission: true},
		{name: "at a question", log: openCall, record: `"status":"waiting","waitingFor":"input needed"`, status: sdk.AgentStatusWaiting, waitingFor: sdk.AgentWaitReasonQuestion},
		{name: "at another dialog", log: answered, record: `"status":"waiting","waitingFor":"dialog open"`, status: sdk.AgentStatusWaiting, waitingFor: sdk.AgentWaitReasonTerminal, dialog: true},
		{name: "just finished", log: answered, record: `"status":"idle"`, status: sdk.AgentStatusActive},
		{name: "finished two minutes ago", log: answered, age: 2 * time.Minute, record: `"status":"idle"`, status: sdk.AgentStatusWaiting},
		{name: "finished ten minutes ago", log: answered, age: 10 * time.Minute, record: `"status":"idle"`, status: sdk.AgentStatusIdle},
		{name: "interrupted by the user", log: interrupted, record: `"status":"idle"`, status: sdk.AgentStatusActive},
		{name: "no record: guessed from the log", log: openCall, age: 10 * time.Minute, status: sdk.AgentStatusIdle, working: true},
		{name: "unknown status: guessed from the log", log: openCall, age: 2 * time.Minute, record: `"status":"dreaming"`, status: sdk.AgentStatusWaiting, working: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := fakespawn.New(t)
			ag := fs.Spawn(fakespawn.SpawnOpts{NoChannel: true})
			at := time.Now().Add(-tc.age)
			line := strings.ReplaceAll(tc.log, "TS", at.UTC().Format(time.RFC3339))
			require.NoError(t, os.WriteFile(ag.JSONLPath, []byte(line+"\n"), 0o600))
			require.NoError(t, os.Chtimes(ag.JSONLPath, at, at))
			since := time.Now().Add(-10 * time.Second)
			if tc.record != "" {
				dir := filepath.Join(fs.Home, ".claude", "sessions")
				require.NoError(t, os.MkdirAll(dir, 0o755))
				rec := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"startedAt":%d,"statusUpdatedAt":%d,%s}`, ag.PID, ag.SessionID, time.Now().UnixMilli(), since.UnixMilli(), tc.record)
				require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", ag.PID)), []byte(rec), 0o600))
			}

			agents, err := merger.New(merger.WithScanFn(fs.ScanFn())).GetAgents(context.Background(), merger.GetAgentsOpts{})
			require.NoError(t, err)
			require.Len(t, agents, 1)
			a := agents[0]
			assert.Equal(t, tc.status, a.Status)
			assert.Equal(t, tc.working, a.Working, "working")
			assert.Equal(t, tc.waitingFor, a.WaitingFor)
			assert.Equal(t, tc.permission, a.AwaitingTerminalPermission, "awaitingTerminalPermission")
			assert.Equal(t, tc.dialog, a.AwaitingTerminalDialog, "awaitingTerminalDialog")
			if tc.waitingFor != "" {
				assert.Equal(t, since.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano), a.WaitingSince)
			} else {
				assert.Empty(t, a.WaitingSince)
			}
			if tc.permission {
				assert.Equal(t, since.UTC().Format(time.RFC3339), a.TerminalPermissionAt)
			}
		})
	}
}
