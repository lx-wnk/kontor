package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// MarkFinalizationPushForTest makes taskID look as if its final push is under way.
func (o *PipelineOrchestrator) MarkFinalizationPushForTest(taskID string) {
	done := make(chan struct{})
	close(done)
	o.afterRunInFlight.Store(taskID, &backgroundWork{cancel: func() {}, done: done})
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

// RemoveWorkForTest runs the clean-up at the end of a landing.
func (o *PipelineOrchestrator) RemoveWorkForTest(ctx context.Context, task *ent.Task, work *taskwork.Work, force bool) []string {
	return o.removeWork(ctx, task, work, force)
}

// UseGitFromPathForTest makes the package's git queries run the git that is in PATH now.
func UseGitFromPathForTest(t *testing.T) {
	old := gitRunner
	gitRunner = worktree.NewRunner()
	t.Cleanup(func() { gitRunner = old })
}
