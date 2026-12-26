package pipeline

import "context"

// MarkFinalizationPushForTest makes taskID look as if its final push is under way.
func (o *PipelineOrchestrator) MarkFinalizationPushForTest(taskID string) {
	o.finalizationInFlight.Store(taskID, context.CancelFunc(func() {}))
}
