package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/ent/outboundmail"
)

// OutboundMailRepo persists outbound_mail rows.
type OutboundMailRepo interface {
	Create(ctx context.Context, input CreateOutboundMailInput) (*ent.OutboundMail, error)
	GetByID(ctx context.Context, id string) (*ent.OutboundMail, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*ent.OutboundMail, error)
	ListByStageRun(ctx context.Context, stageRunID string) ([]*ent.OutboundMail, error)
	ListByTask(ctx context.Context, taskID string) ([]*ent.OutboundMail, error)
	ListPending(ctx context.Context) ([]*ent.OutboundMail, error)
	Update(ctx context.Context, id string, input UpdateOutboundMailInput) (*ent.OutboundMail, error)
	ClaimPending(ctx context.Context, id, newStatus, decidedBy string) (bool, error)
}

type CreateOutboundMailInput struct {
	TaskID         string
	StageRunID     string
	ResourceID     string
	DraftRef       map[string]any
	Content        map[string]any
	ContentHash    string
	HasAttachments bool
	IdempotencyKey string
}

type UpdateOutboundMailInput struct {
	Status        *string
	Content       map[string]any
	ContentHash   *string
	DecidedBy     *string
	Note          *string
	SentMessageID *string
	Error         *string
}

func NewOutboundMailRepo(client *ent.Client) OutboundMailRepo {
	return &entOutboundMailRepo{client: client}
}

type entOutboundMailRepo struct{ client *ent.Client }

func (r *entOutboundMailRepo) Create(ctx context.Context, in CreateOutboundMailInput) (*ent.OutboundMail, error) {
	b := r.client.OutboundMail.Create().
		SetID(uuid.New().String()).
		SetTaskID(in.TaskID).
		SetStageRunID(in.StageRunID).
		SetResourceID(in.ResourceID).
		SetDraftRef(in.DraftRef).
		SetContentHash(in.ContentHash).
		SetHasAttachments(in.HasAttachments).
		SetIdempotencyKey(in.IdempotencyKey)
	if in.Content != nil {
		b.SetContent(in.Content)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("outboundmail.Create: %w", err)
	}
	return row, nil
}

func (r *entOutboundMailRepo) GetByID(ctx context.Context, id string) (*ent.OutboundMail, error) {
	return r.client.OutboundMail.Get(ctx, id)
}

func (r *entOutboundMailRepo) GetByIdempotencyKey(ctx context.Context, key string) (*ent.OutboundMail, error) {
	return r.client.OutboundMail.Query().
		Where(outboundmail.IdempotencyKey(key)).
		Only(ctx)
}

func (r *entOutboundMailRepo) ListByStageRun(ctx context.Context, stageRunID string) ([]*ent.OutboundMail, error) {
	return r.client.OutboundMail.Query().
		Where(outboundmail.StageRunID(stageRunID)).
		Order(ent.Asc(outboundmail.FieldRequestedAt)).
		All(ctx)
}

func (r *entOutboundMailRepo) ListByTask(ctx context.Context, taskID string) ([]*ent.OutboundMail, error) {
	return r.client.OutboundMail.Query().
		Where(outboundmail.TaskID(taskID)).
		Order(ent.Desc(outboundmail.FieldRequestedAt)).
		All(ctx)
}

func (r *entOutboundMailRepo) ListPending(ctx context.Context) ([]*ent.OutboundMail, error) {
	return r.client.OutboundMail.Query().
		Where(outboundmail.Status("pending")).
		Order(ent.Asc(outboundmail.FieldRequestedAt)).
		All(ctx)
}

func (r *entOutboundMailRepo) Update(ctx context.Context, id string, in UpdateOutboundMailInput) (*ent.OutboundMail, error) {
	b := r.client.OutboundMail.UpdateOneID(id)
	if in.Status != nil {
		b.SetStatus(*in.Status)
	}
	if in.Content != nil {
		b.SetContent(in.Content)
	}
	if in.ContentHash != nil {
		b.SetContentHash(*in.ContentHash)
	}
	if in.DecidedBy != nil {
		b.SetDecidedBy(*in.DecidedBy)
		now := time.Now()
		b.SetDecidedAt(now)
	}
	if in.Note != nil {
		b.SetNote(*in.Note)
	}
	if in.SentMessageID != nil {
		b.SetSentMessageID(*in.SentMessageID)
	}
	if in.Error != nil {
		b.SetError(*in.Error)
	}
	row, err := b.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("outboundmail.Update: %w", err)
	}
	return row, nil
}

func (r *entOutboundMailRepo) ClaimPending(ctx context.Context, id, newStatus, decidedBy string) (bool, error) {
	now := time.Now()
	n, err := r.client.OutboundMail.Update().
		Where(outboundmail.ID(id), outboundmail.Status("pending")).
		SetStatus(newStatus).
		SetDecidedBy(decidedBy).
		SetDecidedAt(now).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("outboundmail.ClaimPending: %w", err)
	}
	return n > 0, nil
}
