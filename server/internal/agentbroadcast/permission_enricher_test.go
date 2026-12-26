package agentbroadcast_test

import (
	"context"
	"testing"
	"time"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/agentbroadcast"
)

type fakeBridge struct {
	pending      map[string][]sdk.PendingPermission
	atTerminal   map[string]time.Time
	terminalTool map[string]string
	armed        map[string]bool
	swept        int
}

func (f *fakeBridge) StateForSession(sessionID string) ([]sdk.PendingPermission, time.Time, string, bool) {
	return f.pending[sessionID], f.atTerminal[sessionID], f.terminalTool[sessionID], f.armed[sessionID]
}

func (f *fakeBridge) SweepExpired() { f.swept++ }

var promptedAt = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func strPtr(s string) *string { return &s }

func TestPermissionBridgeEnricherAttachesHeldRequests(t *testing.T) {
	bridge := &fakeBridge{
		pending: map[string][]sdk.PendingPermission{
			"s1": {{ID: "r1", Tool: "Bash", Pattern: strPtr("npm publish")}},
		},
	}
	agents := []sdk.Agent{{SessionID: "s1"}, {SessionID: "s2"}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if len(agents[0].HeldPermissions) != 1 || agents[0].HeldPermissions[0].ID != "r1" {
		t.Fatalf("agent s1 pending = %+v, want the held request", agents[0].HeldPermissions)
	}
	if len(agents[1].HeldPermissions) != 0 {
		t.Fatalf("agent s2 picked up %d requests belonging to another session", len(agents[1].HeldPermissions))
	}
}

// A hook hold must never be merged into PendingPermissions: those are
// database-backed pipeline rows that resolve through a different endpoint, and
// sharing the slice let a hook id ride along in the pipeline's bulk-resolve
// payload.
func TestPermissionBridgeEnricherKeepsTheTwoOriginsApart(t *testing.T) {
	bridge := &fakeBridge{
		pending: map[string][]sdk.PendingPermission{
			"s1": {{ID: "hook-1", Tool: "Bash"}},
		},
	}
	agents := []sdk.Agent{{
		SessionID:          "s1",
		PendingPermissions: []sdk.PendingPermission{{ID: "pipeline-1", Tool: "Edit"}},
	}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if len(agents[0].PendingPermissions) != 1 || agents[0].PendingPermissions[0].ID != "pipeline-1" {
		t.Fatalf("the pipeline list was touched: %+v", agents[0].PendingPermissions)
	}
	if len(agents[0].HeldPermissions) != 1 || agents[0].HeldPermissions[0].ID != "hook-1" {
		t.Fatalf("held = %+v, want exactly the hook request", agents[0].HeldPermissions)
	}
}

// Expiry is driven from the tick rather than from a read, so a session nobody
// polls still gets its notice cleaned up.
func TestPermissionBridgeEnricherSweepsOncePerTick(t *testing.T) {
	bridge := &fakeBridge{}
	agents := []sdk.Agent{{SessionID: "s1"}, {SessionID: "s2"}}

	enrich := agentbroadcast.NewPermissionBridgeEnricher(bridge)
	enrich(context.Background(), agents)
	enrich(context.Background(), agents)

	if bridge.swept != 2 {
		t.Fatalf("swept %d times for 2 ticks, want 2", bridge.swept)
	}
}

func TestPermissionBridgeEnricherReportsArmedState(t *testing.T) {
	bridge := &fakeBridge{armed: map[string]bool{"s1": true}}
	agents := []sdk.Agent{{SessionID: "s1"}, {SessionID: "s2"}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if !agents[0].PermissionBridgeArmed {
		t.Fatal("s1 is armed but was not reported as such")
	}
	if agents[1].PermissionBridgeArmed {
		t.Fatal("s2 was reported armed without being armed")
	}
}

func TestPermissionBridgeEnricherFlagsTheTerminalPrompt(t *testing.T) {
	bridge := &fakeBridge{atTerminal: map[string]time.Time{"s1": promptedAt}}
	agents := []sdk.Agent{{SessionID: "s1"}, {SessionID: "s2"}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if !agents[0].AwaitingTerminalPermission {
		t.Fatal("s1 is waiting at its terminal but was not flagged")
	}
	if got := agents[0].TerminalPermissionAt; got != "2026-12-26T09:00:00Z" {
		t.Fatalf("terminalPermissionAt = %q, want the time of the notice", got)
	}
	if agents[1].AwaitingTerminalPermission {
		t.Fatal("s2 was flagged without a notice of its own")
	}
}

// The no-hooks path must compose away rather than annotate nothing at cost.
func TestPermissionBridgeEnricherIsNilWithoutABridge(t *testing.T) {
	if agentbroadcast.NewPermissionBridgeEnricher(nil) != nil {
		t.Fatal("a nil bridge produced a non-nil enricher")
	}
}

// An agent with no session id has nothing to match on and must be left alone.
func TestPermissionBridgeEnricherSkipsSessionlessAgents(t *testing.T) {
	bridge := &fakeBridge{
		pending:    map[string][]sdk.PendingPermission{"": {{ID: "r1"}}},
		atTerminal: map[string]time.Time{"": promptedAt},
	}
	agents := []sdk.Agent{{SessionID: ""}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if len(agents[0].HeldPermissions) != 0 || agents[0].AwaitingTerminalPermission {
		t.Fatalf("a sessionless agent was annotated: %+v", agents[0])
	}
}

// The client may only offer a standing grant for the call the prompt is about,
// so the tool id the bridge correlated has to reach the agent.
func TestPermissionBridgeEnricherCarriesTheTerminalToolUse(t *testing.T) {
	bridge := &fakeBridge{
		atTerminal:   map[string]time.Time{"s1": promptedAt},
		terminalTool: map[string]string{"s1": "toolu_9"},
	}
	agents := []sdk.Agent{{SessionID: "s1"}, {SessionID: "s2"}}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if agents[0].TerminalPermissionToolUseID != "toolu_9" {
		t.Fatalf("terminalPermissionToolUseId = %q, want toolu_9", agents[0].TerminalPermissionToolUseID)
	}
	if agents[1].TerminalPermissionToolUseID != "" {
		t.Fatalf("agent s2 picked up %q from another session", agents[1].TerminalPermissionToolUseID)
	}
}

// A session that reports its own state is at a prompt exactly while it says so:
// a hook notice neither keeps an answered prompt nor clears an open one.
func TestPermissionBridgeEnricherLeavesAReportedStateAlone(t *testing.T) {
	bridge := &fakeBridge{
		atTerminal:   map[string]time.Time{"answered": promptedAt, "same": promptedAt, "next": promptedAt},
		terminalTool: map[string]string{"answered": "toolu_1", "same": "toolu_1", "next": "toolu_1"},
	}
	waiting := func(sid string, at time.Time) sdk.Agent {
		return sdk.Agent{
			SessionID: sid, StatusReported: true, WaitingFor: sdk.AgentWaitReasonPermission,
			AwaitingTerminalPermission: true, TerminalPermissionAt: at.Format(time.RFC3339),
		}
	}
	agents := []sdk.Agent{
		{SessionID: "answered", StatusReported: true},
		waiting("unnoticed", promptedAt),
		waiting("same", promptedAt.Add(-6*time.Second)),
		waiting("next", promptedAt.Add(time.Minute)),
	}

	agentbroadcast.NewPermissionBridgeEnricher(bridge)(context.Background(), agents)

	if a := agents[0]; a.AwaitingTerminalPermission || a.TerminalPermissionAt != "" || a.TerminalPermissionToolUseID != "" {
		t.Fatalf("the answered prompt still shows: %+v", a)
	}
	if a := agents[1]; !a.AwaitingTerminalPermission || a.TerminalPermissionAt != "2026-12-26T09:00:00Z" {
		t.Fatalf("a prompt without a notice was dropped: %+v", a)
	}
	if got := agents[2].TerminalPermissionToolUseID; got != "toolu_1" {
		t.Fatalf("terminalPermissionToolUseId = %q, want the call the notice names", got)
	}
	if got := agents[3].TerminalPermissionToolUseID; got != "" {
		t.Fatalf("a later prompt took %q from the notice before it", got)
	}
}
