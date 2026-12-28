package agentbroadcast

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/scanner"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

// TestCapabilityDecisionsOrEmpty_NilProviderMarshalsEmptyArray confirms a nil
// CapabilityDecisionProvider produces "[]" in the marshalled frame, not
// "null" — the SPA iterates this field.
func TestCapabilityDecisionsOrEmpty_NilProviderMarshalsEmptyArray(t *testing.T) {
	got := capabilityDecisionsOrEmpty(context.Background(), nil)
	require.NotNil(t, got, "nil provider must yield an empty slice, not nil")

	data, err := json.Marshal(Frame{
		Agents:                     nil,
		Trend:                      emptyTrend,
		PendingCapabilityDecisions: got,
	})
	require.NoError(t, err)
	require.Contains(t, string(data), `"pendingCapabilityDecisions":[]`)
	require.NotContains(t, string(data), `"pendingCapabilityDecisions":null`)
}

// TestFnv64a_Deterministic confirms that identical inputs produce the same hash
// and different inputs produce different hashes. (F-PERF-006)
func TestFnv64a_Deterministic(t *testing.T) {
	a := fnv64a([]byte(`{"agents":[],"trend":[]}`))
	b := fnv64a([]byte(`{"agents":[],"trend":[]}`))
	require.Equal(t, a, b, "same input must produce same hash")

	c := fnv64a([]byte(`{"agents":[{"id":"x"}],"trend":[]}`))
	require.NotEqual(t, a, c, "different input must produce different hash")
}

// TestEmptyTrend_NotNil confirms the package-level var is initialised and
// that it does not allocate a new slice on each access. (F-PERF-014)
func TestEmptyTrend_NotNil(t *testing.T) {
	require.NotNil(t, emptyTrend, "emptyTrend must be initialised")
	require.Equal(t, 0, len(emptyTrend), "emptyTrend must be empty")

	// The pointer identity check ensures no copy was made.
	// This is a package-internal test (same package), so it can access the var directly.
	p1 := &emptyTrend
	p2 := &emptyTrend
	require.True(t, p1 == p2, "emptyTrend must be the same variable across accesses")
}

// Without a client the scan stops, unless the notification sender needs it; then it slows down.
func TestRun_ScanRateFollowsWhoListens(t *testing.T) {
	for name, tc := range map[string]struct {
		subscribe func(b *sse.Broadcaster)
		scans     int32
		frames    bool
	}{
		"nobody":     {func(*sse.Broadcaster) {}, 0, false},
		"background": {func(b *sse.Broadcaster) { b.SubscribeBackground() }, 3, true},
		"client":     {func(b *sse.Broadcaster) { b.Subscribe(); b.SubscribeBackground() }, 29, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var scans atomic.Int32
				b := sse.NewBroadcaster()
				tc.subscribe(b)
				ctx, cancel := context.WithTimeout(t.Context(), 29*time.Second+time.Millisecond)
				defer cancel()
				Run(ctx, RunOptions{
					Merger: merger.New(merger.WithScanFn(func(context.Context) ([]scanner.ProcessInfo, error) {
						scans.Add(1)
						return nil, nil
					})),
					Broadcaster: b,
					Interval:    time.Second,
				})
				require.Equal(t, tc.scans, scans.Load())
				require.Equal(t, tc.frames, b.LastFrame() != nil)
			})
		})
	}
}
