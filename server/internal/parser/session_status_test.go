package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/platform"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

func TestRecordedSession_ReportedStatus(t *testing.T) {
	const sid = "7a5a54b3-af51-45d1-ab31-460d6842c2eb"
	since := time.Now().Add(-time.Minute).UnixMilli()
	started := time.Now().Add(-2 * time.Minute).UnixMilli()
	record := func(fields string, at int64) string {
		return fmt.Sprintf(`{"pid":21396,"sessionId":%q,"startedAt":%d,"statusUpdatedAt":%d%s}`, sid, started, at, fields)
	}
	cases := []struct {
		name    string
		record  string          // "" = no file
		want    sdk.AgentStatus // "" = not reported
		wantFor sdk.AgentWaitReason
	}{
		{"busy", record(`,"status":"busy"`, since), sdk.AgentStatusActive, ""},
		{"idle", record(`,"status":"idle"`, since), sdk.AgentStatusIdle, ""},
		{"a background command outlives the turn", record(`,"status":"shell"`, since), sdk.AgentStatusIdle, ""},
		{"idle ignores a leftover reason", record(`,"status":"idle","waitingFor":"permission prompt"`, since), sdk.AgentStatusIdle, ""},
		{"permission", record(`,"status":"waiting","waitingFor":"permission prompt"`, since), sdk.AgentStatusWaiting, sdk.AgentWaitReasonPermission},
		{"question", record(`,"status":"waiting","waitingFor":"input needed"`, since), sdk.AgentStatusWaiting, sdk.AgentWaitReasonQuestion},
		{"dialog", record(`,"status":"waiting","waitingFor":"dialog open"`, since), sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"unknown reason", record(`,"status":"waiting","waitingFor":"moon phase"`, since), sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"no reason, before 2.1.162", record(`,"status":"waiting"`, since), sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"no file", "", "", ""},
		{"broken file", `{"pid":21396,"sess`, "", ""},
		{"changed field type", record(`,"status":7`, since), "", ""},
		{"no status", record("", since), "", ""},
		{"unknown status", record(`,"status":"dreaming"`, since), "", ""},
		{"no time of the status", record(`,"status":"busy"`, 0), "", ""},
		{"left by an earlier process with this PID", fmt.Sprintf(`{"pid":21396,"sessionId":%q,"startedAt":%d,"statusUpdatedAt":%d,"status":"busy"}`, sid, started-3600_000, since), "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			if tc.record != "" {
				if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "sessions", "21396.json"), []byte(tc.record), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, ok := RecordedSession(SessionRequest{PID: 21396, UptimeSeconds: 120, ClaudeConfigDir: dir}).ReportedStatus()
			if ok != (tc.want != "") || got.Status != tc.want || got.WaitingFor != tc.wantFor {
				t.Fatalf("got %+v, ok=%v; want status %q for %q", got, ok, tc.want, tc.wantFor)
			}
			if ok && got.Since.UnixMilli() != since {
				t.Fatalf("since = %v, want the time of the status change", got.Since)
			}
		})
	}
}

// The test process stands in for a session: its start is asked from the system.
func TestOwnSession(t *testing.T) {
	const sid = "7a5a54b3-af51-45d1-ab31-460d6842c2eb"
	for name, tc := range map[string]struct {
		started time.Time
		ticks   string
		want    bool
	}{
		"its own record":               {time.Now(), `"0"`, true},
		"left by a killed process":     {time.Now().Add(-time.Hour), `"0"`, false},
		"another form of ticks":        {time.Now(), `{"a":1}`, true},
		"own, the clock was set since": {time.Now().Add(-time.Hour), `"` + proc.StartTicks(os.Getpid()) + `"`, platform.IsLinux},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
				t.Fatal(err)
			}
			record := fmt.Sprintf(`{"sessionId":%q,"startedAt":%d,"procStart":%s}`, sid, tc.started.UnixMilli(), tc.ticks)
			if err := os.WriteFile(filepath.Join(dir, "sessions", fmt.Sprintf("%d.json", os.Getpid())), []byte(record), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, ok := OwnSession(os.Getpid(), dir); ok != tc.want || ok && got.SessionID != sid {
				t.Fatalf("got %+v, ok=%v; want ok=%v", got, ok, tc.want)
			}
		})
	}
}
