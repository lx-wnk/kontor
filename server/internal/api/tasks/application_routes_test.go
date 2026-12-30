package tasks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

func TestSetApplications(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	ctx := context.Background()
	taskRepo, apps, audit := repo.NewTaskRepo(bundle.Client), repo.NewMCPApplicationRepo(bundle.Client), repo.NewAuditEventRepo(bundle.Client)
	for id, name := range map[string]string{"res-mail": "mail", "res-notes": "notes"} {
		_, err := apps.Upsert(ctx, repo.UpsertMCPApplicationInput{ResourceID: id, ServerName: name})
		require.NoError(t, err)
	}
	h := tasks.NewHandler(tasks.Deps{Client: bundle.Client, TaskRepo: taskRepo, SRRepo: repo.NewStageRunRepo(bundle.Client),
		PermRepo: repo.NewPermissionRepo(bundle.Client), DepRepo: repo.NewDependencyRepo(bundle.Client), AuditRepo: audit,
		AppRepo: apps, Orchestrator: &noopOrchestrator{}, Broadcaster: sse.NewTaskBroadcaster(sse.NewBroadcaster())})
	mux := chi.NewRouter()
	h.MountApplications(mux)
	task, err := taskRepo.Create(ctx, repo.CreateTaskInput{Slug: "a", Title: "A", Cwd: t.TempDir(), CurrentStage: "backlog", Priority: "medium",
		Applications: []string{"res-gone"}})
	require.NoError(t, err)

	post := func(id, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tasks/"+id+"/applications", strings.NewReader(body)))
		return rec
	}
	stored := func() []string {
		row, err := taskRepo.GetByID(ctx, task.ID)
		require.NoError(t, err)
		return row.Applications
	}

	for body, want := range map[string]string{
		`{`:                                 "invalid JSON body",
		`{}`:                                "applications is required",
		`{"applications":["res-mail","x"]}`: "unknown application x",
	} {
		rec := post(task.ID, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Contains(t, rec.Body.String(), want)
	}
	require.Equal(t, []string{"res-gone"}, stored(), "a refused request changes nothing")
	require.Equal(t, http.StatusNotFound, post("nope", `{"applications":[]}`).Code)

	rec := post(task.ID, `{"applications":["res-gone","res-mail","res-mail"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"applications":["res-mail"]`)
	require.Equal(t, []string{"res-mail"}, stored(), "a removed application is dropped, a repeated one kept once")
	events, err := audit.ListForTask(ctx, task.ID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, repo.AuditActionTaskApplications, events[0].Action)

	title := "B"
	_, err = taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{Title: &title})
	require.NoError(t, err)
	require.Equal(t, []string{"res-mail"}, stored(), "another edit leaves the list alone")

	require.Equal(t, http.StatusOK, post(task.ID, `{"applications":[]}`).Code)
	require.Empty(t, stored())
}
