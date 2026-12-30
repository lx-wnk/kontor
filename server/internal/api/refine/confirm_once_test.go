package refine_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	apirefine "github.com/lx-wnk/kontor/server/internal/api/refine"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/stretchr/testify/require"
)

// confirmFixture is a backlog task in a real database behind the REST route.
type confirmFixture struct {
	tasks    repo.TaskRepo
	turns    repo.RefinementTurnRepo
	router   http.Handler
	advanced atomic.Int32
}

func newConfirmFixture(t *testing.T) *confirmFixture {
	t.Helper()
	bundle, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	f := &confirmFixture{
		tasks: repo.NewTaskRepo(bundle.Client),
		turns: repo.NewRefinementTurnRepo(bundle.Client),
	}
	r := chi.NewRouter()
	apirefine.NewHandler(apirefine.Deps{
		Turns:     f.turns,
		Tasks:     f.tasks,
		StageRuns: repo.NewStageRunRepo(bundle.Client),
		Advance:   func(context.Context, string) error { f.advanced.Add(1); return nil },
	}).Mount(r)
	f.router = r
	return f
}

func (f *confirmFixture) task(t *testing.T, slug, stage string) *ent.Task {
	t.Helper()
	task, err := f.tasks.Create(context.Background(), repo.CreateTaskInput{
		Slug: slug, Title: slug, Cwd: t.TempDir(), MaxIterations: 3, Priority: "normal", CurrentStage: stage,
	})
	require.NoError(t, err)
	return task
}

func (f *confirmFixture) confirm(taskID string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/refine/"+taskID+"/confirm", nil))
	return w
}

func TestConfirm_RejectsATaskThatLeftTheBacklog(t *testing.T) {
	for _, stage := range []string{"ready", "plan_review", "implementation", "done", "cancelled", "on_hold"} {
		t.Run(stage, func(t *testing.T) {
			f := newConfirmFixture(t)
			task := f.task(t, "moved-on", stage)

			w := f.confirm(task.ID)

			require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), stage)
			got, err := f.tasks.GetByID(context.Background(), task.ID)
			require.NoError(t, err)
			require.Equal(t, stage, got.CurrentStage)
			turns, err := f.turns.ListForTask(context.Background(), task.ID, 0)
			require.NoError(t, err)
			require.Empty(t, turns)
			require.Zero(t, f.advanced.Load())
		})
	}
}

func TestConfirm_ParallelApprovalsAdvanceOnce(t *testing.T) {
	f := newConfirmFixture(t)
	task := f.task(t, "parallel", "backlog")

	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if f.confirm(task.ID).Code == http.StatusOK {
				ok.Add(1)
			}
		})
	}
	wg.Wait()

	require.EqualValues(t, 1, ok.Load())
	require.EqualValues(t, 1, f.advanced.Load())
}

func TestConfirm_SaysWhyItFailed(t *testing.T) {
	f := newConfirmFixture(t)
	branch := "feat/taken"
	other := f.task(t, "other", "implementation")
	_, err := f.tasks.Update(context.Background(), other.ID, repo.UpdateTaskInput{SourceBranch: &branch})
	require.NoError(t, err)
	task := f.task(t, "same-branch", "backlog")
	_, err = f.turns.Create(context.Background(), repo.CreateTurnInput{
		TaskID: task.ID, Role: "assistant", Content: "```json\n{\"spec\":\"s\",\"sourceBranch\":\"feat/taken\"}\n```",
	})
	require.NoError(t, err)

	w := f.confirm(task.ID)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "already in use by another active task")

	require.Equal(t, http.StatusNotFound, f.confirm("missing").Code)
}
