package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
)

func TestReadSessionStatus(t *testing.T) {
	const sid = "7a5a54b3-af51-45d1-ab31-460d6842c2eb"
	since := time.Now().Add(-time.Minute).UnixMilli()
	record := func(fields string, at int64) string {
		return fmt.Sprintf(`{"pid":21396,"sessionId":%q,"statusUpdatedAt":%d%s}`, sid, at, fields)
	}
	cases := []struct {
		name      string
		record    string // "" = no file
		sessionID string
		want      sdk.AgentStatus // "" = not reported
		wantFor   sdk.AgentWaitReason
	}{
		{"busy", record(`,"status":"busy"`, since), sid, sdk.AgentStatusActive, ""},
		{"idle", record(`,"status":"idle"`, since), sid, sdk.AgentStatusIdle, ""},
		{"a background command outlives the turn", record(`,"status":"shell"`, since), sid, sdk.AgentStatusIdle, ""},
		{"idle ignores a leftover reason", record(`,"status":"idle","waitingFor":"permission prompt"`, since), sid, sdk.AgentStatusIdle, ""},
		{"permission", record(`,"status":"waiting","waitingFor":"permission prompt"`, since), sid, sdk.AgentStatusWaiting, sdk.AgentWaitReasonPermission},
		{"question", record(`,"status":"waiting","waitingFor":"input needed"`, since), sid, sdk.AgentStatusWaiting, sdk.AgentWaitReasonQuestion},
		{"dialog", record(`,"status":"waiting","waitingFor":"dialog open"`, since), sid, sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"unknown reason", record(`,"status":"waiting","waitingFor":"moon phase"`, since), sid, sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"no reason, before 2.1.162", record(`,"status":"waiting"`, since), sid, sdk.AgentStatusWaiting, sdk.AgentWaitReasonTerminal},
		{"no file", "", sid, "", ""},
		{"broken file", `{"pid":21396,"sess`, sid, "", ""},
		{"changed field type", record(`,"status":7`, since), sid, "", ""},
		{"no status", record("", since), sid, "", ""},
		{"unknown status", record(`,"status":"dreaming"`, since), sid, "", ""},
		{"no time of the status", record(`,"status":"busy"`, 0), sid, "", ""},
		{"another session", record(`,"status":"busy"`, since), "00000000-0000-4000-8000-000000000000", "", ""},
		{"left by an earlier process with this PID", record(`,"status":"busy"`, time.Now().Add(-time.Hour).UnixMilli()), sid, "", ""},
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
			got, ok := ReadSessionStatus(SessionRequest{PID: 21396, UptimeSeconds: 120, ClaudeConfigDir: dir}, tc.sessionID)
			if ok != (tc.want != "") || got.Status != tc.want || got.WaitingFor != tc.wantFor {
				t.Fatalf("got %+v, ok=%v; want status %q for %q", got, ok, tc.want, tc.wantFor)
			}
			if ok && got.Since.UnixMilli() != since {
				t.Fatalf("since = %v, want the time of the status change", got.Since)
			}
		})
	}
}
