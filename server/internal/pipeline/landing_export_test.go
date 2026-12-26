package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/worktree"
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

// RemoveOldSettingsOfTasksForTest runs that step of the start.
func (o *PipelineOrchestrator) RemoveOldSettingsOfTasksForTest(ctx context.Context) {
	o.removeOldSettingsOfTasks(ctx)
}

// UseGitFromPathForTest makes the package's git queries run the git that is in PATH now.
func UseGitFromPathForTest(t *testing.T) {
	old := gitRunner
	gitRunner = worktree.NewRunner()
	t.Cleanup(func() { gitRunner = old })
}
