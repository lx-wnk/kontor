package tasks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/stretchr/testify/require"
)

// TestMemoizeProbe_OnePerDistinctPid verifies the memo calls the underlying probe
// exactly once per distinct pid, regardless of how often a pid recurs.
func TestMemoizeProbe_OnePerDistinctPid(t *testing.T) {
	calls := map[int]int{}
	probe := func(pid int) bool {
		calls[pid]++
		return pid%2 == 0 // arbitrary deterministic result
	}
	isAlive := memoizeProbe(probe)

	for _, pid := range []int{10, 10, 20, 10, 20, 30} {
		isAlive(pid)
	}

	require.Equal(t, 1, calls[10], "pid 10 must be probed once")
	require.Equal(t, 1, calls[20], "pid 20 must be probed once")
	require.Equal(t, 1, calls[30], "pid 30 must be probed once")
	require.True(t, isAlive(10))   // 10 is even → alive, served from cache
	require.False(t, isAlive(15))  // 15 odd → not alive
	require.Equal(t, 1, calls[15]) // and probed once
}

// TestEnrichOne_AwaitingUserZombieGating verifies a dead-pid awaiting_user run with
// pending permissions is flagged blocked/needsUser, while a live pid is not — and
// that isAlive is consulted exactly once for the run's pid.
func TestEnrichOne_AwaitingUserZombieGating(t *testing.T) {
	pid := 4242
	task := &ent.Task{CurrentStage: "implementation"}
	latest := &ent.StageRun{Stage: "implementation", Status: "awaiting_user", Pid: &pid}

	// Dead pid → zombie await; with pending permissions it is blocked + needsUser.
	deadCalls := 0
	deadProbe := memoizeProbe(func(int) bool { deadCalls++; return false })
	dead, err := enrichOne(context.Background(), task, latest, 1, deadProbe, nil, nil, nil)
	require.NoError(t, err)
	require.True(t, dead.BlockedByPendingPermissions)
	require.True(t, dead.NeedsUser)
	require.Equal(t, 1, deadCalls, "isAlive must be consulted once for the run pid")

	// Live pid → not a zombie await; not blocked by the zombie path.
	liveProbe := memoizeProbe(func(int) bool { return true })
	live, err := enrichOne(context.Background(), task, latest, 1, liveProbe, nil, nil, nil)
	require.NoError(t, err)
	require.False(t, live.BlockedByPendingPermissions)
}

// TestEnrichOne_PendingIsFlaggedBeforeTheAgentDies verifies the flag that the
// mission centre filters on fires while the agent is still alive and parked on
// awaiting_user — the state in which neither existing flag was set — and that it
// reaches the client under the key src/types.ts declares.
func TestEnrichOne_PendingIsFlaggedBeforeTheAgentDies(t *testing.T) {
	pid := 4242
	task := &ent.Task{CurrentStage: "implementation"}
	alive := memoizeProbe(func(int) bool { return true })

	// Parked on awaiting_user with a live pid: not a zombie, not terminal, so
	// blockedBy stays false — but a human still owes this task an answer.
	parked := &ent.StageRun{Stage: "implementation", Status: "awaiting_user", Pid: &pid}
	live, err := enrichOne(context.Background(), task, parked, 1, alive, nil, nil, nil)
	require.NoError(t, err)
	require.True(t, live.HasPendingPermissions, "a parked agent with an open request is waiting on the user")
	require.False(t, live.BlockedByPendingPermissions, "nothing is stranded while the agent is alive")
	require.True(t, live.NeedsUser)

	payload, err := json.Marshal(live)
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(payload, &wire))
	require.Equal(t, true, wire["hasPendingPermissions"], "client filters on this key")

	// Same run, no open requests → neither flag.
	none, err := enrichOne(context.Background(), task, parked, 0, alive, nil, nil, nil)
	require.NoError(t, err)
	require.False(t, none.HasPendingPermissions)
	require.False(t, none.BlockedByPendingPermissions)

	// A cancelled task's leftover requests need no answer and must not be surfaced.
	cancelled := &ent.Task{CurrentStage: "cancelled"}
	gone, err := enrichOne(context.Background(), cancelled, parked, 1, alive, nil, nil, nil)
	require.NoError(t, err)
	require.False(t, gone.HasPendingPermissions)
}

// TestEnrichOne_NeedsUserSinceMovesWithEveryStop: the needs-you marks hide an item
// until its "since" moves, so a second failure must carry a later time than the first.
func TestEnrichOne_NeedsUserSinceMovesWithEveryStop(t *testing.T) {
	at := func(min int) *time.Time {
		v := time.Date(2026, 12, 26, 9, min, 0, 0, time.UTC)
		return &v
	}
	enrich := func(stage string, run *ent.StageRun) *EnrichedTask {
		e, err := enrichOne(context.Background(), &ent.Task{CurrentStage: stage, UpdatedAt: *at(59)}, run, 0, memoizeProbe(func(int) bool { return true }), nil, nil, nil)
		require.NoError(t, err)
		return e
	}
	longError := strings.Repeat("ä", maxFailReasonRunes+1)

	first := enrich("implementation", &ent.StageRun{Stage: "implementation", Status: "failed", CreatedAt: *at(1), StartedAt: at(2), EndedAt: at(3), Output: map[string]any{"error": "git push failed"}})
	require.Equal(t, at(3), first.NeedsUserSince)
	require.Equal(t, "git push failed", first.FailReason)

	second := enrich("implementation", &ent.StageRun{Stage: "implementation", Status: "failed", CreatedAt: *at(4), Output: map[string]any{"error": longError}})
	require.Equal(t, at(4), second.NeedsUserSince)
	require.Len(t, []rune(second.FailReason), maxFailReasonRunes+1, "cut, with an ellipsis")

	// Parked again on the same run after the user answered it.
	parked := enrich("implementation", &ent.StageRun{Stage: "implementation", Status: "awaiting_user", CreatedAt: *at(1), StartedAt: at(2), LastGrantAt: at(5)})
	require.Equal(t, at(5), parked.NeedsUserSince)
	require.Empty(t, parked.FailReason)

	// Held by hand: no run on that stage, so the task's own change time counts.
	held := enrich("on_hold", &ent.StageRun{Stage: "implementation", Status: "failed", EndedAt: at(3)})
	require.Equal(t, at(59), held.NeedsUserSince)

	running := enrich("implementation", &ent.StageRun{Stage: "implementation", Status: "running", StartedAt: at(2)})
	require.Nil(t, running.NeedsUserSince)
}
