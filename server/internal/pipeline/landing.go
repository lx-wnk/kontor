package pipeline

import (
	"context"
	"errors"

	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// LandingResult is a Landing plus what could not be cleaned up, as sentences.
type LandingResult struct {
	taskwork.Landing
	Kept []string
}

// MergeTask merges the task's branch into its target in the project folder.
func (o *PipelineOrchestrator) MergeTask(_ context.Context, _, _ string) (*LandingResult, error) {
	return nil, errors.ErrUnsupported
}

// OpenPullRequest pushes the task's branch and opens a draft pull request.
func (o *PipelineOrchestrator) OpenPullRequest(_ context.Context, _, _ string) error {
	return errors.ErrUnsupported
}

// DiscardTask removes the task's worktree and branch after saving a recovery copy.
func (o *PipelineOrchestrator) DiscardTask(_ context.Context, _, _, _ string) (*LandingResult, error) {
	return nil, errors.ErrUnsupported
}
