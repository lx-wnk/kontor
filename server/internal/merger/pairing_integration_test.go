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

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/scanner"
)

const (
	pairingCWD = "/work/project"
	sessionX   = "9dbb8e1d-0000-4000-8000-000000000001"
	sessionY   = "a8162d35-0000-4000-8000-000000000002"
	sessionZ   = "c7302f11-0000-4000-8000-000000000003"
)

// folderProcess is a claude process in pairingCWD. A record is written when it
// names a session.
type folderProcess struct {
	pid        int
	uptime     int64
	command    string
	explicit   bool // it names the config dir, so it is resolved in another group
	recorded   string
	status     string        // the record's status fields, "" is idle
	recordedAt time.Duration // how long ago the writer of the record started; 0 = with this process
}

// rowsOf lists the folder's processes as Kontor does. transcripts exist from the
// newest to the oldest.
func rowsOf(t *testing.T, transcripts []string, processes ...folderProcess) map[int]sdk.Agent {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	cfg := filepath.Join(home, ".claude")
	projects := filepath.Join(cfg, "projects", parser.EncodePath(pairingCWD))
	require.NoError(t, os.MkdirAll(projects, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(cfg, "sessions"), 0o755))
	for i, id := range transcripts {
		at := time.Now().Add(-time.Duration(i) * time.Minute)
		line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}}`, at.UTC().Format(time.RFC3339))
		path := filepath.Join(projects, id+".jsonl")
		require.NoError(t, os.WriteFile(path, []byte(line+"\n"), 0o600))
		require.NoError(t, os.Chtimes(path, at, at))
	}
	var scanned []scanner.ProcessInfo
	for _, p := range processes {
		info := scanner.ProcessInfo{PID: p.pid, CWD: pairingCWD, Uptime: p.uptime, Command: p.command}
		if p.explicit {
			info.ClaudeConfigDir, info.ClaudeConfigDirKnown = cfg, true
		}
		scanned = append(scanned, info)
		if p.recorded == "" {
			continue
		}
		started := time.Now().Add(-time.Duration(p.uptime) * time.Second)
		updated := time.Now()
		if p.recordedAt != 0 {
			started = time.Now().Add(-p.recordedAt)
			updated = started
		}
		status := p.status
		if status == "" {
			status = `"status":"idle"`
		}
		record := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"startedAt":%d,"statusUpdatedAt":%d,%s}`, p.pid, p.recorded, started.UnixMilli(), updated.UnixMilli(), status)
		require.NoError(t, os.WriteFile(filepath.Join(cfg, "sessions", fmt.Sprintf("%d.json", p.pid)), []byte(record), 0o600))
	}
	m := merger.New(merger.WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) { return scanned, nil }))
	agents, err := m.GetAgents(context.Background(), merger.GetAgentsOpts{})
	require.NoError(t, err)
	rows := map[int]sdk.Agent{}
	for _, a := range agents {
		rows[a.PID] = a
	}
	return rows
}

func TestGetAgents_PairsProcessesOfOneFolder(t *testing.T) {
	const (
		prompt = `"status":"waiting","waitingFor":"permission prompt"`
		busy   = `"status":"busy"`
	)
	xy, xyz := []string{sessionX, sessionY}, []string{sessionX, sessionY, sessionZ}
	cases := []struct {
		name        string
		transcripts []string
		processes   []folderProcess
		want        map[int]string
	}{
		{
			"a guess gets what is left", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude"}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX}},
			map[int]string{1: sessionX, 2: sessionY},
		},
		{
			"also when it is resolved in a group of its own", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude", explicit: true}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX}},
			map[int]string{1: sessionX, 2: sessionY},
		},
		{
			"an MCP server is no session", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude mcp serve"}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX}},
			map[int]string{1: sessionX},
		},
		{
			"open in two terminals: the one at a prompt has the row", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude --resume " + sessionX, recorded: sessionX, status: busy}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX, status: prompt}},
			map[int]string{1: sessionX},
		},
		{
			"open in two terminals: the busy one has the row", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude --resume " + sessionX, recorded: sessionX}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX, status: busy}},
			map[int]string{1: sessionX},
		},
		{
			"open in two terminals: else the youngest has the row", xy,
			[]folderProcess{{pid: 1, uptime: 600, command: "claude", recorded: sessionX}, {pid: 2, uptime: 5, command: "claude --resume " + sessionX, recorded: sessionX}},
			map[int]string{2: sessionX},
		},
		{
			"open in two terminals, found through different config dirs", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude", recorded: sessionX, explicit: true}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX, status: prompt}},
			map[int]string{1: sessionX},
		},
		{
			"open in two terminals next to a third session", xyz,
			[]folderProcess{{pid: 3, uptime: 5, command: "claude", recorded: sessionX}, {pid: 2, uptime: 60, command: "claude", recorded: sessionX}, {pid: 1, uptime: 600, command: "claude", recorded: sessionY}},
			map[int]string{3: sessionX, 1: sessionY},
		},
		{
			"a fork before its first message", xy,
			[]folderProcess{{pid: 1, uptime: 5, command: "claude --resume " + sessionX + " --fork-session", recorded: sessionZ}},
			map[int]string{1: sessionZ},
		},
		{
			"a fork next to the running original", xy,
			[]folderProcess{{pid: 2, uptime: 5, command: "claude --resume " + sessionX + " --fork-session", recorded: sessionZ}, {pid: 1, uptime: 600, command: "claude", recorded: sessionX}},
			map[int]string{1: sessionX, 2: sessionZ},
		},
		{
			"a killed session's record under the PID of an MCP server", xy,
			[]folderProcess{{pid: 1, uptime: 5, command: "claude mcp serve", recorded: sessionX, recordedAt: time.Hour, status: busy}},
			map[int]string{},
		},
		{
			"a killed session's record under the PID of another session", xy,
			[]folderProcess{{pid: 1, uptime: 5, command: "claude --resume " + sessionY, recorded: sessionX, recordedAt: time.Hour, status: busy}},
			map[int]string{1: sessionY},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := map[int]string{}
			for pid, a := range rowsOf(t, tc.transcripts, tc.processes...) {
				got[pid] = a.SessionID
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

// The row of a session open in two terminals shows the prompt, and an empty fork
// is not "Working" on the conversation it came from.
func TestGetAgents_PairedRowReportsItsOwnProcess(t *testing.T) {
	rows := rowsOf(t, []string{sessionX},
		folderProcess{pid: 2, uptime: 5, command: "claude --resume " + sessionX, recorded: sessionX},
		folderProcess{pid: 1, uptime: 600, command: "claude", recorded: sessionX, status: `"status":"waiting","waitingFor":"permission prompt"`})
	assert.Equal(t, sdk.AgentWaitReasonPermission, rows[1].WaitingFor)

	fork := rowsOf(t, []string{sessionX}, folderProcess{pid: 1, uptime: 5, command: "claude --resume " + sessionX + " --fork-session", recorded: sessionZ})[1]
	assert.True(t, fork.StatusReported)
	assert.False(t, fork.Working, "working")
}
