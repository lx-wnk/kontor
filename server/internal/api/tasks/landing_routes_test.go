package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/sse"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// landingOrchestrator answers all three actions the same way and keeps what they were called with.
type landingOrchestrator struct {
	tasks.OrchestratorIface
	result *pipeline.LandingResult
	err    error
	got    []string
}

func (o *landingOrchestrator) MergeTask(_ context.Context, id, head string) (*pipeline.LandingResult, error) {
	o.got = []string{"merge", id, head}
	return o.result, o.err
}

func (o *landingOrchestrator) OpenPullRequest(_ context.Context, id, head string) error {
	o.got = []string{"pull-request", id, head}
	return o.err
}

func (o *landingOrchestrator) DiscardTask(_ context.Context, id, head, revision string) (*pipeline.LandingResult, error) {
	o.got = []string{"discard", id, head, revision}
	return o.result, o.err
}

func (o *landingOrchestrator) ApprovePullRequestMerge(_ context.Context, id string, seen pipeline.MergeRequest) error {
	o.got = []string{"approve", id, seen.URL, seen.HeadSHA, seen.Base}
	return o.err
}

func (o *landingOrchestrator) WithdrawPullRequestMerge(_ context.Context, id string) error {
	o.got = []string{"withdraw", id}
	return o.err
}

func TestLandingRoutes(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	t.Setenv("HOME", t.TempDir()) // the project is outside of it, as on a second disk
	taskRepo := repo.NewTaskRepo(bundle.Client)
	task, err := taskRepo.Create(t.Context(), repo.CreateTaskInput{Slug: "a", Title: "A", Cwd: t.TempDir(), CurrentStage: "done", Priority: "medium"})
	require.NoError(t, err)
	orch := &landingOrchestrator{}
	h := tasks.NewHandler(tasks.Deps{Client: bundle.Client, TaskRepo: taskRepo, SRRepo: repo.NewStageRunRepo(bundle.Client),
		PermRepo: repo.NewPermissionRepo(bundle.Client), DepRepo: repo.NewDependencyRepo(bundle.Client), Orchestrator: orch,
		Broadcaster: sse.NewTaskBroadcaster(sse.NewBroadcaster())})
	r := chi.NewRouter()
	h.MountLanding(r)
	post := func(id, action, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/tasks/"+id+"/"+action, strings.NewReader(body)))
		var answer map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer), rec.Body.String())
		return rec.Code, answer
	}
	const body = `{"expectedHead":"abc","expectedRevision":"def"}`
	actions := []string{"merge", "pull-request", "discard", "pull-request/merge-approval"}

	t.Run("done", func(t *testing.T) {
		at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		orch.result = &pipeline.LandingResult{Landing: taskwork.Landing{Kind: taskwork.KindDiscarded, Branch: "feat/a", Target: "main", At: at, RecoveryRef: "refs/kontor/discarded/a-1"}}
		code, answer := post(task.ID, "discard", body)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, []string{"discard", task.ID, "abc", "def"}, orch.got)
		require.Equal(t, map[string]any{"kept": []any{}, "outcome": map[string]any{"kind": "discarded", "branch": "feat/a", "target": "main",
			"at": "2026-01-02T03:04:05Z", "recoveryRef": "refs/kontor/discarded/a-1", "restoreCommand": "git branch feat/a refs/kontor/discarded/a-1"}}, answer)

		orch.result.Landing = taskwork.Landing{Kind: taskwork.KindMerged, Branch: "feat/a", Target: "main", At: at}
		orch.result.Kept = []string{"The branch feat/a is still there: x"}
		code, answer = post(task.ID, "merge", body)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, []string{"merge", task.ID, "abc"}, orch.got)
		require.Equal(t, []any{"The branch feat/a is still there: x"}, answer["kept"])

		code, answer = post(task.ID, "pull-request", body)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, []string{"pull-request", task.ID, "abc"}, orch.got)
		require.Equal(t, task.ID, answer["id"])

		const approval = "pull-request/merge-approval"
		code, answer = post(task.ID, approval, `{"approve":true,"url":"https://github.com/o/r/pull/7","headSha":"abc","base":"main"}`)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, []string{"approve", task.ID, "https://github.com/o/r/pull/7", "abc", "main"}, orch.got)
		require.Equal(t, task.ID, answer["id"])
		code, _ = post(task.ID, approval, `{"approve":false}`)
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, []string{"withdraw", task.ID}, orch.got)
	})
	for name, tc := range map[string]struct {
		err  error
		code int
		want map[string]any
	}{
		"refused": {&taskwork.Refusal{Code: taskwork.CodeConflict, Message: "no", Files: []string{"a.txt"}}, http.StatusConflict,
			map[string]any{"code": "conflict", "error": "no", "files": []any{"a.txt"}}},
		"gh failed": {&pipeline.RemoteError{Message: "gh says no"}, http.StatusBadGateway, map[string]any{"error": "gh says no"}},
		"other":     {errors.New("secret detail"), http.StatusInternalServerError, map[string]any{"error": "internal server error"}},
	} {
		t.Run(name, func(t *testing.T) {
			orch.err = tc.err
			for _, action := range actions {
				code, answer := post(task.ID, action, body)
				require.Equal(t, tc.code, code, action)
				require.Equal(t, tc.want, answer, action)
			}
		})
	}
	t.Run("bad request and unknown task", func(t *testing.T) {
		orch.got = nil
		for _, action := range actions {
			code, _ := post(task.ID, action, "{")
			require.Equal(t, http.StatusBadRequest, code, action)
			code, _ = post("none", action, body)
			require.Equal(t, http.StatusNotFound, code, action)
		}
		require.Nil(t, orch.got)
	})
}
