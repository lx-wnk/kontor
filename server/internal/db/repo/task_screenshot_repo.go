package repo

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/ent/taskscreenshot"
)

// TaskScreenshotRepo keeps the newest picture of each task's running app.
type TaskScreenshotRepo interface {
	Save(ctx context.Context, taskID string, image []byte) error
	// Get returns an ent not-found error for a task without a picture.
	Get(ctx context.Context, taskID string) ([]byte, error)
}

type entTaskScreenshotRepo struct{ client *ent.Client }

func NewTaskScreenshotRepo(client *ent.Client) TaskScreenshotRepo {
	return &entTaskScreenshotRepo{client: client}
}

func (r *entTaskScreenshotRepo) Save(ctx context.Context, taskID string, image []byte) error {
	err := r.client.TaskScreenshot.Create().
		SetID(uuid.New().String()).SetTaskID(taskID).SetImage(image).
		OnConflictColumns(taskscreenshot.FieldTaskID).
		Update(func(u *ent.TaskScreenshotUpsert) { u.SetImage(image) }).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("taskScreenshot.Save: %w", err)
	}
	return nil
}

func (r *entTaskScreenshotRepo) Get(ctx context.Context, taskID string) ([]byte, error) {
	row, err := r.client.TaskScreenshot.Query().Where(taskscreenshot.TaskID(taskID)).Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("taskScreenshot.Get: %w", err)
	}
	return row.Image, nil
}
