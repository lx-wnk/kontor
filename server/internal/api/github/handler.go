// Package github implements the HTTP surface over the GitHub Application:
// one route per capability, each gated by memory.Gate.
//
// Every capability the application declares must be reachable both here and
// as an MCP tool. That is not a preference: a seam wired on one surface only
// is a hole, and this project has shipped one twice. A surface-parity test in
// internal/mcp/tools (the companion task that adds the tools) asserts the
// pairing holds.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/errgroup"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	githubapp "github.com/lx-wnk/kontor/server/internal/apps/github"
	"github.com/lx-wnk/kontor/server/internal/capability"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/memory"
)

// Handler serves /api/github/*.
type Handler struct {
	client *githubapp.Client
	gate   memory.Gate
}

// NewHandler creates a Handler. client is nil when GitHub is unconfigured
// (see serverapp.buildGitHubClient); every route then answers 503 rather than
// the route not existing at all, mirroring api/obsidian.
func NewHandler(client *githubapp.Client, gate memory.Gate) *Handler {
	return &Handler{client: client, gate: gate}
}

// Mount registers the /api/github/* routes on r.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/github/summary", apierr.ErrorMiddleware(h.summary))
	r.Get("/api/github/search", apierr.ErrorMiddleware(h.search))
	r.Post("/api/github/comment", apierr.ErrorMiddleware(h.comment))
	r.Post("/api/github/merge", apierr.ErrorMiddleware(h.merge))
}

// githubScope is the context every Authorize call below runs against. A
// personal access token is one machine-wide credential — github.Register
// catalogues the application at repo.GlobalScope() — so there is no
// caller-supplied scope to parse, matching the Obsidian tools.
func githubScope() repo.Scope { return repo.GlobalScope() }

func (h *Handler) ready() error {
	if h.client == nil {
		return apierr.NewAppError(http.StatusServiceUnavailable, "github is not configured")
	}
	return nil
}

// allow runs the two checks in the order decision D4 fixes: the repository
// check (an owner/name pair that github.exclude does not cover) FIRST, without
// a capability question, then the gate on the very same owner/name string the
// client will act on.
//
// Both capability.ErrDenied and capability.ErrAskRequired mean "forbidden" to
// this route's caller, so both map to 403 rather than the 500 ErrorMiddleware
// would give an unrecognised error. Their message ("capability denied: ..."
// or "capability requires approval but no asker is configured: ...") never
// reads like githubStatusError's 403 below — that distinction is what lets a
// caller tell "the dashboard refused you" from "GitHub refused the
// dashboard".
func (h *Handler) allow(r *http.Request, capName, repoName string) error {
	if repoName != "" {
		canonical, err := h.client.CanonicalRepo(repoName)
		if err != nil {
			return apierr.NewAppError(http.StatusForbidden, err.Error())
		}
		// The gate matches grant patterns on one fixed spelling, so a case
		// variant cannot slip past a deny grant.
		repoName = canonical
	}
	if err := h.gate.Authorize(r.Context(), capName, repoName, githubScope()); err != nil {
		if errors.Is(err, capability.ErrDenied) || errors.Is(err, capability.ErrAskRequired) {
			return apierr.NewAppError(http.StatusForbidden, err.Error())
		}
		return err
	}
	return nil
}

// githubStatusError translates a failed client call into the exact HTTP
// status a caller needs to tell three different failures apart:
//
//   - a repository or pull request that does not exist (GitHub answered 404)
//   - a token that GitHub itself refused as lacking scope (GitHub answered
//     403) — worded so the message never contains "capability denied",
//     because that 403 must read differently from allow()'s: one is the
//     dashboard refusing the caller, the other is GitHub refusing the
//     dashboard
//   - anything else GitHub answered with, relayed as 502 (Bad Gateway):
//     GitHub responded, just not usefully
//
// errors.As is required rather than a message match because a transport
// failure — the request never got a response at all (DNS, dial, TLS,
// timeout) — produces no *githubapp.StatusError; that case falls through to
// 503, since the token itself never rides in that error (see
// githubapp.Client.do's own doc comment).
func githubStatusError(err error) error {
	// An exclusion is this server's own decision, not GitHub's. Without this it
	// would fall past the errors.As below to the 503 line and read as "could not
	// reach github" — a refusal reported as an outage, which the cockpit then
	// draws as "not configured".
	if errors.Is(err, githubapp.ErrRepoNotTracked) {
		return apierr.NewAppError(http.StatusForbidden, err.Error())
	}
	var statusErr *githubapp.StatusError
	if errors.As(err, &statusErr) {
		switch statusErr.StatusCode {
		case http.StatusNotFound:
			return apierr.NewAppError(http.StatusNotFound, statusErr.Error())
		case http.StatusForbidden:
			return apierr.NewAppError(http.StatusForbidden, "github refused the request: "+statusErr.Error())
		// A 401 is a token problem — revoked, expired, mistyped — which is the
		// most likely real failure of all. Relaying it as 502 would say "GitHub
		// is broken" about a setting the operator can fix, so it takes the same
		// 503 the unconfigured case takes: both mean configure it, not repair it.
		case http.StatusUnauthorized:
			return apierr.NewAppError(http.StatusServiceUnavailable, "github rejected the configured token (HTTP 401): check github.token")
		default:
			return apierr.NewAppError(http.StatusBadGateway, statusErr.Error())
		}
	}
	return apierr.NewAppError(http.StatusServiceUnavailable, "github: could not reach github: "+err.Error())
}

// pullRequestView is the camelCase JSON shape of one open pull request.
// Hand-written rather than encoding the client's struct: the wire format is
// this package's contract, and a field added to the client later must not
// silently become public.
type pullRequestView struct {
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	Author    string     `json:"author"`
	URL       string     `json:"url"`
	Draft     bool       `json:"draft"`
	UpdatedAt time.Time  `json:"updatedAt"`
	CreatedAt time.Time  `json:"createdAt,omitzero"`
	Checks    checksView `json:"checks"`
	// Involvement is why the pull request is listed, in a fixed order; empty
	// for one found only through github.repos or a comment.
	Involvement []string `json:"involvement"`
	// ReviewState is "approved", "changes_requested", "review_required", or
	// null for a draft or when the reviews lookup failed.
	ReviewState *string `json:"reviewState"`
}

// issueView is the camelCase JSON shape of one open issue.
type issueView struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	Author      string    `json:"author"`
	URL         string    `json:"url"`
	UpdatedAt   time.Time `json:"updatedAt"`
	CreatedAt   time.Time `json:"createdAt,omitzero"`
	Involvement []string  `json:"involvement"`
}

// checksView is the pull request's check-run state, collapsed to what the
// cockpit panel draws: a state plus the counts behind it. State is "none"
// both when GitHub reports no checks for the commit and when the check-run
// lookup itself failed — see summary(), which never lets that lookup turn a
// working 200 summary into an error or blank the other pull requests.
type checksView struct {
	State  string `json:"state"`
	Passed int    `json:"passed"`
	Failed int    `json:"failed"`
	Total  int    `json:"total"`
	URL    string `json:"url"`
}

// noChecksView is the checksView every pull request starts with: "none",
// pointing at the checks tab a human would open to look for themselves.
func noChecksView(prURL string) checksView {
	return checksView{State: string(githubapp.CheckStateNone), URL: prURL + "/checks"}
}

// repoSummary carries one repository's open pull requests and issues, or the
// reason that one watched repository could not be read. A per-repository Error,
// rather than one failed request for the whole panel: with three watched
// repositories, one rate-limited repository must not blank the other two.
type repoSummary struct {
	Repo         string            `json:"repo"`
	PullRequests []pullRequestView `json:"pullRequests"`
	Issues       []issueView       `json:"issues"`
	Error        string            `json:"error,omitempty"`
}

type summaryResponse struct {
	Repos []repoSummary `json:"repos"`
}

// summaryPRLimit is how many open pull requests each watched repository
// (github.repos) contributes on its own.
const summaryPRLimit = 5

// summaryPRCap and summaryIssueCap are the most pull requests and issues the
// summary route returns in total. A cockpit panel is a glance, not a list view.
const (
	summaryPRCap    = 20
	summaryIssueCap = 20
)

// summaryLookupParallelism bounds the concurrent repository, head-commit,
// check-run and review lookups, so a full panel costs a few round trips rather
// than sixty in a row.
const summaryLookupParallelism = 16

// summaryCandidate is one pull request still competing for a place in the
// capped, merged summary — either returned by a watched repository's own pull
// list, or found by search. Checks is looked up only after the merge settles,
// so a PR the cap drops never pays for one.
type summaryCandidate struct {
	repo        string
	pr          githubapp.PullRequest
	involvement []string
}

// summary answers GET /api/github/summary: the cockpit panel's data in one
// request, per spec §4.2.
//
// Everything the authenticated user is involved in comes from searches (open
// pull requests they authored, were assigned, mentioned in, commented on or
// were asked to review, and the same for issues), minus whatever github.exclude
// covers. Each watched repository (github.repos) additionally contributes its
// own open pull requests, up to summaryPRLimit. The pull requests are deduped by
// repo#number (a repository's own answer wins over a search hit, since it
// carries the head SHA a checks lookup needs), sorted by updatedAt descending,
// and capped at summaryPRCap before any check-run lookup runs.
//
// A failed search fails the summary: it is the main source, so an empty answer
// after a failure would be drawn as "nothing open".
func (h *Handler) summary(w http.ResponseWriter, r *http.Request) error {
	if err := h.ready(); err != nil {
		return err
	}
	ctx := r.Context()
	if r.URL.Query().Get("refresh") == "1" {
		ctx = githubapp.WithFreshSearch(ctx)
	}
	watched := h.client.Watched()

	// One capability check for the whole summary, against "" — the request
	// names no single repository. A grant narrowed by pattern to one
	// repository therefore does NOT open the summary; that is deliberate, and
	// the same rule obsidian_search documents: "" is not the wildcard, an
	// empty or "*" grant pattern is.
	if err := h.allow(r, githubapp.CapabilityRead, ""); err != nil {
		return err
	}

	// The sources do not depend on each other, so they are asked at once.
	var involvedPRs, issues []githubapp.InvolvedItem
	watchedPRs := make([][]githubapp.PullRequest, len(watched))
	watchedErrs := make([]error, len(watched))
	var searches, sources errgroup.Group
	sources.SetLimit(summaryLookupParallelism)
	searches.Go(func() (err error) {
		involvedPRs, err = h.client.InvolvedPullRequests(ctx)
		return err
	})
	searches.Go(func() (err error) {
		issues, err = h.client.InvolvedIssues(ctx)
		return err
	})
	for i, name := range watched {
		sources.Go(func() error {
			watchedPRs[i], watchedErrs[i] = h.client.OpenPullRequests(ctx, name, summaryPRLimit)
			return nil
		})
	}
	_ = sources.Wait()
	if err := searches.Wait(); err != nil {
		return githubStatusError(err)
	}

	var merged []summaryCandidate
	seen := make(map[string]bool)
	repoErrors := make(map[string]string, len(watched))
	for i, name := range watched {
		if err := watchedErrs[i]; err != nil {
			// A per-repository failure is embedded as text, not surfaced as
			// an HTTP status: the summary as a whole still answers 200 so the
			// other repositories are not blanked by one that failed.
			repoErrors[name] = err.Error()
			continue
		}
		for _, p := range watchedPRs[i] {
			seen[itemKey(name, p.Number)] = true
			merged = append(merged, summaryCandidate{repo: name, pr: p})
		}
	}

	involvement := make(map[string][]string, len(involvedPRs))
	for _, ip := range involvedPRs {
		involvement[itemKey(ip.Repo, ip.Number)] = ip.Involvement
		if key := itemKey(ip.Repo, ip.Number); !seen[key] {
			seen[key] = true
			merged = append(merged, summaryCandidate{repo: ip.Repo, pr: githubapp.PullRequest{
				Number: ip.Number, Title: ip.Title, Author: ip.Author, URL: ip.URL, Draft: ip.Draft, UpdatedAt: ip.UpdatedAt, CreatedAt: ip.CreatedAt,
			}})
		}
	}
	for i := range merged {
		merged[i].involvement = involvement[itemKey(merged[i].repo, merged[i].pr.Number)]
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].pr.UpdatedAt.After(merged[j].pr.UpdatedAt) })
	if len(merged) > summaryPRCap {
		merged = merged[:summaryPRCap]
	}

	if len(issues) > summaryIssueCap {
		issues = issues[:summaryIssueCap]
	}

	checks := make([]checksView, len(merged))
	reviews := make([]*string, len(merged))
	var lookups errgroup.Group
	lookups.SetLimit(summaryLookupParallelism)
	for i, m := range merged {
		lookups.Go(func() error {
			checks[i] = h.checksFor(ctx, m)
			return nil
		})
		lookups.Go(func() error {
			reviews[i] = h.reviewStateFor(ctx, m)
			return nil
		})
	}
	_ = lookups.Wait()

	groups := make(map[string]*repoSummary)
	var order []string
	group := func(name string) *repoSummary {
		g, ok := groups[name]
		if !ok {
			g = &repoSummary{Repo: name, PullRequests: []pullRequestView{}, Issues: []issueView{}, Error: repoErrors[name]}
			groups[name] = g
			order = append(order, name)
		}
		return g
	}
	for _, name := range watched {
		group(name)
	}
	for i, m := range merged {
		g := group(m.repo)
		g.PullRequests = append(g.PullRequests, pullRequestView{
			Number: m.pr.Number, Title: m.pr.Title, Author: m.pr.Author,
			URL: m.pr.URL, Draft: m.pr.Draft, UpdatedAt: m.pr.UpdatedAt, CreatedAt: m.pr.CreatedAt,
			Checks: checks[i], Involvement: nonNil(m.involvement), ReviewState: reviews[i],
		})
	}
	for _, it := range issues {
		g := group(it.Repo)
		g.Issues = append(g.Issues, issueView{Number: it.Number, Title: it.Title, Author: it.Author, URL: it.URL, UpdatedAt: it.UpdatedAt, CreatedAt: it.CreatedAt, Involvement: nonNil(it.Involvement)})
	}

	out := summaryResponse{Repos: make([]repoSummary, 0, len(order))}
	for _, name := range order {
		out.Repos = append(out.Repos, *groups[name])
	}
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

// nonNil keeps an empty involvement a JSON [] rather than null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// reviewStateFor looks up one pull request's review state. Nil for a draft
// (nobody is asked yet) and when the lookup fails: like checksFor, it must not
// drop a pull request the loop already has.
func (h *Handler) reviewStateFor(ctx context.Context, m summaryCandidate) *string {
	if m.pr.Draft {
		return nil
	}
	state, err := h.client.ReviewState(ctx, m.repo, m.pr.Number)
	if err != nil {
		return nil
	}
	return &state
}

func itemKey(repo string, number int) string {
	return strings.ToLower(repo) + "#" + strconv.Itoa(number)
}

// checksFor looks up one pull request's check runs, resolving its head commit
// first when it came from search and carries none. A failed lookup falls back to
// noChecksView rather than propagating the error: the pull request this loop
// already has must not be dropped by a lookup that merely enriches it.
func (h *Handler) checksFor(ctx context.Context, m summaryCandidate) checksView {
	view := noChecksView(m.pr.URL)
	sha := m.pr.HeadSHA
	if sha == "" {
		var err error
		if sha, err = h.client.HeadSHA(ctx, m.repo, m.pr.Number); err != nil {
			return view
		}
	}
	summary, err := h.client.Checks(ctx, m.repo, sha)
	if err != nil {
		return view
	}
	return checksView{
		State: string(summary.State), Passed: summary.Passed,
		Failed: summary.Failed, Total: summary.Total, URL: m.pr.URL + "/checks",
	}
}

type searchHitView struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// search answers GET /api/github/search?q=.
func (h *Handler) search(w http.ResponseWriter, r *http.Request) error {
	if err := h.ready(); err != nil {
		return err
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		return apierr.NewAppError(http.StatusBadRequest, "q is required")
	}
	if err := h.allow(r, githubapp.CapabilitySearch, ""); err != nil {
		return err
	}
	hits, err := h.client.SearchIssues(r.Context(), githubapp.BoundQuery(query))
	if err != nil {
		return githubStatusError(err)
	}
	out := make([]searchHitView, 0, len(hits))
	for _, hit := range hits {
		out = append(out, searchHitView{Repo: hit.Repo, Number: hit.Number, Title: hit.Title, URL: hit.URL})
	}
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

type repoActionRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Body   string `json:"body"`
	Method string `json:"method"`
}

func decodeAction(r *http.Request) (repoActionRequest, error) {
	var req repoActionRequest
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&req); err != nil {
		return req, apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	req.Repo = strings.TrimSpace(req.Repo)
	if req.Repo == "" {
		return req, apierr.NewAppError(http.StatusBadRequest, "repo is required")
	}
	if req.Number <= 0 {
		return req, apierr.NewAppError(http.StatusBadRequest, "number must be a positive issue or pull-request number")
	}
	return req, nil
}

// comment answers POST /api/github/comment.
func (h *Handler) comment(w http.ResponseWriter, r *http.Request) error {
	if err := h.ready(); err != nil {
		return err
	}
	req, err := decodeAction(r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.Body) == "" {
		return apierr.NewAppError(http.StatusBadRequest, "body is required")
	}
	if err := h.allow(r, githubapp.CapabilityComment, req.Repo); err != nil {
		return err
	}
	url, err := h.client.Comment(r.Context(), req.Repo, req.Number, req.Body)
	if err != nil {
		return githubStatusError(err)
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]string{"url": url})
	return nil
}

// merge answers POST /api/github/merge.
//
// Registered exactly like the other three. Its capability class does the
// work: github.merge is class "spend", so with no grant capability.Decide
// returns deny — not ask — and no human is ever prompted into a merge.
func (h *Handler) merge(w http.ResponseWriter, r *http.Request) error {
	if err := h.ready(); err != nil {
		return err
	}
	req, err := decodeAction(r)
	if err != nil {
		return err
	}
	if err := h.allow(r, githubapp.CapabilityMerge, req.Repo); err != nil {
		return err
	}
	sha, err := h.client.MergePullRequest(r.Context(), req.Repo, req.Number, req.Method)
	if err != nil {
		return githubStatusError(err)
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]string{"sha": sha})
	return nil
}
