package pipeline

import (
	"context"
	"testing"
	"time"
)

// MarkFinalizationPushForTest makes taskID look as if its final push is under way.
func (o *PipelineOrchestrator) MarkFinalizationPushForTest(taskID string) {
	o.finalizationInFlight.Store(taskID, context.CancelFunc(func() {}))
}

// SetHookTimeoutForTest shortens the limit for git commands that run hooks.
func SetHookTimeoutForTest(t *testing.T, d time.Duration) {
	old := hookTimeout
	hookTimeout = d
	t.Cleanup(func() { hookTimeout = old })
}
