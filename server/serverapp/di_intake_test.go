package serverapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/intake"
	"github.com/lx-wnk/kontor/server/internal/sse"
	"github.com/lx-wnk/kontor/server/internal/taskcontrol"
)

// A task made from the text of a stranger must be one no loop picks up and
// whose agent has to ask.
func TestCreateFromOutside_NothingStartsAndNothingIsGranted(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	c := bundle.Client
	_, err = c.Project.Create().SetID("p1").SetSlug("shop").SetName("Shop").Save(t.Context())
	require.NoError(t, err)
	taskRepo := repo.NewTaskRepo(c)
	h := tasks.NewHandler(tasks.Deps{
		Client: c, TaskRepo: taskRepo, SRRepo: repo.NewStageRunRepo(c), PermRepo: repo.NewPermissionRepo(c),
		AuditRepo: repo.NewAuditEventRepo(c), CfgRepo: repo.NewPipelineConfigRepo(c), ProjectRepo: repo.NewProjectRepo(c),
		Broadcaster: sse.NewTaskBroadcaster(sse.NewBroadcaster()),
	})

	id, err := createFromOutside(t.Context(), h, taskRepo, intake.NewTask{
		Slug: "ab-1-x", Title: "t", Description: "d", Cwd: "/x", ProjectID: "p1", UserID: "u1",
		Ticket: repo.TaskTicket{URL: "https://j.example/browse/AB-1", ConnectionID: "j1"},
	})
	require.NoError(t, err)
	task, err := taskRepo.GetByID(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, "backlog", task.CurrentStage)
	require.False(t, taskcontrol.IsAllowAll(task.Autonomy))
	require.Empty(t, task.Applications)
	require.Equal(t, "https://j.example/browse/AB-1", task.TicketURL)
	pickable, err := taskRepo.ListPickable(t.Context())
	require.NoError(t, err)
	require.Empty(t, pickable)
}
