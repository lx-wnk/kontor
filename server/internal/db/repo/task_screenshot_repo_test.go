package repo_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestTaskScreenshotRepo_KeepsTheNewestAndGoesWithTheTask(t *testing.T) {
	client := openTestDB(t)
	tasks, r := repo.NewTaskRepo(client), repo.NewTaskScreenshotRepo(client)
	task, err := tasks.Create(t.Context(), repo.CreateTaskInput{Slug: "s", Title: "s", Cwd: "/tmp", CurrentStage: "implementation", Priority: "medium"})
	require.NoError(t, err)

	require.NoError(t, r.Save(t.Context(), task.ID, []byte("old")))
	require.NoError(t, r.Save(t.Context(), task.ID, []byte("new")))
	image, err := r.Get(t.Context(), task.ID)
	require.NoError(t, err)
	require.Equal(t, "new", string(image))

	require.NoError(t, tasks.Delete(t.Context(), task.ID))
	_, err = r.Get(t.Context(), task.ID)
	require.True(t, ent.IsNotFound(err))
	require.Zero(t, client.TaskScreenshot.Query().CountX(t.Context()))
}
