package github_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/apps/github"
)

func TestParseReposAcceptsOwnerNamePairsAndRejectsEverythingElse(t *testing.T) {
	got, err := github.ParseRepos(" lx-wnk/kontor , golang/go ")
	require.NoError(t, err)
	require.Equal(t, []string{"lx-wnk/kontor", "golang/go"}, got)

	empty, err := github.ParseRepos("")
	require.NoError(t, err)
	require.Empty(t, empty)

	for _, bad := range []string{"agent-dashboard", "a/b/c", "/name", "owner/", "own er/name"} {
		_, err := github.ParseRepos(bad)
		require.Errorf(t, err, "ParseRepos(%q) must refuse a malformed entry", bad)
	}
}

func TestParseReposDropsCaseInsensitiveDuplicatesKeepingTheFirstSpelling(t *testing.T) {
	got, err := github.ParseRepos("lx-wnk/kontor,LX-WNK/Kontor,a/b")
	require.NoError(t, err)
	require.Equal(t, []string{"lx-wnk/kontor", "a/b"}, got)
}

// TestParseReposRefusesPathTraversalShapedEntries is D4 at the parse level:
// a repository name that could be read two ways must be refused outright,
// never silently normalised into something else — the same lesson that
// produced obsidian.resolveVaultPath. "../" is not a valid owner/name
// character, so it fails the segment check rather than being cleaned into a
// different, possibly-allowed repository.
func TestParseReposRefusesPathTraversalShapedEntries(t *testing.T) {
	for _, bad := range []string{"../secret/repo", "owner/../other", "owner/..", "../..", "owner/name/../other"} {
		_, err := github.ParseRepos(bad)
		require.Errorf(t, err, "ParseRepos(%q) must refuse a path-traversal-shaped entry, not normalise it", bad)
	}
}

func TestParseExcludeAcceptsRepositoriesAndOwnerWildcards(t *testing.T) {
	got, err := github.ParseExclude(" lx-wnk/kontor , Noisy/* ,noisy/*")
	require.NoError(t, err)
	require.Equal(t, []string{"lx-wnk/kontor", "Noisy/*"}, got)

	empty, err := github.ParseExclude("")
	require.NoError(t, err)
	require.Empty(t, empty)

	for _, bad := range []string{"owner", "owner/", "/*", "*/repo", "own er/*", "../*", "owner/a*", "owner/*/x", "a/b/*"} {
		_, err := github.ParseExclude(bad)
		require.Errorf(t, err, "ParseExclude(%q) must refuse a malformed entry, not skip it", bad)
	}

	// The wildcard belongs to the exclude list only.
	_, err = github.ParseRepos("owner/*")
	require.Error(t, err)
}

// newFakeGitHub serves the four endpoints the client calls and records the
// last request it saw, so a test can prove both what was sent and that
// nothing was sent at all.
func newFakeGitHub(t *testing.T) (*httptest.Server, *http.Request, *bool) {
	t.Helper()
	var last http.Request
	called := false
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/lx-wnk/kontor/pulls", func(w http.ResponseWriter, r *http.Request) {
		called, last = true, *r
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"number": 42, "title": "Add the cockpit", "draft": false,
			"html_url":   "https://github.com/lx-wnk/kontor/pull/42",
			"updated_at": "2026-09-01T10:00:00Z",
			"created_at": "2026-08-15T10:00:00Z",
			"user":       map[string]any{"login": "lx-wnk"},
		}})
	})
	mux.HandleFunc("/search/issues", func(w http.ResponseWriter, r *http.Request) {
		called, last = true, *r
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{
			"number": 7, "title": "Flaky test",
			"html_url":       "https://github.com/lx-wnk/kontor/issues/7",
			"repository_url": "https://api.github.com/repos/lx-wnk/kontor",
			"created_at":     "2026-08-15T10:00:00Z",
			"updated_at":     "2026-09-01T10:00:00Z",
		}}})
	})
	mux.HandleFunc("/repos/lx-wnk/kontor/issues/42/comments", func(w http.ResponseWriter, r *http.Request) {
		called, last = true, *r
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"html_url": "https://github.com/lx-wnk/kontor/pull/42#issuecomment-1"})
	})
	mux.HandleFunc("/repos/lx-wnk/kontor/pulls/42/merge", func(w http.ResponseWriter, r *http.Request) {
		called, last = true, *r
		_ = json.NewEncoder(w).Encode(map[string]any{"merged": true, "sha": "deadbeef"})
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, &last, &called
}

func newTestClient(t *testing.T, ts *httptest.Server) *github.Client {
	t.Helper()
	c, err := github.NewClient(github.Config{
		Token:   "ghp_test",
		BaseURL: ts.URL,
		Watch:   []string{"lx-wnk/kontor"},
		// The fake server listens on loopback, which validation.SafeDialContext
		// refuses by design. Tests opt out of the guard; production never does.
		AllowLoopback: true,
	})
	require.NoError(t, err)
	return c
}

// clientExcluding builds a client that tracks everything but exclude. Nothing
// here issues a request, so no fake server is needed.
func clientExcluding(t *testing.T, exclude ...string) *github.Client {
	t.Helper()
	c, err := github.NewClient(github.Config{Token: "ghp_test", BaseURL: "https://api.github.test", Exclude: exclude})
	require.NoError(t, err)
	return c
}

func TestOpenPullRequestsSendsTheTokenAndParsesTheAnswer(t *testing.T) {
	ts, last, _ := newFakeGitHub(t)
	prs, err := newTestClient(t, ts).OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	require.NoError(t, err)
	require.Len(t, prs, 1)
	require.Equal(t, 42, prs[0].Number)
	require.Equal(t, "Add the cockpit", prs[0].Title)
	require.Equal(t, "lx-wnk", prs[0].Author)
	require.Equal(t, "Bearer ghp_test", last.Header.Get("Authorization"))
	require.Equal(t, "open", last.URL.Query().Get("state"))
	require.Equal(t, "5", last.URL.Query().Get("per_page"))
	require.False(t, prs[0].CreatedAt.IsZero())
}

func TestOpenPullRequestsParsesCreatedAt(t *testing.T) {
	ts, _, _ := newFakeGitHub(t)
	prs, err := newTestClient(t, ts).OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	require.NoError(t, err)
	require.Len(t, prs, 1)
	require.Equal(t, 2026, prs[0].CreatedAt.Year())
	require.Equal(t, time.August, prs[0].CreatedAt.Month())
}

// TestEveryRepoScopedCallRefusesAnExcludedRepo is D4 at the client level: the
// exclusion is a property of the configured client, so it holds even for a
// caller that reached the client without asking the gate.
func TestEveryRepoScopedCallRefusesAnExcludedRepo(t *testing.T) {
	ts, _, called := newFakeGitHub(t)
	c, err := github.NewClient(github.Config{Token: "ghp_test", BaseURL: ts.URL, AllowLoopback: true, Exclude: []string{"evil/*", "lx-wnk/Secret"}})
	require.NoError(t, err)
	ctx := context.Background()

	for _, repoName := range []string{"evil/repo", "EVIL/Other", "lx-wnk/secret"} {
		_, err := c.OpenPullRequests(ctx, repoName, 5)
		require.ErrorIs(t, err, github.ErrRepoNotTracked, repoName)
		_, err = c.Comment(ctx, repoName, 1, "hi")
		require.ErrorIs(t, err, github.ErrRepoNotTracked, repoName)
		_, err = c.MergePullRequest(ctx, repoName, 1, "squash")
		require.ErrorIs(t, err, github.ErrRepoNotTracked, repoName)
		_, err = c.HeadSHA(ctx, repoName, 1)
		require.ErrorIs(t, err, github.ErrRepoNotTracked, repoName)
		_, err = c.Checks(ctx, repoName, "deadbeef")
		require.ErrorIs(t, err, github.ErrRepoNotTracked, repoName)
	}
	require.False(t, *called, "no request may reach GitHub for an excluded repository")
}

// With no github.repos and no github.exclude every repository is tracked, which
// is why a name that is not an owner/name pair must still be refused: nothing
// else keeps a path-shaped value out of the request URL.
func TestCanonicalRepoTracksEverythingButMalformedNames(t *testing.T) {
	c := clientExcluding(t)
	got, err := c.CanonicalRepo("Anyone/Anything")
	require.NoError(t, err)
	require.Equal(t, "anyone/anything", got, "an unwatched repository reaches the gate in lower case")

	for _, bad := range []string{"", "noslash", "a/b/c", "../orgs/x", "owner/..", "own er/name", "/name", "owner/"} {
		_, err := c.CanonicalRepo(bad)
		require.ErrorIs(t, err, github.ErrRepoNotTracked, "%q", bad)
	}
}

// Exclusion is matched like GitHub matches names, case-insensitively, and
// owner/* covers every repository of that owner but not a lookalike owner.
func TestExcludeMatchesRepositoryNamesCaseInsensitively(t *testing.T) {
	c := clientExcluding(t, "LX-Wnk/Kontor", "Noisy/*")
	for repoName, tracked := range map[string]bool{
		"lx-wnk/kontor":      false,
		"LX-WNK/KONTOR":      false,
		"lx-wnk/kontor-fork": true,
		"lx-wnk/other":       true,
		"noisy/anything":     false,
		"NOISY/Thing":        false,
		"noisy-corp/thing":   true,
	} {
		_, err := c.CanonicalRepo(repoName)
		require.Equal(t, tracked, err == nil, repoName)
	}
}

func TestCommentAndMergeReturnTheirResultURLs(t *testing.T) {
	ts, last, _ := newFakeGitHub(t)
	c := newTestClient(t, ts)
	ctx := context.Background()

	url, err := c.Comment(ctx, "lx-wnk/kontor", 42, "looks good")
	require.NoError(t, err)
	require.Contains(t, url, "issuecomment")
	require.Equal(t, http.MethodPost, last.Method)

	sha, err := c.MergePullRequest(ctx, "lx-wnk/kontor", 42, "squash")
	require.NoError(t, err)
	require.Equal(t, "deadbeef", sha)
	require.Equal(t, http.MethodPut, last.Method)
}

func TestSearchIssuesReportsTheOwningRepository(t *testing.T) {
	ts, last, _ := newFakeGitHub(t)
	hits, err := newTestClient(t, ts).SearchIssues(context.Background(), "is:open flaky")
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "lx-wnk/kontor", hits[0].Repo)
	require.Equal(t, 7, hits[0].Number)
	require.Contains(t, last.URL.Query().Get("q"), "flaky")
}

// TestInvolvedPullRequestsTagsEachItemWithTheSearchesThatFoundIt: every
// qualifier is its own search, none is limited to a list of repositories, and a
// pull request several searches found comes back once with all its tags.
func TestInvolvedPullRequestsTagsEachItemWithTheSearchesThatFoundIt(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	// The five pull request searches are answered once all have arrived: they must run at the same time.
	var arrived sync.WaitGroup
	arrived.Add(5)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/search/issues", r.URL.Path)
		q := r.URL.Query().Get("q")
		mu.Lock()
		queries = append(queries, q)
		mu.Unlock()
		if strings.HasPrefix(q, "is:pr") {
			arrived.Done()
			arrived.Wait()
		}
		item := func(n int, updated string) map[string]any {
			return map[string]any{
				"number": n, "title": "pr", "draft": n == 7,
				"html_url":       "https://github.com/other/repo/pull/" + updated,
				"repository_url": "https://api.github.com/repos/other/repo",
				"updated_at":     updated, "user": map[string]any{"login": "someone"},
			}
		}
		var items []map[string]any
		switch {
		case strings.Contains(q, "review-requested"):
			items = []map[string]any{item(7, "2026-09-01T10:00:00Z")}
		case strings.Contains(q, "author:"):
			items = []map[string]any{item(7, "2026-09-01T10:00:00Z"), item(8, "2026-09-02T10:00:00Z")}
		case strings.Contains(q, "mentions:"):
			items = []map[string]any{item(7, "2026-09-01T10:00:00Z")}
		case strings.Contains(q, "involves:"):
			items = []map[string]any{item(9, "2026-09-03T10:00:00Z")}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	t.Cleanup(ts.Close)

	c, err := github.NewClient(github.Config{Token: "ghp_test", BaseURL: ts.URL, AllowLoopback: true})
	require.NoError(t, err)

	prs, err := c.InvolvedPullRequests(context.Background())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{
		"is:pr is:open involves:@me", "is:pr is:open review-requested:@me", "is:pr is:open author:@me",
		"is:pr is:open assignee:@me", "is:pr is:open mentions:@me",
	}, queries)
	require.Len(t, prs, 3)
	byNumber := map[int][]string{}
	for _, p := range prs {
		byNumber[p.Number] = p.Involvement
	}
	require.Equal(t, []string{"review_requested", "author", "mentioned"}, byNumber[7])
	require.Equal(t, []string{"author"}, byNumber[8])
	require.Empty(t, byNumber[9], "found only by involves: (a commenter) proves no narrower tag")
	require.Equal(t, 9, prs[0].Number, "newest first")

	queries = nil
	_, err = c.InvolvedIssues(context.Background())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"is:issue is:open involves:@me", "is:issue is:open author:@me", "is:issue is:open assignee:@me", "is:issue is:open mentions:@me"}, queries)
}

func TestReviewStateMapsTheLatestDecisiveReviewPerReviewer(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"none":                          {`[]`, "review_required"},
		"comment only":                  {`[{"state":"COMMENTED","user":{"login":"a"}}]`, "review_required"},
		"approved":                      {`[{"state":"APPROVED","user":{"login":"a"}}]`, "approved"},
		"changes then approve":          {`[{"state":"CHANGES_REQUESTED","user":{"login":"a"}},{"state":"APPROVED","user":{"login":"a"}}]`, "approved"},
		"approve then changes":          {`[{"state":"APPROVED","user":{"login":"a"}},{"state":"CHANGES_REQUESTED","user":{"login":"a"}}]`, "changes_requested"},
		"one blocks the other approves": {`[{"state":"APPROVED","user":{"login":"a"}},{"state":"CHANGES_REQUESTED","user":{"login":"b"}}]`, "changes_requested"},
		"dismissed withdraws":           {`[{"state":"CHANGES_REQUESTED","user":{"login":"a"}},{"state":"DISMISSED","user":{"login":"a"}}]`, "review_required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/repos/other/repo/pulls/3/reviews", r.URL.Path)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(ts.Close)
			c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, AllowLoopback: true})
			require.NoError(t, err)
			got, err := c.ReviewState(context.Background(), "other/repo", 3)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// ExcludeFunc is read on every check: a change applies to the very next call.
func TestExcludeFuncIsReadOnEveryCheck(t *testing.T) {
	exclude := []string{}
	c, err := github.NewClient(github.Config{Token: "t", Watch: []string{"mine/app"}, ExcludeFunc: func() []string { return exclude }})
	require.NoError(t, err)
	_, err = c.CanonicalRepo("mine/app")
	require.NoError(t, err)
	require.Equal(t, []string{"mine/app"}, c.Watched())

	exclude = []string{"Mine/*"}
	_, err = c.CanonicalRepo("mine/app")
	require.ErrorIs(t, err, github.ErrRepoNotTracked)
	require.Empty(t, c.Watched(), "exclusion wins over watching, live")

	exclude = nil
	require.Equal(t, []string{"mine/app"}, c.Watched())
}

// An excluded repository never leaves the client, whatever the search found.
func TestInvolvedItemsDropExcludedRepositories(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[
			{"number":1,"title":"kept","html_url":"u1","repository_url":"https://api.github.com/repos/mine/app"},
			{"number":2,"title":"repo","html_url":"u2","repository_url":"https://api.github.com/repos/Mine/Archive"},
			{"number":3,"title":"owner","html_url":"u3","repository_url":"https://api.github.com/repos/noisy/anything"},
			{"number":4,"title":"no repo","html_url":"u4"}
		]}`))
	}))
	t.Cleanup(ts.Close)
	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, AllowLoopback: true, Exclude: []string{"mine/archive", "noisy/*"}})
	require.NoError(t, err)

	issues, err := c.InvolvedIssues(context.Background())
	require.NoError(t, err)
	require.Len(t, issues, 1)
	require.Equal(t, "mine/app", issues[0].Repo)
}

func TestHeadSHAReadsThePullRequestHead(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/repos/other/repo/pulls/9", r.URL.Path)
		_, _ = w.Write([]byte(`{"head":{"sha":"abc123"}}`))
	}))
	t.Cleanup(ts.Close)
	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, AllowLoopback: true})
	require.NoError(t, err)

	sha, err := c.HeadSHA(context.Background(), "other/repo", 9)
	require.NoError(t, err)
	require.Equal(t, "abc123", sha)
}

// TestClientErrorsNeverCarryTheToken: an upstream 401 is the single most
// likely error a user will paste into an issue.
func TestClientErrorsNeverCarryTheToken(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
	}))
	t.Cleanup(ts.Close)
	c, err := github.NewClient(github.Config{Token: "ghp_supersecret", BaseURL: ts.URL, Watch: []string{"lx-wnk/kontor"}, AllowLoopback: true})
	require.NoError(t, err)

	_, err = c.OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	require.Error(t, err)
	require.False(t, strings.Contains(err.Error(), "ghp_supersecret"), "the token must never appear in an error: %v", err)
}

func TestNewClientRefusesAnUnparseableBaseURL(t *testing.T) {
	_, err := github.NewClient(github.Config{Token: "t", BaseURL: "://nope", Watch: []string{"a/b"}})
	require.Error(t, err)
}

// TestNewClientRequiresLoopbackOptOut proves the SSRF guard is actually wired
// in production mode: with AllowLoopback left false (the zero value, and what
// serverapp.buildGitHubClient always uses), a BaseURL pointing at loopback is
// refused by validation.SafeDialContext on the first request, exactly as the
// GitHub Enterprise-on-LAN limitation documented on NewClient describes.
func TestNewClientRequiresLoopbackOptOut(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	}))
	t.Cleanup(ts.Close)

	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, Watch: []string{"lx-wnk/kontor"}})
	require.NoError(t, err)

	_, err = c.OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	require.Error(t, err)
}

// TestChecksSummarisesMixedCheckRuns proves the state/count collapse: one
// failed run makes the whole commit "failure", and the counts are exact.
func TestChecksSummarisesMixedCheckRuns(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/repos/lx-wnk/kontor/commits/deadbeef/check-runs", r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 3,
			"check_runs": []map[string]any{
				{"status": "completed", "conclusion": "success"},
				{"status": "completed", "conclusion": "failure"},
				{"status": "in_progress", "conclusion": nil},
			},
		})
	}))
	t.Cleanup(ts.Close)

	summary, err := newTestClient(t, ts).Checks(context.Background(), "lx-wnk/kontor", "deadbeef")
	require.NoError(t, err)
	require.Equal(t, github.CheckStateFailure, summary.State)
	require.Equal(t, 1, summary.Passed)
	require.Equal(t, 1, summary.Failed)
	require.Equal(t, 3, summary.Total)
}

// TestChecksReportsNoneWhenGitHubHasNoCheckRuns proves the zero-total case:
// a commit nobody configured CI for must read as "none", not "success" —
// zero checks is not the same claim as zero failures.
func TestChecksReportsNoneWhenGitHubHasNoCheckRuns(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": 0, "check_runs": []any{}})
	}))
	t.Cleanup(ts.Close)

	summary, err := newTestClient(t, ts).Checks(context.Background(), "lx-wnk/kontor", "deadbeef")
	require.NoError(t, err)
	require.Equal(t, github.CheckStateNone, summary.State)
	require.Zero(t, summary.Total)
}

func TestChecksRefusesAnEmptySHAWithoutCallingGitHub(t *testing.T) {
	ts, _, called := newFakeGitHub(t)
	_, err := newTestClient(t, ts).Checks(context.Background(), "lx-wnk/kontor", "")
	require.Error(t, err)
	require.False(t, *called)
}

// TestStatusErrorDistinguishesNotFoundFromForbidden proves a caller can tell
// "no such repository/PR" (404) apart from "token lacks scope" (403) via
// errors.As, instead of parsing the error string — the distinction Task 5/6
// need to turn into honest HTTP status codes and MCP tool errors.
func TestStatusErrorDistinguishesNotFoundFromForbidden(t *testing.T) {
	status := http.StatusNotFound
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "test message"})
	}))
	t.Cleanup(ts.Close)
	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, Watch: []string{"lx-wnk/kontor"}, AllowLoopback: true})
	require.NoError(t, err)

	_, err = c.OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	var notFound *github.StatusError
	require.ErrorAs(t, err, &notFound)
	require.Equal(t, http.StatusNotFound, notFound.StatusCode)

	status = http.StatusForbidden
	_, err = c.OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	var forbidden *github.StatusError
	require.ErrorAs(t, err, &forbidden)
	require.Equal(t, http.StatusForbidden, forbidden.StatusCode)

	require.NotEqual(t, notFound.StatusCode, forbidden.StatusCode, "404 and 403 must be distinguishable, not collapsed into one opaque error")
}

// A query that names no scope would read all of public GitHub through the
// user's token, so it is kept to what the user is involved in.
func TestBoundQueryScopesAnUnscopedQueryToTheUser(t *testing.T) {
	require.Equal(t, "crash on startup involves:@me", github.BoundQuery("crash on startup"))
	// A bare word that merely contains a qualifier's letters is not a qualifier
	// (the check is per whitespace-separated field), and neither is a negated one.
	require.Equal(t, "repository refactor involves:@me", github.BoundQuery("repository refactor"))
	require.Equal(t, "bug -repo:a/b involves:@me", github.BoundQuery("bug -repo:a/b"))
}

func TestBoundQueryLeavesAScopedQueryAlone(t *testing.T) {
	for _, query := range []string{
		"bug repo:lx-wnk/other", "bug org:lx-wnk", "bug user:lx-wnk", "bug owner:lx-wnk",
		"bug REPO:Lx-Wnk/Other", "bug involves:someone",
	} {
		require.Equal(t, query, github.BoundQuery(query))
	}
}

// Excluded repositories are dropped from the answer, not the question: bounding
// the query alone would rely on a list of GitHub's scope qualifiers being
// complete, and `owner:` once proved it was not.
func TestSearchIssuesDropsAHitInAnExcludedRepository(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[
			{"number":1,"title":"tracked","html_url":"https://x.test/1","repository_url":"https://api.github.com/repos/lx-wnk/kontor"},
			{"number":2,"title":"excluded","html_url":"https://x.test/2","repository_url":"https://api.github.com/repos/OtherCorp/Private"}
		]}`))
	}))
	t.Cleanup(ts.Close)

	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, AllowLoopback: true, Exclude: []string{"othercorp/*"}})
	require.NoError(t, err)
	hits, err := c.SearchIssues(context.Background(), "anything")
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "lx-wnk/kontor", hits[0].Repo)
}

func TestWatchedRepositoriesKeepTheirSpellingAndExclusionWinsOverWatching(t *testing.T) {
	ts, _, called := newFakeGitHub(t)
	c, err := github.NewClient(github.Config{
		Token: "ghp_test", BaseURL: ts.URL, AllowLoopback: true,
		Watch:   []string{"LX-Wnk/Kontor", "other/repo", "noisy/thing"},
		Exclude: []string{"noisy/*"},
	})
	require.NoError(t, err)

	require.Equal(t, []string{"LX-Wnk/Kontor", "other/repo"}, c.Watched(), "an excluded repository is not watched")
	configured, err := c.CanonicalRepo("lx-wnk/KONTOR")
	require.NoError(t, err)
	require.Equal(t, "LX-Wnk/Kontor", configured)

	prs, err := c.OpenPullRequests(context.Background(), "lx-wnk/kontor", 5)
	require.NoError(t, err)
	require.Len(t, prs, 1)
	require.True(t, *called)
}

func TestSearchHitsCarryTheWatchedRepoSpelling(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[
			{"number":1,"title":"listed","html_url":"https://x.test/1","repository_url":"https://api.github.com/repos/LX-WNK/Kontor"}
		]}`))
	}))
	t.Cleanup(ts.Close)

	c := newTestClient(t, ts)
	hits, err := c.SearchIssues(context.Background(), "anything")
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "lx-wnk/kontor", hits[0].Repo)

	involved, err := c.InvolvedIssues(context.Background())
	require.NoError(t, err)
	require.Len(t, involved, 1)
	require.Equal(t, "lx-wnk/kontor", involved[0].Repo, "a search hit groups with the watched repository's own pull requests")
}

// One summary costs nine searches against a limit of 30 a minute, so the raw
// answers are reused for a short while; an explicit refresh bypasses that.
func TestInvolvedSearchesAreCachedAndRefreshBypasses(t *testing.T) {
	var searches atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		searches.Add(1)
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(ts.Close)
	c, err := github.NewClient(github.Config{Token: "t", BaseURL: ts.URL, AllowLoopback: true})
	require.NoError(t, err)

	_, err = c.InvolvedPullRequests(context.Background())
	require.NoError(t, err)
	_, err = c.InvolvedPullRequests(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 5, searches.Load(), "the second round is served from the cache")

	_, err = c.InvolvedPullRequests(github.WithFreshSearch(context.Background()))
	require.NoError(t, err)
	require.EqualValues(t, 10, searches.Load())
}
