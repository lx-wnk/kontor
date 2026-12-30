package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

const mergePath = "repos/o/r/pulls/7/merge"

type mergeFixture struct {
	*followUpFixture
	method *string
	task   *ent.Task
	head   string // of the task's branch
}

// newMergeFixture has a finished task with the pull request followedURL in a
// project that squashes.
func newMergeFixture(t *testing.T) *mergeFixture {
	t.Helper()
	method := "squash"
	m := &mergeFixture{method: &method}
	m.followUpFixture = newFollowUpFixture(t, func(o *pipeline.OrchestratorOptions) {
		o.ProjectMergeFn = func(context.Context, string) (string, error) { return method, nil }
	})
	project, err := repo.NewProjectRepo(m.bundle.Client).Create(t.Context(), "P", "p", nil, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	task := m.finishedTask(t, "merge", map[string]any{"pr_url": followedURL})
	m.task, err = task.Update().SetProjectID(project.ID).Save(t.Context())
	require.NoError(t, err)
	m.head = gitOutput(t, *task.WorktreePath, "rev-parse", "HEAD")
	return m
}

// github says that everything is ready to merge, changed by over.
func (m *mergeFixture) github(t *testing.T, over func(pull map[string]any, answers map[string]string)) (calls func() string) {
	t.Helper()
	encode := func(v any) string {
		out, err := json.Marshal(v)
		require.NoError(t, err)
		return string(out)
	}
	pull := map[string]any{"state": "open", "mergeable_state": "clean", "head": map[string]any{"sha": m.head}, "base": map[string]any{"ref": "main"}}
	answers := map[string]string{
		"repos/o/r/commits/" + m.head + "/check-runs?filter=latest&per_page=100": oneCheck("success", hoursAgo(1)),
		"repos/o/r/commits/" + m.head + "/status?per_page=100":                   `{"total_count":0,"statuses":[]}`,
		"repos/o/r/pulls/7/reviews?per_page=100&page=1":                          "[]",
		mergePath: `{"sha":"` + prHead + `","merged":true}`,
	}
	if a := m.fresh(t).MergeApproval; a != nil {
		answers["repos/o/r/issues/7/comments?per_page=100&since="+since(a.At)] = "[]"
	}
	if over != nil {
		over(pull, answers)
	}
	answers["repos/o/r/pulls/7"] = encode(pull)
	return stubGHAPI(t, answers)
}

func oneCheck(conclusion, ended string) string {
	if conclusion == "" {
		return `{"total_count":1,"check_runs":[{"id":1,"name":"unit","status":"in_progress","conclusion":null,"completed_at":null}]}`
	}
	return fmt.Sprintf(`{"total_count":1,"check_runs":[{"id":1,"name":"unit","status":"completed","conclusion":%q,"completed_at":%q}]}`, conclusion, ended)
}

func (m *mergeFixture) fresh(t *testing.T) *ent.Task { return m.followUpFixture.task(t, m.task.ID) }

func (m *mergeFixture) seen() pipeline.MergeRequest {
	return pipeline.MergeRequest{URL: followedURL, HeadSHA: m.head, Base: "main"}
}

func (m *mergeFixture) approve(t *testing.T) {
	t.Helper()
	m.github(t, nil)
	require.NoError(t, m.orch.ApprovePullRequestMerge(t.Context(), m.task.ID, m.seen()))
}

func TestApprovedPullRequestIsMergedOnce(t *testing.T) {
	m := newMergeFixture(t)
	m.orch.MergeApprovedPullRequestsForTest(t.Context()) // nothing approved, nothing asked
	m.approve(t)
	calls := m.github(t, nil)
	m.orch.MergeApprovedPullRequestsForTest(t.Context())
	m.orch.MergeApprovedPullRequestsForTest(t.Context())
	require.Equal(t, 1, strings.Count(calls(), "api --hostname github.com "+mergePath+" -X PUT -f sha="+m.head+" -f merge_method=squash"), calls())
	require.Nil(t, m.fresh(t).MergeApproval)
	require.Equal(t, followedURL, m.fresh(t).Metadata["pr_url"], "the ticket report reads the merge from it")
	events, err := repo.NewAuditEventRepo(m.bundle.Client).ListForTask(t.Context(), m.task.ID)
	require.NoError(t, err)
	require.Contains(t, fmt.Sprint(events), "approve_pull_request_merge")
	require.Contains(t, fmt.Sprint(events), "merge_pull_request")
}

func TestApprovedPullRequest_NotMerged(t *testing.T) {
	type answers = map[string]string
	checks := func(m *mergeFixture) string {
		return "repos/o/r/commits/" + m.head + "/check-runs?filter=latest&per_page=100"
	}
	for name, tc := range map[string]struct {
		over    func(m *mergeFixture, pull map[string]any, a answers)
		note    string
		stopped bool
		gone    bool
	}{
		"checks run": {over: func(m *mergeFixture, _ map[string]any, a answers) { a[checks(m)] = oneCheck("", "") }},
		"just turned green": {over: func(m *mergeFixture, _ map[string]any, a answers) {
			a[checks(m)] = oneCheck("success", since(time.Now()))
		}},
		"no checks":      {over: func(m *mergeFixture, _ map[string]any, a answers) { a[checks(m)] = `{"total_count":0}` }, note: "No check has reported"},
		"a check failed": {over: func(m *mergeFixture, _ map[string]any, a answers) { a[checks(m)] = oneCheck("failure", hoursAgo(1)) }, note: "A check failed", stopped: true},
		"cancelled":      {over: func(m *mergeFixture, _ map[string]any, a answers) { a[checks(m)] = oneCheck("cancelled", hoursAgo(1)) }, note: "A check failed", stopped: true},
		"more checks than read": {over: func(m *mergeFixture, _ map[string]any, a answers) {
			a[checks(m)] = strings.Replace(oneCheck("success", hoursAgo(1)), `"total_count":1`, `"total_count":101`, 1)
		}, note: "more checks", stopped: true},
		"a new commit":  {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["head"] = map[string]any{"sha": prHead} }, note: "other commits", stopped: true},
		"another base":  {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["base"] = map[string]any{"ref": "release"} }, note: "into release instead of main", stopped: true},
		"a draft again": {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["draft"] = true }, note: "draft"},
		"blocked":       {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["mergeable_state"] = "blocked" }, note: "does not allow"},
		"unknown yet":   {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["mergeable_state"] = "unknown" }, note: "ready to merge yet"},
		"conflict":      {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["mergeable_state"] = "dirty" }, note: "conflicts with main", stopped: true},
		"behind":        {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["mergeable_state"] = "behind" }, note: "up to date", stopped: true},
		"someone objects": {over: func(m *mergeFixture, _ map[string]any, a answers) {
			out, _ := json.Marshal([]any{by("COLLABORATOR", map[string]any{"id": 1, "state": "CHANGES_REQUESTED", "body": "wait", "submitted_at": since(time.Now().Add(time.Minute))})})
			a["repos/o/r/pulls/7/reviews?per_page=100&page=1"] = string(out)
			a["repos/o/r/pulls/7/comments?sort=created&direction=desc&per_page=100"] = "[]"
		}, note: "ada reviewed and requested changes after you approved", stopped: true},
		"GitHub is away":     {over: func(m *mergeFixture, _ map[string]any, a answers) { delete(a, checks(m)) }, note: "tries again"},
		"merged on GitHub":   {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["merged"] = true }, gone: true},
		"closed on GitHub":   {over: func(_ *mergeFixture, p map[string]any, _ answers) { p["state"] = "closed" }, gone: true},
		"switched off since": {over: func(m *mergeFixture, _ map[string]any, _ answers) { *m.method = "" }, gone: true},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMergeFixture(t)
			m.approve(t)
			calls := m.github(t, func(pull map[string]any, a map[string]string) { tc.over(m, pull, a) })
			m.orch.MergeApprovedPullRequestsForTest(t.Context())
			require.NotContains(t, calls(), mergePath)
			task := m.fresh(t)
			if tc.gone {
				require.Nil(t, task.MergeApproval)
				return
			}
			require.NotNil(t, task.MergeApproval)
			require.Equal(t, tc.stopped, task.MergeApproval.Stopped)
			require.Contains(t, task.MergeApproval.Note, tc.note)
			if tc.note == "" {
				require.Empty(t, task.MergeApproval.Note)
			}
			require.Equal(t, tc.stopped, pipeline.PullRequestStopped(task) != "", "only a stopped one needs the user")
		})
	}
}

func TestApprovedPullRequest_GitHubRefuses(t *testing.T) {
	m := newMergeFixture(t)
	m.approve(t)
	m.github(t, func(_ map[string]any, a map[string]string) { delete(a, mergePath) }) // the stub's 404
	m.orch.MergeApprovedPullRequestsForTest(t.Context())
	a := m.fresh(t).MergeApproval
	require.True(t, a.Stopped)
	require.Contains(t, a.Note, "GitHub refused the merge: gh: Not Found (HTTP 404)")

	calls := m.github(t, nil)
	m.orch.MergeApprovedPullRequestsForTest(t.Context())
	require.NotContains(t, calls(), mergePath, "a stopped one waits for a new approval")
}

func TestApprovePullRequestMerge_Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(t *testing.T, m *mergeFixture, seen *pipeline.MergeRequest)
		over   func(pull map[string]any, a map[string]string)
		want   string
	}{
		"the project merges nothing": {change: func(_ *testing.T, m *mergeFixture, _ *pipeline.MergeRequest) { *m.method = "" }, want: "merges no pull requests"},
		"another head was shown":     {change: func(_ *testing.T, _ *mergeFixture, s *pipeline.MergeRequest) { s.HeadSHA = prHead }, want: "changed"},
		"another base was shown":     {change: func(_ *testing.T, _ *mergeFixture, s *pipeline.MergeRequest) { s.Base = "x" }, want: "changed"},
		"another one was shown":      {change: func(_ *testing.T, _ *mergeFixture, s *pipeline.MergeRequest) { s.URL += "1" }, want: "changed"},
		"not pushed": {change: func(t *testing.T, m *mergeFixture, _ *pipeline.MergeRequest) {
			commitFile(t, *m.task.WorktreePath, "more.txt")
		},
			want: "different commits"},
		"not finished": {change: func(t *testing.T, m *mergeFixture, _ *pipeline.MergeRequest) {
			_, err := m.tasks.Update(t.Context(), m.task.ID, repo.UpdateTaskInput{CurrentStage: ptr("finalization")})
			require.NoError(t, err)
		}, want: "finished task"},
		"draft":  {over: func(p map[string]any, _ map[string]string) { p["draft"] = true }, want: "draft"},
		"merged": {over: func(p map[string]any, _ map[string]string) { p["merged"] = true }, want: "already merged"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMergeFixture(t)
			m.github(t, tc.over)
			seen := m.seen()
			if tc.change != nil {
				tc.change(t, m, &seen)
			}
			err := m.orch.ApprovePullRequestMerge(t.Context(), m.task.ID, seen)
			var refusal *taskwork.Refusal
			require.ErrorAs(t, err, &refusal)
			require.Contains(t, refusal.Message, tc.want)
			require.Nil(t, m.fresh(t).MergeApproval)
		})
	}
}

func TestApprovalEndsWithAWithdrawalAndAFollowUp(t *testing.T) {
	m := newMergeFixture(t)
	m.approve(t)
	require.NoError(t, m.orch.WithdrawPullRequestMerge(t.Context(), m.task.ID))
	require.Nil(t, m.fresh(t).MergeApproval)

	m.approve(t)
	_, err := m.orch.FollowUp(t.Context(), m.task.ID, "one more thing")
	require.NoError(t, err)
	a := m.fresh(t).MergeApproval
	require.True(t, a.Stopped)
	require.Contains(t, a.Note, "went back to its agent")
}
