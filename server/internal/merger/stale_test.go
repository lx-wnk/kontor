package merger

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/scanner"
)

func newTestTracker(sessions map[string]*parser.SessionData) *staleTracker {
	t := newStaleTracker()
	t.parseFn = func(path string) (*parser.SessionData, error) { return sessions[path], nil }
	return t
}

func TestStaleTracker_EmitsFinishedForDeadChannelAgent(t *testing.T) {
	tr := newTestTracker(
		map[string]*parser.SessionData{
			"/p/s1.jsonl": {SessionID: "s1", LastActivity: time.Now(), Model: "claude-opus-4-8"},
		},
	)
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl", projectPath: "/proj", provider: sdk.ProviderClaude})

	stale := tr.buildStale(map[int]bool{}, 0, nil, nil) // pid 42 no longer live

	if len(stale) != 1 {
		t.Fatalf("want 1 stale agent, got %d", len(stale))
	}
	if stale[0].Status != sdk.AgentStatusFinished {
		t.Errorf("status = %q, want finished", stale[0].Status)
	}
	if stale[0].SessionID != "s1" || stale[0].PID != 42 {
		t.Errorf("got sessionID=%q pid=%d", stale[0].SessionID, stale[0].PID)
	}
	if !stale[0].ChannelAvailable || stale[0].LiveInjectable {
		t.Errorf("want ChannelAvailable=true LiveInjectable=false, got %v/%v", stale[0].ChannelAvailable, stale[0].LiveInjectable)
	}
}

func TestStaleTracker_DismissForgets(t *testing.T) {
	tr := newTestTracker(map[string]*parser.SessionData{"/p/s1.jsonl": {SessionID: "s1", LastActivity: time.Now()}})
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl"})

	if got := tr.buildStale(map[int]bool{}, 0, nil, nil); len(got) != 1 {
		t.Fatalf("want 1 stale agent before dismiss, got %d", len(got))
	}

	tr.dismiss(42)

	if got := tr.buildStale(map[int]bool{}, 0, nil, nil); len(got) != 0 {
		t.Fatalf("want tracker to have forgotten pid 42 after dismiss, got %d", len(got))
	}
}

func TestStaleTracker_RetainsOnParseErrorThenEmitsWhenParseSucceeds(t *testing.T) {
	tr := newTestTracker(nil)
	tr.parseFn = func(path string) (*parser.SessionData, error) { return nil, errors.New("boom") }
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl", projectPath: "/proj", provider: sdk.ProviderClaude})

	if got := tr.buildStale(map[int]bool{}, 0, nil, nil); len(got) != 0 {
		t.Fatalf("want 0 on parse error, got %d", len(got))
	}
	// still erroring: tracker must retain the pid (retry, not forget)
	if got := tr.buildStale(map[int]bool{}, 0, nil, nil); len(got) != 0 {
		t.Fatalf("want 0 on second parse error, got %d", len(got))
	}

	// flip parseFn to a valid session: retention proven by emitting now
	tr.parseFn = func(path string) (*parser.SessionData, error) {
		return &parser.SessionData{SessionID: "s1", LastActivity: time.Now()}, nil
	}
	stale := tr.buildStale(map[int]bool{}, 0, nil, nil)
	if len(stale) != 1 {
		t.Fatalf("want 1 finished agent after parse recovers, got %d", len(stale))
	}
	if stale[0].SessionID != "s1" || stale[0].PID != 42 {
		t.Errorf("got sessionID=%q pid=%d", stale[0].SessionID, stale[0].PID)
	}
}

func TestStaleTracker_SkipsWhenSessionIDEmpty(t *testing.T) {
	tr := newTestTracker(
		map[string]*parser.SessionData{"/p/s1.jsonl": {}},
	)
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl"})

	if got := tr.buildStale(map[int]bool{}, 0, nil, nil); len(got) != 0 {
		t.Fatalf("want 0 for empty SessionID, got %d", len(got))
	}
}

func TestStaleTracker_SkipsLivePID(t *testing.T) {
	tr := newTestTracker(map[string]*parser.SessionData{"/p/s1.jsonl": {SessionID: "s1", LastActivity: time.Now()}})
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl"})

	stale := tr.buildStale(map[int]bool{42: true}, 0, nil, nil) // pid 42 still live
	if len(stale) != 0 {
		t.Fatalf("want 0 (pid still live), got %d", len(stale))
	}
}

func TestStaleTracker_FinishedAgentCarriesRecentNotes(t *testing.T) {
	tr := newTestTracker(map[string]*parser.SessionData{
		"/p/s1.jsonl": {
			SessionID:    "s1",
			LastActivity: time.Now(),
			Notes:        []parser.NoteTouch{{Path: "claude-memory/a.md", Kind: sdk.NoteTouchKindWrite, At: time.Now()}},
		},
	})
	tr.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl", projectPath: "/proj", provider: sdk.ProviderClaude})

	stale := tr.buildStale(map[int]bool{}, 0, rootRelative, nil)
	if len(stale) != 1 || len(stale[0].RecentNotes) != 1 || stale[0].RecentNotes[0].Path != "a.md" {
		t.Fatalf("want one finished agent carrying a.md, got %+v", stale)
	}
}

func TestRunningSessionIDs_LeavesOutFinishedAgents(t *testing.T) {
	const live = "11111111-2222-3333-4444-555555555555"
	m := New(WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) {
		return []scanner.ProcessInfo{{PID: 7, CWD: t.TempDir(), Command: "claude --session-id " + live}}, nil
	}))
	m.tracker = newTestTracker(map[string]*parser.SessionData{"/p/s1.jsonl": {SessionID: "s1", LastActivity: time.Now()}})
	m.tracker.record(42, liveSnapshot{sessionID: "s1", path: "/p/s1.jsonl"})

	ids, err := m.RunningSessionIDs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || !ids[live] {
		t.Fatalf("running = %v, want only %s", ids, live)
	}
}

// Two terminals have x open and one of them held y before: it has no row now, but it has not finished.
func TestGetAgents_SecondTerminalOfASessionIsNotFinished(t *testing.T) {
	const x = "11111111-2222-3333-4444-555555555555"
	cfg := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	if err := os.MkdirAll(filepath.Join(cfg, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{1, 2} {
		record := fmt.Sprintf(`{"sessionId":%q,"startedAt":%d}`, x, time.Now().UnixMilli())
		if err := os.WriteFile(filepath.Join(cfg, "sessions", fmt.Sprintf("%d.json", pid)), []byte(record), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := New(WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) {
		return []scanner.ProcessInfo{{PID: 1, Uptime: 600, CWD: "/w", Command: "claude --resume " + x}, {PID: 2, Uptime: 5, CWD: "/w", Command: "claude --resume " + x}}, nil
	}))
	m.tracker = newTestTracker(map[string]*parser.SessionData{"/p/y.jsonl": {SessionID: "y", LastActivity: time.Now()}})
	m.tracker.record(1, liveSnapshot{sessionID: "y", path: "/p/y.jsonl"})

	agents, err := m.GetAgents(t.Context(), GetAgentsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].PID != 2 || agents[0].SessionID != x {
		t.Fatalf("agents = %+v, want only pid 2 with %s", agents, x)
	}
}
