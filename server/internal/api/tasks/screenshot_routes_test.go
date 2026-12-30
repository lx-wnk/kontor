package tasks_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestGetScreenshot(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	taskRepo, pictures := repo.NewTaskRepo(bundle.Client), repo.NewTaskScreenshotRepo(bundle.Client)
	router := chi.NewRouter()
	tasks.NewHandler(tasks.Deps{TaskRepo: taskRepo, SRRepo: repo.NewStageRunRepo(bundle.Client), Screenshots: pictures}).Mount(router)
	task, err := taskRepo.Create(t.Context(), repo.CreateTaskInput{Slug: "s", Title: "s", Cwd: "/tmp", CurrentStage: "done", Priority: "medium"})
	require.NoError(t, err)
	get := func() *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/tasks/"+task.ID+"/screenshot", nil))
		return rr
	}

	require.Equal(t, http.StatusNotFound, get().Code)
	// The browser must not take what an app drew for anything but a picture.
	require.NoError(t, pictures.Save(t.Context(), task.ID, []byte("<script>")))
	rr := get()
	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, "<script>", rr.Body.String())
	require.Equal(t, "image/webp", rr.Header().Get("Content-Type"))
	require.Equal(t, "nosniff", rr.Header().Get("X-Content-Type-Options"))
}
