package github_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	githubapi "github.com/lx-wnk/kontor/server/internal/api/github"
	githubapp "github.com/lx-wnk/kontor/server/internal/apps/github"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/memory"
)

const testRepo = "lx-wnk/kontor"

// defaultUpstream is the fake GitHub every ordinary test runs against: one
// open pull request, one successful merge, one successful comment, an empty
// search result.
func defaultUpstream(called *atomic.Bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"number": 42, "title": "t", "html_url": "u", "draft": false,
				"updated_at": "2026-09-01T10:00:00Z", "user": map[string]any{"login": "lx-wnk"},
				"created_at": "2026-08-15T10:00:00Z",
			}})
		case strings.HasSuffix(r.URL.Path, "/merge"):
			_ = json.NewEncoder(w).Encode(map[string]any{"merged": true, "sha": "deadbeef"})
		case strings.HasSuffix(r.URL.Path, "/comments"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"html_url": "c"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		}
	}
}

// newEnvWithUpstream wires a Handler against an in-memory database with the
// GitHub capabilities catalogued (github.Register) and a fake GitHub served
// by upstream. The Gate carries no Asker, so an "ask" effect fails closed and
// a test can tell deny from ask by the error text alone.
func newEnvWithUpstream(t *testing.T, upstream http.HandlerFunc) (http.Handler, repo.GrantRepo, context.Context) {
	t.Helper()
	return newEnvWithConfig(t, upstream, githubapp.Config{Watch: []string{testRepo}})
}

// newEnvWithConfig is newEnvWithUpstream with the client's repository settings
// (Watch, Exclude) chosen by the test.
func newEnvWithConfig(t *testing.T, upstream http.HandlerFunc, cfg githubapp.Config) (http.Handler, repo.GrantRepo, context.Context) {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	caps := repo.NewCapabilityRepo(bundle.Client)
	resources := repo.NewResourceRepo(bundle.Client)
	grants := repo.NewGrantRepo(bundle.Client)
	ctx := context.Background()
	require.NoError(t, githubapp.Register(ctx, resources, caps))

	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)

	cfg.Token, cfg.BaseURL, cfg.AllowLoopback = "ghp_supersecret", srv.URL, true
	client, err := githubapp.NewClient(cfg)
	require.NoError(t, err)

	h := githubapi.NewHandler(client, memory.Gate{
		Capabilities: caps,
		Grants:       grants,
		GrantUsage:   repo.NewGrantUsageRepo(bundle.Client, bundle.WriteClient),
	})
	r := chi.NewRouter()
	h.Mount(r)
	return r, grants, ctx
}

// newEnv is newEnvWithUpstream fixed to defaultUpstream, plus a flag
// reporting whether it was ever reached — the proof every exclusion and
// gate test needs that GitHub was never called.
func newEnv(t *testing.T) (http.Handler, repo.GrantRepo, *atomic.Bool, context.Context) {
	t.Helper()
	called := &atomic.Bool{}
	h, grants, ctx := newEnvWithUpstream(t, defaultUpstream(called))
	return h, grants, called, ctx
}

func allowGlobally(t *testing.T, grants repo.GrantRepo, ctx context.Context, capName string) {
	t.Helper()
	_, err := grants.Create(ctx, repo.CreateGrantInput{
		CapabilityName: capName,
		Context:        repo.GrantContextFor(repo.GrantContextGlobal, ""),
		Pattern:        "*",
		Mode:           repo.GrantModeAllow,
		GrantedBy:      "test",
	})
	require.NoError(t, err)
}

func do(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestMergeIsDeniedWithNoGrantAndTheReasonNamesTheClassDefault is spec §6 row
// 1, and the reason github.merge is class "spend": with no grant, Decide's
// defaultEffect denies outright rather than asking, and the reason it gives
// names that class default rather than reading like an opaque refusal.
func TestMergeIsDeniedWithNoGrantAndTheReasonNamesTheClassDefault(t *testing.T) {
	h, _, called, _ := newEnv(t)
	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "capability denied")
	require.Contains(t, rec.Body.String(), "spend")
	require.Contains(t, rec.Body.String(), "defaults to deny")
	require.False(t, called.Load(), "GitHub must not be reached before the gate allows the merge")
}

// TestMergeIsAllowedWithAnExplicitGlobalGrant is spec §6 row 2.
func TestMergeIsAllowedWithAnExplicitGlobalGrant(t *testing.T) {
	h, grants, called, ctx := newEnv(t)
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "deadbeef")
	require.True(t, called.Load())
}

// TestExcludedRepoIsRefusedBeforeTheGate is spec §6 row 3 and decision D4: no
// capability question is asked at all.
//
// Deliberately grants NO capability, rather than granting merge globally: a
// "*" pattern grant matches "evil/repo" too (capability.Match treats a
// trailing "*" as a prefix check against everything), so if the gate were
// consulted it would answer allow — and the exclusion check, wherever it
// ran, would still produce the same 403 "excluded" refusal either way.
// With no grant at all, a gate-first bug is distinguishable: the gate alone
// would deny with "capability denied" (class default), a different message
// than the exclusion's, and this test would catch the swap.
func TestExcludedRepoIsRefusedBeforeTheGate(t *testing.T) {
	var called atomic.Bool
	h, _, _ := newEnvWithConfig(t, defaultUpstream(&called), githubapp.Config{Exclude: []string{"evil/*", "lx-wnk/Secret"}})
	for _, repoName := range []string{"evil/repo", "EVIL/Other", "lx-wnk/secret"} {
		rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+repoName+`","number":1}`)
		require.Equal(t, http.StatusForbidden, rec.Code, repoName)
		require.Contains(t, rec.Body.String(), "excluded", repoName)
		require.NotContains(t, rec.Body.String(), "capability denied", repoName)
	}
	require.False(t, called.Load(), "GitHub must not be reached for an excluded repository")
}

// Writes are not limited to a configured list any more: any repository that is
// not excluded is writable, and the capability gate is the guard.
func TestARepoNobodyListedIsWritableOnceTheGateAllows(t *testing.T) {
	h, grants, called, ctx := newEnv(t)
	merge := func() *httptest.ResponseRecorder {
		return do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"someone/else","number":7}`)
	}

	denied := merge()
	require.Equal(t, http.StatusForbidden, denied.Code)
	require.Contains(t, denied.Body.String(), "capability denied", "with no grant the gate, not an allow-list, refuses")
	require.False(t, called.Load())

	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	require.Equal(t, http.StatusOK, merge().Code)
}

// A name the client would put into a request path unchecked is refused before
// the gate: with the allow-list gone, nothing else keeps "owner/.." out.
func TestMalformedRepoIsRefusedBeforeTheGate(t *testing.T) {
	h, grants, called, ctx := newEnv(t)
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	for _, repoName := range []string{"../orgs/x", "owner/..", "a/b/c", "noslash"} {
		rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+repoName+`","number":1}`)
		require.Equal(t, http.StatusForbidden, rec.Code, repoName)
		require.Contains(t, rec.Body.String(), "not an owner/name pair", repoName)
	}
	require.False(t, called.Load())
}

func TestSummaryAndSearchAndCommentEachGateOnTheirOwnCapability(t *testing.T) {
	cases := []struct {
		name     string
		method   string
		target   string
		body     string
		grant    string
		otherCap string
	}{
		{"summary", http.MethodGet, "/api/github/summary", "", githubapp.CapabilityRead, githubapp.CapabilityMerge},
		{"search", http.MethodGet, "/api/github/search?q=flaky", "", githubapp.CapabilitySearch, githubapp.CapabilityRead},
		{"comment", http.MethodPost, "/api/github/comment", `{"repo":"` + testRepo + `","number":42,"body":"hi"}`, githubapp.CapabilityComment, githubapp.CapabilityRead},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A grant on a DIFFERENT capability must not open this route.
			h, grants, _, ctx := newEnv(t)
			allowGlobally(t, grants, ctx, tc.otherCap)
			rec := do(t, h, tc.method, tc.target, tc.body)
			require.Equal(t, http.StatusForbidden, rec.Code, "the wrong grant must not open %s", tc.target)

			h2, grants2, _, ctx2 := newEnv(t)
			allowGlobally(t, grants2, ctx2, tc.grant)
			rec2 := do(t, h2, tc.method, tc.target, tc.body)
			require.Equal(t, http.StatusOK, rec2.Code, "body: %s", rec2.Body.String())
		})
	}
}

// checksField is the subset of pullRequestView's JSON shape these tests read.
type checksField struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Checks struct {
		State  string `json:"state"`
		Passed int    `json:"passed"`
		Failed int    `json:"failed"`
		Total  int    `json:"total"`
	} `json:"checks"`
}

func decodeSummaryPullRequests(t *testing.T, rec *httptest.ResponseRecorder) []checksField {
	t.Helper()
	var body struct {
		Repos []struct {
			PullRequests []checksField `json:"pullRequests"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Repos, 1)
	return body.Repos[0].PullRequests
}

func summaryPullFixture(number int, title, sha string) map[string]any {
	return map[string]any{
		"number": number, "title": title, "html_url": "https://example.test/" + title, "draft": false,
		"updated_at": "2026-09-01T10:00:00Z", "user": map[string]any{"login": "lx-wnk"},
		"created_at": "2026-08-15T10:00:00Z",
		"head":       map[string]any{"sha": sha},
	}
}

// TestSummaryChecksReportsMixedResultsWithCounts proves the state/count
// collapse reaches the wire: one failed check run makes checks.state
// "failure", and passed/failed/total are exact, not just the state.
func TestSummaryChecksReportsMixedResultsWithCounts(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{summaryPullFixture(42, "t", "deadbeef")})
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 2,
				"check_runs": []map[string]any{
					{"status": "completed", "conclusion": "success"},
					{"status": "completed", "conclusion": "failure"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code)

	prs := decodeSummaryPullRequests(t, rec)
	require.Len(t, prs, 1)
	require.Equal(t, "failure", prs[0].Checks.State)
	require.Equal(t, 1, prs[0].Checks.Passed)
	require.Equal(t, 1, prs[0].Checks.Failed)
	require.Equal(t, 2, prs[0].Checks.Total)
}

// TestSummaryChecksReportsNoneWhenThePullRequestHasNoChecks proves a commit
// with zero check runs reads as "none", the same state a failed lookup uses —
// both mean "the panel has nothing to say about CI here".
func TestSummaryChecksReportsNoneWhenThePullRequestHasNoChecks(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{summaryPullFixture(42, "t", "deadbeef")})
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": 0, "check_runs": []any{}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code)

	prs := decodeSummaryPullRequests(t, rec)
	require.Len(t, prs, 1)
	require.Equal(t, "none", prs[0].Checks.State)
	require.Zero(t, prs[0].Checks.Total)
}

// TestSummaryChecksLookupFailureDoesNotBlankThePullRequest is the case that
// matters: a check-run lookup that itself fails (GitHub 500s the check-runs
// endpoint for one pull request) must not turn the summary route's 200 into
// an error, must not drop that pull request from the list, and must not
// affect the other pull request's own checks — only that one PR's checks
// read as "none".
func TestSummaryChecksLookupFailureDoesNotBlankThePullRequest(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				summaryPullFixture(1, "good", "good-sha"),
				summaryPullFixture(2, "broken lookup", "bad-sha"),
			})
		case strings.Contains(r.URL.Path, "/commits/bad-sha/"):
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "server error"})
		case strings.Contains(r.URL.Path, "/commits/good-sha/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 1,
				"check_runs":  []map[string]any{{"status": "completed", "conclusion": "success"}},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, "a failed check-run lookup must not turn the whole summary into an error: %s", rec.Body.String())

	prs := decodeSummaryPullRequests(t, rec)
	require.Len(t, prs, 2, "the pull request whose check lookup failed must still be listed")

	byNumber := map[int]string{}
	for _, pr := range prs {
		byNumber[pr.Number] = pr.Checks.State
	}
	require.Equal(t, "none", byNumber[2], "a failed check-run lookup must read as 'none', not an error")
	require.Equal(t, "success", byNumber[1], "the other pull request's checks must be unaffected")
}

func TestSummaryCarriesCreatedAt(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"number": 42, "title": "t", "html_url": "u", "draft": false,
				"updated_at": "2026-09-01T10:00:00Z",
				"created_at": "2026-08-15T10:00:00Z",
				"user":       map[string]any{"login": "lx-wnk"},
			}})
		case strings.HasSuffix(r.URL.Path, "/search/issues"):
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "is:issue") && strings.Contains(q, "involves") {
				searchItems(w, r, []map[string]any{{
					"number": 7, "title": "Bug",
					"html_url":       "https://github.com/other/repo/issues/7",
					"repository_url": "https://api.github.com/repos/other/repo",
					"updated_at":     "2026-09-01T10:00:00Z",
					"created_at":     "2026-08-10T10:00:00Z",
					"user":           map[string]any{"login": "someone"},
				}})
				return
			}
			searchItems(w, r, nil)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			PullRequests []struct {
				CreatedAt string `json:"createdAt"`
			} `json:"pullRequests"`
			Issues []struct {
				CreatedAt string `json:"createdAt"`
			} `json:"issues"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body.Repos)
	require.Len(t, body.Repos[0].PullRequests, 1)
	require.Contains(t, body.Repos[0].PullRequests[0].CreatedAt, "2026-08-15")

	// Find the repo with issues
	for _, repo := range body.Repos {
		if len(repo.Issues) > 0 {
			require.Contains(t, repo.Issues[0].CreatedAt, "2026-08-10")
			return
		}
	}
	t.Fatal("expected at least one repo with issues")
}

// A pull request only the search found takes a different merge path than a
// watched repository's own list.
func TestSummaryCarriesCreatedAtForASearchOnlyPullRequest(t *testing.T) {
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search/issues") {
			searchItems(w, r, []map[string]any{{
				"number": 9, "title": "Elsewhere",
				"repository_url": "https://api.github.com/repos/other/repo",
				"created_at":     "2026-08-12T10:00:00Z",
			}}, "is:pr")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}, githubapp.Config{})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"createdAt":"2026-08-12T10:00:00Z"`)
}

// A missing date sent as year 0001 would sort first under "created, oldest first".
func TestSummaryOmitsAMissingCreatedAt(t *testing.T) {
	hit := func(number int) map[string]any {
		return map[string]any{"number": number, "repository_url": "https://api.github.com/repos/other/repo"}
	}
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{"number": 42}})
		case r.URL.Path == "/search/issues" && strings.Contains(r.URL.Query().Get("q"), "is:pr"):
			searchItems(w, r, []map[string]any{hit(9)})
		case r.URL.Path == "/search/issues":
			searchItems(w, r, []map[string]any{hit(7)})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	for _, number := range []string{`"number":42`, `"number":9`, `"number":7`} {
		require.Contains(t, rec.Body.String(), number)
	}
	require.NotContains(t, rec.Body.String(), `"createdAt"`)
}

// searchItems answers /search/issues with items only for a query containing
// every one of want, so a test can give the pull-request and the issue searches
// different answers.
func searchItems(w http.ResponseWriter, r *http.Request, items []map[string]any, want ...string) {
	q := r.URL.Query().Get("q")
	for _, w := range want {
		if !strings.Contains(q, w) {
			items = nil
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
}

// TestSummaryMergesInvolvedPullRequestsDedupedAndCapped proves the involves:@me
// search adds pull requests from repositories beyond the watched ones, that a
// search hit duplicating a watched repository's own pull request is dropped in
// favour of the richer answer, and that the merged total never exceeds
// summaryPRCap.
func TestSummaryMergesInvolvedPullRequestsDedupedAndCapped(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{summaryPullFixture(42, "watched", "sha-42")})
		case strings.HasSuffix(r.URL.Path, "/search/issues"):
			items := []map[string]any{{
				// Duplicates the watched repo's own PR #42: must not be counted
				// twice, and the watched repo's title must win.
				"number": 42, "title": "duplicate", "html_url": "https://example.test/dup",
				"repository_url": "https://api.github.com/repos/" + testRepo,
				"updated_at":     "2026-09-02T00:00:00Z",
			}}
			for i := range 24 {
				items = append(items, map[string]any{
					"number": 100 + i, "title": fmt.Sprintf("involved %d", i),
					"html_url":       fmt.Sprintf("https://example.test/other/%d", i),
					"repository_url": "https://api.github.com/repos/other/repo",
					"updated_at":     fmt.Sprintf("2026-09-01T00:%02d:00Z", i),
				})
			}
			searchItems(w, r, items, "is:pr")
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			Repo         string `json:"repo"`
			PullRequests []struct {
				Number int    `json:"number"`
				Title  string `json:"title"`
			} `json:"pullRequests"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))

	total := 0
	foundOtherRepo := false
	for _, repo := range body.Repos {
		total += len(repo.PullRequests)
		if repo.Repo == "other/repo" {
			foundOtherRepo = true
		}
		for _, pr := range repo.PullRequests {
			if repo.Repo == testRepo && pr.Number == 42 {
				require.Equal(t, "watched", pr.Title, "the watched repo's own PR must win over a search hit for the same repo#number")
			}
		}
	}
	require.Equal(t, summaryPRCapForTest, total, "the merged summary must be capped at 20 pull requests")
	require.True(t, foundOtherRepo, "a search hit outside the watched repositories must still be merged in")
}

// summaryPRCapForTest mirrors the unexported summaryPRCap constant so this
// test breaks loudly, not silently, if that cap ever changes.
const summaryPRCapForTest = 20

// TestNoResponseEverCarriesTheToken is spec §6 row 5, on the HTTP surface.
//
// It drives the FAILURE paths on purpose. A token can only escape through a
// string this server builds about a request it made, and a 200 builds none —
// an earlier version of this test asked only for successful answers and passed
// even with the route deleted from Mount, since a 404 with an empty body
// contains no token either. Each case therefore asserts the error it provoked
// actually happened before asserting the token is absent from it.
func TestNoResponseEverCarriesTheToken(t *testing.T) {
	t.Run("an upstream error whose body is echoed back", func(t *testing.T) {
		h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
		})
		for _, c := range githubapp.Capabilities() {
			allowGlobally(t, grants, ctx, c.Name)
		}
		rec := do(t, h, http.MethodGet, "/api/github/search?q=x", "")

		require.Equal(t, http.StatusForbidden, rec.Code, "the upstream failure must reach the client, or this test guards nothing")
		require.Contains(t, rec.Body.String(), "Resource not accessible", "the upstream message must be echoed, or there is no string to leak into")
		require.NotContains(t, rec.Body.String(), "ghp_supersecret")
	})

	t.Run("a transport failure whose cause is concatenated into the message", func(t *testing.T) {
		h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
			// Hijack and drop the connection: the client sees a transport
			// error, not a status, which is the other message-building path.
			hijacker, ok := w.(http.Hijacker)
			require.True(t, ok)
			conn, _, err := hijacker.Hijack()
			require.NoError(t, err)
			_ = conn.Close()
		})
		for _, c := range githubapp.Capabilities() {
			allowGlobally(t, grants, ctx, c.Name)
		}
		rec := do(t, h, http.MethodGet, "/api/github/search?q=x", "")

		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Contains(t, rec.Body.String(), "could not reach github", "the transport path must be the one taken")
		require.NotContains(t, rec.Body.String(), "ghp_supersecret")
	})

	t.Run("the success path", func(t *testing.T) {
		h, grants, _, ctx := newEnv(t)
		for _, c := range githubapp.Capabilities() {
			allowGlobally(t, grants, ctx, c.Name)
		}
		for _, target := range []string{"/api/github/summary", "/api/github/search?q=x"} {
			rec := do(t, h, http.MethodGet, target, "")
			require.Equal(t, http.StatusOK, rec.Code, "%s: %s", target, rec.Body.String())
			require.NotContains(t, rec.Body.String(), "ghp_supersecret", "%s leaked the token", target)
		}
	})
}

func TestUnconfiguredAnswers503NotAnEmptyList(t *testing.T) {
	h := githubapi.NewHandler(nil, memory.Gate{})
	r := chi.NewRouter()
	h.Mount(r)
	rec := do(t, r, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

// TestUpstreamNotFoundMapsTo404 proves the first of the three status-honesty
// cases: a pull request GitHub does not have answers 404, not 502 or 500.
func TestUpstreamNotFoundMapsTo404(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "Not Found"})
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.NotContains(t, rec.Body.String(), "ghp_supersecret")
}

// TestUpstreamForbiddenReadsDifferentlyFromCapabilityDenial proves the second
// case: GitHub itself refusing the token (403) must be distinguishable from
// the gate refusing the caller (also 403) — a caller has to be able to tell
// "the dashboard refused you" from "GitHub refused the dashboard".
func TestUpstreamForbiddenReadsDifferentlyFromCapabilityDenial(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "Resource not accessible by personal access token"})
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.NotContains(t, rec.Body.String(), "capability denied")
	require.Contains(t, rec.Body.String(), "github refused")
	require.NotContains(t, rec.Body.String(), "ghp_supersecret")
}

// TestUpstreamServerErrorMapsToBadGateway proves the third StatusError case:
// any other status GitHub answers with is relayed as 502, not 500 — GitHub
// responded, it just did not respond usefully.
func TestUpstreamServerErrorMapsToBadGateway(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "server error"})
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)
	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.NotContains(t, rec.Body.String(), "ghp_supersecret")
}

// TestTransportFailureMapsToServiceUnavailable proves a failure that never
// reaches GitHub at all (dial refused: the port is closed) produces no
// *githubapp.StatusError, and answers 503 rather than 500 — and still never
// leaks the token, since it is the same do() codepath TestNoResponseEverCarriesTheToken covers for the success case.
func TestTransportFailureMapsToServiceUnavailable(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	caps := repo.NewCapabilityRepo(bundle.Client)
	resources := repo.NewResourceRepo(bundle.Client)
	grants := repo.NewGrantRepo(bundle.Client)
	ctx := context.Background()
	require.NoError(t, githubapp.Register(ctx, resources, caps))

	// A loopback server opened then immediately closed: the URL is
	// well-formed but nothing listens on it, so the request fails to dial —
	// a genuine transport failure, distinct from every StatusError case above.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.Close()

	client, err := githubapp.NewClient(githubapp.Config{
		Token: "ghp_supersecret", BaseURL: srv.URL,
		Watch: []string{testRepo}, AllowLoopback: true,
	})
	require.NoError(t, err)
	h := githubapi.NewHandler(client, memory.Gate{
		Capabilities: caps,
		Grants:       grants,
		GrantUsage:   repo.NewGrantUsageRepo(bundle.Client, bundle.WriteClient),
	})
	r := chi.NewRouter()
	h.Mount(r)
	allowGlobally(t, grants, ctx, githubapp.CapabilityMerge)

	rec := do(t, r, http.MethodPost, "/api/github/merge", `{"repo":"`+testRepo+`","number":42}`)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), "ghp_supersecret")
}

// A revoked or expired token is the most likely real failure of the whole
// integration, and it is a configuration problem. Relayed as 502 it would read
// as "GitHub is broken"; the frontend renders 502 as `failed` ("repair it") and
// 503 as `notAsked` ("configure it"), so the status is the whole message.
func TestUpstreamUnauthorizedReadsAsAConfigurationProblem(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
	})
	for _, c := range githubapp.Capabilities() {
		allowGlobally(t, grants, ctx, c.Name)
	}

	rec := do(t, h, http.MethodGet, "/api/github/search?q=x", "")

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Contains(t, rec.Body.String(), "github.token", "the answer must name the setting to fix")
	require.NotContains(t, rec.Body.String(), "ghp_supersecret")
}

// A search hit carries no head commit, and with nothing watched every pull
// request is a search hit, so the summary resolves the head itself. Without it
// every check would read "none".
func TestSummaryLooksUpChecksForASearchOnlyPullRequest(t *testing.T) {
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/search/issues"):
			searchItems(w, r, []map[string]any{{
				"number": 99, "title": "external", "html_url": "https://example.test/external/99",
				"repository_url": "https://api.github.com/repos/other/repo",
				"updated_at":     "2026-09-02T00:00:00Z", "draft": true, "user": map[string]any{"login": "someone"},
			}}, "is:pr", "involves")
		case r.URL.Path == "/repos/other/repo/pulls/99":
			_ = json.NewEncoder(w).Encode(map[string]any{"head": map[string]any{"sha": "sha-99"}})
		case r.URL.Path == "/repos/other/repo/commits/sha-99/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 1,
				"check_runs":  []map[string]any{{"status": "completed", "conclusion": "success"}},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}, githubapp.Config{})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			Repo         string `json:"repo"`
			PullRequests []struct {
				checksField
				Author string `json:"author"`
				Draft  bool   `json:"draft"`
			} `json:"pullRequests"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Repos, 1, rec.Body.String())
	require.Equal(t, "other/repo", body.Repos[0].Repo)
	require.Len(t, body.Repos[0].PullRequests, 1)
	pr := body.Repos[0].PullRequests[0]
	require.Equal(t, "success", pr.Checks.State)
	require.Equal(t, "someone", pr.Author)
	require.True(t, pr.Draft)
}

// Everything the user is involved in is tracked with nothing configured, issues
// included, and github.exclude removes a repository or a whole owner from both.
func TestSummaryListsIssuesAndDropsExcludedRepositories(t *testing.T) {
	hit := func(repoName string, number int) map[string]any {
		return map[string]any{
			"number": number, "title": repoName, "html_url": "https://example.test/" + repoName,
			"repository_url": "https://api.github.com/repos/" + repoName,
			"updated_at":     "2026-09-02T00:00:00Z", "user": map[string]any{"login": "someone"},
		}
	}
	items := []map[string]any{hit("mine/app", 1), hit("Noisy/Repo", 2), hit("mine/Archive", 3), hit("mine/other", 4)}
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/issues" {
			searchItems(w, r, items, "involves")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}, githubapp.Config{Exclude: []string{"noisy/*", "mine/archive"}})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			Repo         string            `json:"repo"`
			PullRequests []json.RawMessage `json:"pullRequests"`
			Issues       []struct {
				Number int    `json:"number"`
				Author string `json:"author"`
			} `json:"issues"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	issues := map[string]int{}
	for _, r := range body.Repos {
		issues[r.Repo] = len(r.Issues)
	}
	require.Equal(t, map[string]int{"mine/app": 1, "mine/other": 1}, issues, "excluded repositories must not appear at all: %s", rec.Body.String())
}

// The search is the main source, so a failed one is an error: an empty 200 would
// be drawn as "nothing open". 401 is a token problem and reads as one.
func TestSummaryFailsWhenTheSearchFails(t *testing.T) {
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/issues" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}, githubapp.Config{})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Contains(t, rec.Body.String(), "github.token")
}

// A search that names no scope is kept to what the user is involved in, so it
// cannot read all of public GitHub through the token.
func TestSearchIsBoundToWhatTheUserIsInvolvedIn(t *testing.T) {
	var q string
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query().Get("q")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilitySearch)

	rec := do(t, h, http.MethodGet, "/api/github/search?q=flaky", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "flaky involves:@me", q)
}

func TestSummaryListsARepoConfiguredTwiceInDifferentCaseOnce(t *testing.T) {
	repos, err := githubapp.ParseRepos(testRepo + ", LX-WNK/Kontor")
	require.NoError(t, err)
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pulls") {
			_ = json.NewEncoder(w).Encode([]map[string]any{})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}, githubapp.Config{Watch: repos})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Repos, 1, rec.Body.String())
	require.Equal(t, testRepo, body.Repos[0].Repo)
}

// TestGateMatchesGrantPatternsOnOneRepoSpelling proves a repository named in a
// different case is checked against grants in one fixed spelling, so an
// exact-pattern grant or deny covers every case variant: the configured one for
// a watched repository, lower case for any other.
func TestGateMatchesGrantPatternsOnOneRepoSpelling(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"merged": true, "sha": "deadbeef"})
	})
	_, err := grants.Create(ctx, repo.CreateGrantInput{
		CapabilityName: githubapp.CapabilityMerge,
		Context:        repo.GrantContextFor(repo.GrantContextGlobal, ""),
		Pattern:        testRepo,
		Mode:           repo.GrantModeAllow,
		GrantedBy:      "test",
	})
	require.NoError(t, err)

	rec := do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"LX-WNK/Kontor","number":42}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Not watched: the gate sees lower case.
	_, err = grants.Create(ctx, repo.CreateGrantInput{
		CapabilityName: githubapp.CapabilityMerge,
		Context:        repo.GrantContextFor(repo.GrantContextGlobal, ""),
		Pattern:        "someone/else",
		Mode:           repo.GrantModeAllow,
		GrantedBy:      "test",
	})
	require.NoError(t, err)
	rec = do(t, h, http.MethodPost, "/api/github/merge", `{"repo":"Someone/Else","number":42}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

// TestSummaryCarriesInvolvementAndReviewState: the tags come from the searches
// that found each item (also for a watched repository's own pull request), and
// the review state from the reviews lookup; a draft has none.
func TestSummaryCarriesInvolvementAndReviewState(t *testing.T) {
	h, grants, ctx := newEnvWithUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		item := func(n int, repo string) map[string]any {
			return map[string]any{
				"number": n, "title": "t", "html_url": "u", "updated_at": "2026-09-01T00:00:00Z",
				"repository_url": "https://api.github.com/repos/" + repo,
			}
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			_ = json.NewEncoder(w).Encode([]map[string]any{summaryPullFixture(42, "watched", "sha-42")})
		case strings.HasSuffix(r.URL.Path, "/pulls/42/reviews"):
			_, _ = w.Write([]byte(`[{"state":"CHANGES_REQUESTED","user":{"login":"a"}}]`))
		case strings.HasSuffix(r.URL.Path, "/reviews"):
			_, _ = w.Write([]byte(`[{"state":"APPROVED","user":{"login":"a"}}]`))
		case strings.HasSuffix(r.URL.Path, "/search/issues"):
			q := r.URL.Query().Get("q")
			switch {
			case strings.Contains(q, "is:pr") && strings.Contains(q, "review-requested"):
				searchItems(w, r, []map[string]any{item(5, "other/repo")})
			case strings.Contains(q, "is:pr") && strings.Contains(q, "author:"):
				searchItems(w, r, []map[string]any{item(42, testRepo)})
			case strings.Contains(q, "is:issue") && strings.Contains(q, "assignee:"):
				searchItems(w, r, []map[string]any{item(9, "other/repo")})
			default:
				searchItems(w, r, nil)
			}
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)
	rec := do(t, h, http.MethodGet, "/api/github/summary", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body struct {
		Repos []struct {
			Repo         string `json:"repo"`
			PullRequests []struct {
				Number      int      `json:"number"`
				Involvement []string `json:"involvement"`
				ReviewState *string  `json:"reviewState"`
			} `json:"pullRequests"`
			Issues []struct {
				Involvement []string `json:"involvement"`
			} `json:"issues"`
		} `json:"repos"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	for _, repo := range body.Repos {
		for _, pr := range repo.PullRequests {
			require.NotNil(t, pr.ReviewState)
			switch pr.Number {
			case 42:
				require.Equal(t, []string{"author"}, pr.Involvement, "a watched repo's own PR still gets the search tags")
				require.Equal(t, "changes_requested", *pr.ReviewState)
			case 5:
				require.Equal(t, []string{"review_requested"}, pr.Involvement)
				require.Equal(t, "approved", *pr.ReviewState)
			}
		}
		if repo.Repo == "other/repo" {
			require.Len(t, repo.Issues, 1)
			require.Equal(t, []string{"assignee"}, repo.Issues[0].Involvement)
		}
	}
}

// Review Focus 5: a changed github.exclude applies to the next summary request
// with no rebuild, and restoring the previous value restores the listing.
func TestSummaryReadsExcludePerRequest(t *testing.T) {
	exclude := []string{}
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search/issues") && strings.Contains(r.URL.Query().Get("q"), "involves") {
			searchItems(w, r, []map[string]any{{
				"number": 5, "title": "t", "html_url": "u", "updated_at": "2026-09-01T00:00:00Z",
				"repository_url": "https://api.github.com/repos/noisy/app",
			}}, "is:pr")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	}, githubapp.Config{ExcludeFunc: func() []string { return exclude }})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	repoNames := func() []string {
		rec := do(t, h, http.MethodGet, "/api/github/summary", "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Repos []struct {
				Repo string `json:"repo"`
			} `json:"repos"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		names := []string{}
		for _, r := range body.Repos {
			names = append(names, r.Repo)
		}
		return names
	}
	require.Equal(t, []string{"noisy/app"}, repoNames())
	exclude = []string{"noisy/*"}
	require.Empty(t, repoNames())
	exclude = []string{}
	require.Equal(t, []string{"noisy/app"}, repoNames())
}

// Two summaries inside the cache window run the searches once, yet a changed
// github.exclude still applies to the second one; ?refresh=1 searches again.
func TestSummaryReusesSearchesButAppliesExcludeAndRefresh(t *testing.T) {
	exclude := []string{}
	var searches atomic.Int32
	h, grants, ctx := newEnvWithConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search/issues") {
			searches.Add(1)
			searchItems(w, r, []map[string]any{{
				"number": 5, "title": "t", "html_url": "u", "updated_at": "2026-09-01T00:00:00Z",
				"repository_url": "https://api.github.com/repos/noisy/app",
			}}, "is:pr", "involves")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
	}, githubapp.Config{ExcludeFunc: func() []string { return exclude }})
	allowGlobally(t, grants, ctx, githubapp.CapabilityRead)

	repos := func(path string) int {
		rec := do(t, h, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Repos []struct{ Repo string } `json:"repos"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		return len(body.Repos)
	}
	require.Equal(t, 1, repos("/api/github/summary"))
	first := searches.Load()
	require.Positive(t, first)

	exclude = []string{"noisy/*"}
	require.Equal(t, 0, repos("/api/github/summary"), "exclude applies on the very next request")
	require.Equal(t, first, searches.Load(), "no second search round inside the window")

	require.Equal(t, 0, repos("/api/github/summary?refresh=1"))
	require.Greater(t, searches.Load(), first, "refresh searches again")
}
