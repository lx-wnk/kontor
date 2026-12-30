package repo

import (
	"context"
	"fmt"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/ent/task"
	"github.com/lx-wnk/kontor/server/internal/db/prmerge"
)

// MergeApprovalRepo stores the user's approvals to merge pull requests.
type MergeApprovalRepo struct{ client *ent.Client }

func NewMergeApprovalRepo(client *ent.Client) *MergeApprovalRepo {
	return &MergeApprovalRepo{client: client}
}

// ListDone returns the finished tasks that have an approval.
func (r *MergeApprovalRepo) ListDone(ctx context.Context) ([]*ent.Task, error) {
	tasks, err := r.client.Task.Query().Where(task.CurrentStage("done"), task.MergeApprovalNotNil()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("merge_approval.ListDone: %w", err)
	}
	return tasks, nil
}

// Save stores approval; nil removes it.
func (r *MergeApprovalRepo) Save(ctx context.Context, taskID string, approval *prmerge.Approval) error {
	q := r.client.Task.UpdateOneID(taskID)
	if approval == nil {
		q = q.ClearMergeApproval()
	} else {
		q = q.SetMergeApproval(approval)
	}
	if err := q.Exec(ctx); err != nil {
		return fmt.Errorf("merge_approval.Save: %w", err)
	}
	return nil
}
