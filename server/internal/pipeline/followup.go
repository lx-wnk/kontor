package pipeline

import (
	"context"
	"errors"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

// FollowUp reopens a finished task: it goes back to implementation with prompt.
func (o *PipelineOrchestrator) FollowUp(_ context.Context, _, _ string) (*ent.StageRun, error) {
	return nil, errors.ErrUnsupported
}
