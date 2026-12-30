package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

type followUpRecorder struct {
	noopOrchestrator
	prompts []string
	err     error
}

func (f *followUpRecorder) PullRequestMergeMethod(context.Context, *ent.Task) (string, error) {
	return "squash", nil
}

func (f *followUpRecorder) FollowUp(_ context.Context, taskID, prompt string) (*ent.StageRun, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.prompts = append(f.prompts, prompt)
	return &ent.StageRun{ID: "new-run", TaskID: taskID, Stage: "implementation", Status: "pending", Iteration: 1}, nil
}

const followUpHead = "0123456789abcdef0123456789abcdef01234567"

// stubPullRequest puts a gh on PATH whose pull request has checks as its check runs.
func stubPullRequest(t *testing.T, checks string) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$*" >> "` + calls + `"
case "$4" in
  */pulls/7) echo '{"state":"open","head":{"sha":"` + followUpHead + `"},"base":{"ref":"main"}}' ;;
  */check-runs*) echo '{"total_count":1,"check_runs":[` + checks + `]}' ;;
  */status*) echo '{"total_count":0,"statuses":[]}' ;;
  */logs) echo '##[error]boom' ;;
  *) echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return calls
}

const failedRun = `{"id":5,"name":"unit","status":"completed","conclusion":"failure","html_url":"javascript:alert(1)","app":{"slug":"github-actions"}}`

func followUpTask(t *testing.T, orch *followUpRecorder, prURL string) (*chi.Mux, string) {
	t.Helper()
	_, router, path := followUpTaskWithDB(t, orch, prURL)
	return router, path
}

func followUpTaskWithDB(t *testing.T, orch *followUpRecorder, prURL string) (*ent.Client, *chi.Mux, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	client, router := newRetryHandler(t, orch)
	in := repo.CreateTaskInput{Slug: "f", Title: "f", Cwd: home, CurrentStage: "done", MaxIterations: 5, Priority: "normal"}
	if prURL != "" {
		in.Metadata = map[string]any{"pr_number": 7, "pr_url": prURL}
	}
	task, err := repo.NewTaskRepo(client).Create(testCtx(t), in)
	require.NoError(t, err)
	return client, router, "/api/tasks/" + task.ID
}

func request(t *testing.T, router http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, withAuth(t, httptest.NewRequest(method, path, strings.NewReader(body))))
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

const goodPR = "https://github.com/o/r/pull/7"

func TestFollowUpRoute(t *testing.T) {
	orch := &followUpRecorder{}
	router, path := followUpTask(t, orch, goodPR)
	stubPullRequest(t, failedRun)

	code, body := request(t, router, http.MethodPost, path+"/follow-up",
		`{"message":"rename it","comments":[{"path":"a.go","line":3,"side":"new","quote":"x","text":"why?"}],"includeChecks":true}`)

	require.Equal(t, http.StatusAccepted, code, "%v", body)
	require.Equal(t, "new-run", body["id"])
	require.Len(t, orch.prompts, 1)
	require.Contains(t, orch.prompts[0], "rename it")
	require.Contains(t, orch.prompts[0], "a.go:3 (new)\n```\nx\n```\nwhy?")
	require.Contains(t, orch.prompts[0], "Check: unit\n##[error]boom")
}

func TestFollowUpRoute_Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		pr, body, checks string
		err              error
		status           int
		code, message    string
	}{
		"not JSON":          {body: `x`, status: 400, message: "invalid request body"},
		"nothing asked":     {body: `{"message":" "}`, status: 400, message: "write a message"},
		"too much":          {body: `{"message":"` + strings.Repeat("x", 8001) + `"}`, status: 400, message: "8000"},
		"busy":              {body: `{"message":"x"}`, err: &taskwork.Refusal{Code: taskwork.CodeBusy, Message: "An agent is working."}, status: 409, code: "busy", message: "An agent is working."},
		"wrapped refusal":   {body: `{"message":"x"}`, err: errors.Join(&taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: "No."}), status: 409, code: "unavailable", message: "No."},
		"no pull request":   {body: `{"includeChecks":true}`, status: 409, code: "unavailable", message: "no pull request"},
		"no failing checks": {pr: goodPR, body: `{"message":"x","includeChecks":true}`, checks: `{"id":5,"status":"completed","conclusion":"success"}`, status: 409, code: "unavailable", message: "no failing checks"},
		"gh fails":          {pr: "https://github.com/o/r/pull/8", body: `{"includeChecks":true}`, status: 502, message: "gh: Not Found (HTTP 404)"},
	} {
		t.Run(name, func(t *testing.T) {
			orch := &followUpRecorder{err: tc.err}
			router, path := followUpTask(t, orch, tc.pr)
			stubPullRequest(t, tc.checks)

			status, body := request(t, router, http.MethodPost, path+"/follow-up", tc.body)

			require.Equal(t, tc.status, status, "%v", body)
			require.Contains(t, body["error"], tc.message)
			if tc.code != "" {
				require.Equal(t, tc.code, body["code"])
			}
			require.Empty(t, orch.prompts)
		})
	}
	router, _ := followUpTask(t, &followUpRecorder{}, "")
	code, _ := request(t, router, http.MethodPost, "/api/tasks/none/follow-up", `{"message":"x"}`)
	require.Equal(t, http.StatusNotFound, code)
}

// Loading the logs takes several calls to GitHub, for nothing when the answer is no anyway.
func TestFollowUpRoute_ABusyTaskIsRefusedBeforeGitHubIsAsked(t *testing.T) {
	client, router, path := followUpTaskWithDB(t, &followUpRecorder{}, goodPR)
	calls := stubPullRequest(t, failedRun)
	runs := repo.NewStageRunRepo(client)
	run, err := runs.Create(testCtx(t), repo.CreateStageRunInput{TaskID: strings.TrimPrefix(path, "/api/tasks/"), Stage: "implementation"})
	require.NoError(t, err)
	running := "running"
	_, err = runs.Update(testCtx(t), run.ID, repo.UpdateStageRunInput{Status: &running})
	require.NoError(t, err)

	code, body := request(t, router, http.MethodPost, path+"/follow-up", `{"includeChecks":true}`)

	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "busy", body["code"])
	require.NoFileExists(t, calls)
}

func TestPullRequestRoute(t *testing.T) {
	router, path := followUpTask(t, &followUpRecorder{}, goodPR)
	stubPullRequest(t, failedRun)
	code, body := request(t, router, http.MethodGet, path+"/pull-request", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, map[string]any{
		"number": float64(7), "url": goodPR, "state": "open", "headSha": followUpHead, "base": "main", "mergeMethod": "squash",
		"checks": map[string]any{"state": "failure", "total": float64(1),
			"failed": []any{map[string]any{"name": "unit", "url": nil}}},
	}, body, "a link that is no web address is dropped")
}

func TestPullRequestRoute_Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		pr      string
		status  int
		message string
		asked   bool
	}{
		"none":     {"", 404, "no pull request", false},
		"bad URL":  {"https://github.com/o/r/pull/7/--method=DELETE", 404, "no pull request", false},
		"gh fails": {"https://github.com/o/r/pull/8", 502, "gh: Not Found (HTTP 404)", true},
	} {
		t.Run(name, func(t *testing.T) {
			router, path := followUpTask(t, &followUpRecorder{}, tc.pr)
			calls := stubPullRequest(t, "")
			code, body := request(t, router, http.MethodGet, path+"/pull-request", "")
			require.Equal(t, tc.status, code)
			require.Contains(t, body["error"], tc.message)
			if tc.asked {
				require.FileExists(t, calls)
			} else {
				require.NoFileExists(t, calls)
			}
		})
	}
}
