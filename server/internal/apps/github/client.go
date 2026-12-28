package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"github.com/lx-wnk/kontor/server/internal/validation"
)

// ErrRepoNotTracked is returned for a repository github.exclude lists, or a
// name that is not an owner/name pair. It is a sentinel so the HTTP handler and
// the MCP tools can answer 403/refuse without string-matching, and so a test can
// prove the refusal happened before any request was made.
var ErrRepoNotTracked = errors.New("github: repository is not tracked")

// StatusError is a non-2xx response from the GitHub API. It carries the code
// so a caller can distinguish absence from refusal — an HTTP route and an MCP
// tool have to answer those two differently, and a caller that has to parse a
// message to tell them apart will get it wrong.
//
// Message is GitHub's own response body text (or, absent one, resp.Status).
// It can never carry the request's token: it originates from the server's
// response, not from anything this client sent, and is size-limited before
// decoding (see do()).
type StatusError struct {
	StatusCode int
	Method     string
	Path       string
	Message    string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("github: %s %s: unexpected status %d: %s", e.Method, e.Path, e.StatusCode, e.Message)
}

// ParseRepos splits a comma-separated github.repos setting (the repositories
// to always list) into owner/name pairs, refusing anything that is not exactly
// one owner and one name. An empty string parses to an empty list. An entry
// repeating an earlier one in another case is dropped, keeping the first
// spelling, because GitHub names are case-insensitive.
func ParseRepos(raw string) ([]string, error) { return parseList("github.repos", raw, false) }

// ParseExclude splits a comma-separated github.exclude setting into entries
// that are an owner/name pair or owner/* for everything an owner holds. Like
// ParseRepos it refuses a malformed entry rather than skipping it: a skipped
// exclusion would track a repository the user asked not to see.
func ParseExclude(raw string) ([]string, error) { return parseList("github.exclude", raw, true) }

func parseList(setting, raw string, ownerWildcard bool) ([]string, error) {
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		owner, name, ok := strings.Cut(entry, "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return nil, fmt.Errorf("%s: %q is not an owner/name pair", setting, entry)
		}
		wildcard := ownerWildcard && name == "*"
		if !validSegment(owner) || (!wildcard && !validSegment(name)) {
			return nil, fmt.Errorf("%s: %q contains characters that are not valid in a repository path", setting, entry)
		}
		if key := strings.ToLower(entry); !seen[key] {
			seen[key] = true
			out = append(out, entry)
		}
	}
	return out, nil
}

// validSegment is the shape of one owner or name segment of a repository
// name. Deliberately stricter than GitHub's own rules: it keeps a request path
// and an exclude entry unambiguous, so a value that could be read two ways is
// refused rather than normalised.
//
// "." and ".." are refused outright even though '.' is otherwise an allowed
// character (real repository names such as "my.repo" contain one) — a
// segment that is ENTIRELY dots is never a legitimate owner or name, and
// allowing it would accept a path-traversal-shaped entry such as "owner/.."
// unchanged instead of refusing it (D4: a name must be unambiguous, not
// normalised).
func validSegment(s string) bool {
	if s == "" || strings.Trim(s, ".") == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// Config configures a GitHub Client. Token is required; BaseURL defaults to
// the public API when empty.
type Config struct {
	Token   string
	BaseURL string
	// Watch lists repositories whose open pull requests are always listed, even
	// ones the user is not involved in (github.repos).
	Watch []string
	// Exclude lists what is never tracked: owner/name or owner/* entries
	// (github.exclude).
	Exclude []string
	// ExcludeFunc, when set, replaces Exclude and is read on every check, so
	// a changed github.exclude setting applies to the next request.
	ExcludeFunc func() []string
	// AllowLoopback disables validation.SafeDialContext for this client. It
	// exists for httptest servers, which listen on loopback — the address the
	// guard refuses by design. Production wiring (serverapp.buildGitHubClient)
	// never sets it.
	AllowLoopback bool
}

// Client talks to one GitHub API host on behalf of the configured token.
//
// It tracks every repository the token can see except the excluded ones, and
// nothing more. Capability checks belong to the callers (the HTTP handler and
// the MCP tools), which run them BEFORE calling in: a caller reaching this
// client directly bypasses the capability gate, exactly as apps/obsidian's
// Client does, and that is a stated property rather than an oversight.
type Client struct {
	http     *http.Client
	baseURL  *url.URL
	token    string
	watched  map[string]string // lower-cased owner/name -> configured spelling
	order    []string
	excluded map[string]bool // lower-cased owner/name or owner/*
	// excludeFn, when non-nil, is the live source of the exclude list.
	excludeFn func() []string

	cacheMu sync.Mutex
	cache   map[string]cachedHits
	flight  singleflight.Group
}

// NewClient validates cfg and builds a Client.
//
// The transport dials through validation.SafeDialContext, which re-resolves
// the host at connection time and refuses loopback, private, link-local and
// CGNAT addresses — the DNS-rebinding guard api/remotes already uses. The
// consequence is that a GitHub Enterprise host on a LAN address (10.x,
// 192.168.x) cannot be reached, and NewClient will not tell you why until the
// first request fails to dial. This is not widened here — loosening the
// shared SSRF guard for one application is exactly the trade the Obsidian
// client refused, and it solved the mirror-image problem with a narrow
// per-client dial policy instead. The follow-up, if GHE-on-LAN is ever
// wanted, is that narrow policy, not a change to validation.IsBlockedIP.
func NewClient(cfg Config) (*Client, error) {
	if cfg.Token == "" {
		return nil, errors.New("github: Token is required")
	}
	raw := cfg.BaseURL
	if raw == "" {
		raw = "https://api.github.com"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("github: BaseURL %q is not an absolute URL", cfg.BaseURL)
	}
	transport := &http.Transport{}
	if cfg.AllowLoopback {
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	} else {
		transport.DialContext = validation.SafeDialContext
	}

	c := &Client{
		http:      &http.Client{Timeout: 20 * time.Second, Transport: transport},
		baseURL:   u,
		token:     cfg.Token,
		watched:   make(map[string]string, len(cfg.Watch)),
		excluded:  excludeSet(cfg.Exclude),
		excludeFn: cfg.ExcludeFunc,
		cache:     map[string]cachedHits{},
	}
	for _, r := range cfg.Watch {
		c.watched[strings.ToLower(r)] = r
		c.order = append(c.order, r)
	}
	return c, nil
}

func excludeSet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, e := range list {
		m[strings.ToLower(e)] = true
	}
	return m
}

// Watched returns the repositories to always list, in configured order, minus
// the excluded ones (exclusion wins over watching, and is read live).
func (c *Client) Watched() []string {
	out := make([]string, 0, len(c.order))
	for _, r := range c.order {
		if !c.isExcluded(r) {
			out = append(out, r)
		}
	}
	return out
}

// isExcluded reports whether github.exclude covers repo, an owner/name pair in
// any case: the repository itself or everything its owner holds.
func (c *Client) isExcluded(repo string) bool {
	repo = strings.ToLower(repo)
	owner, _, _ := strings.Cut(repo, "/")
	set := c.excluded
	if c.excludeFn != nil {
		set = excludeSet(c.excludeFn())
	}
	return set[repo] || set[owner+"/*"]
}

// display returns repo in the spelling github.repos gave it, else as GitHub
// reported it, so a pull request found by the watched list and by search groups
// under one name.
func (c *Client) display(repo string) string {
	if configured, ok := c.watched[strings.ToLower(repo)]; ok {
		return configured
	}
	return repo
}

// CanonicalRepo returns the one spelling of name that the capability gate and
// the client both act on, or an error wrapping ErrRepoNotTracked when name is
// not an owner/name pair or github.exclude covers it (spec D4: this check runs
// before the gate, and is what keeps a request path well-formed now that any
// repository, not only a listed one, can be named). GitHub treats names
// case-insensitively and grant patterns do not, so the spelling is fixed: the
// one in github.repos for a watched repository, lower case for any other.
func (c *Client) CanonicalRepo(name string) (string, error) {
	owner, repoName, ok := strings.Cut(name, "/")
	if !ok || !validSegment(owner) || !validSegment(repoName) {
		return "", fmt.Errorf("%w: %q is not an owner/name pair", ErrRepoNotTracked, name)
	}
	if c.isExcluded(name) {
		return "", fmt.Errorf("%w: %s is excluded by github.exclude", ErrRepoNotTracked, name)
	}
	if configured, ok := c.watched[strings.ToLower(name)]; ok {
		return configured, nil
	}
	return strings.ToLower(name), nil
}

func (c *Client) checkRepo(name string) error {
	_, err := c.CanonicalRepo(name)
	return err
}

// do issues one authenticated request and decodes a JSON answer into out.
//
// The error it builds carries the status and the API's own message, never the
// request headers: a 401 is the error a user is most likely to paste
// somewhere public, and the Authorization header is on that request.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	u := *c.baseURL
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	if query != nil {
		u.RawQuery = query.Encode()
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("github: encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return fmt.Errorf("github: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// err from http.Client wraps *url.Error, whose Error() prints the URL
		// but never a header, so the token cannot ride along here.
		return fmt.Errorf("github: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&apiErr)
		if apiErr.Message == "" {
			apiErr.Message = resp.Status
		}
		return &StatusError{StatusCode: resp.StatusCode, Method: method, Path: path, Message: apiErr.Message}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return fmt.Errorf("github: decode %s %s: %w", method, path, err)
	}
	return nil
}

// PullRequest is one open pull request as the cockpit panel shows it.
type PullRequest struct {
	Number    int
	Title     string
	Author    string
	URL       string
	Draft     bool
	UpdatedAt time.Time
	CreatedAt time.Time
	// HeadSHA is the pull request's head commit. It is not part of the
	// panel's own wire shape — it exists only so a caller can look up the
	// commit's check-run state with Checks.
	HeadSHA string
}

// OpenPullRequests lists the most recently updated open pull requests in
// repoName, newest first. The summary calls it only for the github.repos
// repositories: everything else comes from the involves search, whose rate limit
// is much lower but which is one request however many repositories it spans.
func (c *Client) OpenPullRequests(ctx context.Context, repoName string, limit int) ([]PullRequest, error) {
	if err := c.checkRepo(repoName); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 5
	}
	var raw []struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		HTMLURL   string    `json:"html_url"`
		Draft     bool      `json:"draft"`
		UpdatedAt time.Time `json:"updated_at"`
		CreatedAt time.Time `json:"created_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	q := url.Values{
		"state":     {"open"},
		"sort":      {"updated"},
		"direction": {"desc"},
		"per_page":  {strconv.Itoa(limit)},
	}
	if err := c.do(ctx, http.MethodGet, "/repos/"+repoName+"/pulls", q, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]PullRequest, 0, len(raw))
	for _, r := range raw {
		out = append(out, PullRequest{
			Number: r.Number, Title: r.Title, Author: r.User.Login,
			URL: r.HTMLURL, Draft: r.Draft, UpdatedAt: r.UpdatedAt, CreatedAt: r.CreatedAt,
			HeadSHA: r.Head.SHA,
		})
	}
	return out, nil
}

// InvolvedItem is one open pull request or issue the authenticated user is
// involved in, found by search rather than one repository's own list. It carries
// its own owner/repo because the search spans every repository GitHub will show
// this token.
type InvolvedItem struct {
	Repo      string
	Number    int
	Title     string
	Author    string
	URL       string
	Draft     bool
	UpdatedAt time.Time
	CreatedAt time.Time
	// Involvement lists why the item was found, in the fixed order of
	// involvementOrder: one entry per qualifier search that returned it. Empty
	// when only the broad involves: search did (a commenter).
	Involvement []string
}

// involvedPageSize is how many hits one search asks for. It is above the
// summary's caps so that hits dropped for being excluded do not starve them.
const involvedPageSize = "30"

// involvementOrder is the order an item's Involvement tags are reported in.
var involvementOrder = []string{"review_requested", "author", "assignee", "mentioned"}

// involvedSearch is one search and the involvement it proves ("" for the broad
// involves: search, which also finds commenters and so proves nothing narrower).
type involvedSearch struct{ query, tag string }

func involvedSearches(kind string) []involvedSearch {
	base := "is:" + kind + " is:open "
	out := []involvedSearch{{base + "involves:@me", ""}}
	if kind == "pr" {
		out = append(out, involvedSearch{base + "review-requested:@me", "review_requested"})
	}
	return append(out,
		involvedSearch{base + "author:@me", "author"},
		involvedSearch{base + "assignee:@me", "assignee"},
		involvedSearch{base + "mentions:@me", "mentioned"},
	)
}

// InvolvedPullRequests lists open pull requests the authenticated user is
// involved in or has been asked to review anywhere on GitHub, newest first. A
// pull request several searches found appears once, tagged with each.
func (c *Client) InvolvedPullRequests(ctx context.Context) ([]InvolvedItem, error) {
	return c.involved(ctx, involvedSearches("pr"))
}

// InvolvedIssues lists open issues the authenticated user is involved in
// anywhere on GitHub, newest first.
func (c *Client) InvolvedIssues(ctx context.Context) ([]InvolvedItem, error) {
	return c.involved(ctx, involvedSearches("issue"))
}

func (c *Client) involved(ctx context.Context, searches []involvedSearch) ([]InvolvedItem, error) {
	// All searches at once: one costs up to a second, and nothing depends on the
	// order they answer in, because the merge below reads them in list order.
	found := make([][]InvolvedItem, len(searches))
	var group errgroup.Group
	for i, s := range searches {
		group.Go(func() (err error) {
			found[i], err = c.searchOpen(ctx, s.query)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	var out []InvolvedItem
	index := map[string]int{}
	tags := map[string]map[string]bool{}
	for i, s := range searches {
		for _, it := range found[i] {
			key := strings.ToLower(it.Repo) + "#" + strconv.Itoa(it.Number)
			if _, seen := index[key]; !seen {
				index[key] = len(out)
				tags[key] = map[string]bool{}
				out = append(out, it)
			}
			if s.tag != "" {
				tags[key][s.tag] = true
			}
		}
	}
	for key, i := range index {
		for _, tag := range involvementOrder {
			if tags[key][tag] {
				out[i].Involvement = append(out[i].Involvement, tag)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// searchOpen runs one search and drops every hit github.exclude covers, so an
// excluded repository never reaches a caller whatever the query asked for.
func (c *Client) searchOpen(ctx context.Context, query string) ([]InvolvedItem, error) {
	hits, err := c.cachedSearch(ctx, query)
	if err != nil {
		return nil, err
	}
	// Exclusion and display spelling are applied after the cache, so a changed
	// github.exclude or github.repos applies to the very next call.
	out := make([]InvolvedItem, 0, len(hits))
	for _, h := range hits {
		if c.isExcluded(h.Repo) {
			continue
		}
		h.Repo = c.display(h.Repo)
		out = append(out, h)
	}
	return out, nil
}

// searchCacheTTL is how long one search's raw answer is reused. GitHub allows
// 30 search requests a minute and one summary costs nine.
const searchCacheTTL = 60 * time.Second

type freshKey struct{}

// WithFreshSearch makes the searches under ctx bypass the cache (an explicit
// refresh); their answers still replace the cached ones.
func WithFreshSearch(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshKey{}, true)
}

type cachedHits struct {
	hits []InvolvedItem
	at   time.Time
}

// cachedSearch returns one search's raw hits (excluded repositories included),
// reusing an answer younger than searchCacheTTL and sharing one in-flight
// request between concurrent callers. Failures are never cached.
func (c *Client) cachedSearch(ctx context.Context, query string) ([]InvolvedItem, error) {
	fresh, _ := ctx.Value(freshKey{}).(bool)
	if !fresh {
		c.cacheMu.Lock()
		e, ok := c.cache[query]
		c.cacheMu.Unlock()
		if ok && time.Since(e.at) < searchCacheTTL {
			return e.hits, nil
		}
	}
	v, err, _ := c.flight.Do(query, func() (any, error) {
		hits, err := c.rawSearch(ctx, query)
		if err != nil {
			return nil, err
		}
		c.cacheMu.Lock()
		c.cache[query] = cachedHits{hits: hits, at: time.Now()}
		c.cacheMu.Unlock()
		return hits, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]InvolvedItem), nil
}

func (c *Client) rawSearch(ctx context.Context, query string) ([]InvolvedItem, error) {
	var raw struct {
		Items []struct {
			Number        int       `json:"number"`
			Title         string    `json:"title"`
			HTMLURL       string    `json:"html_url"`
			RepositoryURL string    `json:"repository_url"`
			Draft         bool      `json:"draft"`
			UpdatedAt     time.Time `json:"updated_at"`
			CreatedAt     time.Time `json:"created_at"`
			User          struct {
				Login string `json:"login"`
			} `json:"user"`
		} `json:"items"`
	}
	q := url.Values{"q": {query}, "sort": {"updated"}, "order": {"desc"}, "per_page": {involvedPageSize}}
	if err := c.do(ctx, http.MethodGet, "/search/issues", q, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]InvolvedItem, 0, len(raw.Items))
	for _, item := range raw.Items {
		repo := repoFromAPIURL(item.RepositoryURL)
		if repo == "" {
			continue
		}
		out = append(out, InvolvedItem{
			Repo: repo, Number: item.Number, Title: item.Title, Author: item.User.Login,
			URL: item.HTMLURL, Draft: item.Draft, UpdatedAt: item.UpdatedAt, CreatedAt: item.CreatedAt,
		})
	}
	return out, nil
}

// HeadSHA returns the head commit of one pull request. A search hit carries
// none, and the check-run lookup needs it.
func (c *Client) HeadSHA(ctx context.Context, repoName string, number int) (string, error) {
	if err := c.checkRepo(repoName); err != nil {
		return "", err
	}
	var raw struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := c.do(ctx, http.MethodGet, "/repos/"+repoName+"/pulls/"+strconv.Itoa(number), nil, nil, &raw); err != nil {
		return "", err
	}
	return raw.Head.SHA, nil
}

// ReviewState collapses a pull request's reviews to one word: "changes_requested"
// when any reviewer's latest decisive review asks for changes, else "approved"
// when one approves, else "review_required". Comments do not decide anything,
// and a dismissed review withdraws the reviewer's earlier verdict.
func (c *Client) ReviewState(ctx context.Context, repoName string, number int) (string, error) {
	if err := c.checkRepo(repoName); err != nil {
		return "", err
	}
	var raw []struct {
		State string `json:"state"`
		User  struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	q := url.Values{"per_page": {"100"}}
	if err := c.do(ctx, http.MethodGet, "/repos/"+repoName+"/pulls/"+strconv.Itoa(number)+"/reviews", q, nil, &raw); err != nil {
		return "", err
	}
	latest := map[string]string{} // reviews arrive oldest first
	for _, r := range raw {
		switch r.State {
		case "APPROVED", "CHANGES_REQUESTED":
			latest[r.User.Login] = r.State
		case "DISMISSED":
			delete(latest, r.User.Login)
		}
	}
	state := "review_required"
	for _, v := range latest {
		if v == "CHANGES_REQUESTED" {
			return "changes_requested", nil
		}
		state = "approved"
	}
	return state, nil
}

// CheckState is the coarse state of a commit's check runs, collapsed from
// GitHub's per-run status/conclusion pairs into the states the cockpit panel
// draws.
type CheckState string

const (
	CheckStateSuccess CheckState = "success"
	CheckStateFailure CheckState = "failure"
	CheckStatePending CheckState = "pending"
	// CheckStateNone means either GitHub reports no check runs for the
	// commit, or the lookup itself failed — see Checks and handler.summary,
	// which never lets a check-run failure blank an otherwise-working PR.
	CheckStateNone CheckState = "none"
)

// CheckSummary is the aggregate check-run state of one commit.
type CheckSummary struct {
	State  CheckState
	Passed int
	Failed int
	Total  int
}

// Checks summarises the check runs GitHub has recorded against sha (normally
// a pull request's head commit). Total counts every run GitHub reports,
// including ones still queued or in progress; Passed and Failed count only
// completed runs, so Passed+Failed can be less than Total while checks are
// still running.
func (c *Client) Checks(ctx context.Context, repoName, sha string) (CheckSummary, error) {
	if err := c.checkRepo(repoName); err != nil {
		return CheckSummary{}, err
	}
	// Without this the request goes out as /commits//check-runs and spends rate
	// limit on an answer about no commit.
	if sha == "" {
		return CheckSummary{}, errors.New("github: check runs need a commit SHA")
	}
	var raw struct {
		TotalCount int `json:"total_count"`
		CheckRuns  []struct {
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	path := "/repos/" + repoName + "/commits/" + sha + "/check-runs"
	if err := c.do(ctx, http.MethodGet, path, url.Values{"per_page": {"100"}}, nil, &raw); err != nil {
		return CheckSummary{}, err
	}
	if raw.TotalCount == 0 {
		return CheckSummary{State: CheckStateNone}, nil
	}
	summary := CheckSummary{State: CheckStateSuccess, Total: raw.TotalCount}
	for _, run := range raw.CheckRuns {
		summary.Add(run.Status, run.Conclusion)
	}
	return summary, nil
}

// Add counts one check run into Passed, Failed and State and returns the state
// of that run. Total is the caller's: GitHub may know more runs than it returned.
func (s *CheckSummary) Add(status, conclusion string) CheckState {
	state := CheckStateSuccess
	switch {
	case status != "completed":
		state = CheckStatePending
	case conclusion == "success":
		s.Passed++
	case conclusion == "neutral" || conclusion == "skipped":
		// Neither a pass nor a failure: excluded from both counts but still
		// part of Total.
	default:
		s.Failed++
		state = CheckStateFailure
	}
	// One failure decides, then one pending run.
	if s.State != CheckStateFailure && (s.State != CheckStatePending || state == CheckStateFailure) {
		s.State = state
	}
	return state
}

// SearchHit is one issue or pull request matched by a search.
type SearchHit struct {
	Repo   string
	Number int
	Title  string
	URL    string
}

// SearchIssues runs one GitHub issue search.
//
// Unlike every other call here it names no single repository, so there is no
// target to check: the query decides what it reaches, and a hit in a repository
// github.exclude covers is dropped from the answer however it got into the
// result set. Bounding the query instead would mean trusting a list of GitHub's
// scope qualifiers to be complete, and `owner:` once proved it was not.
func (c *Client) SearchIssues(ctx context.Context, query string) ([]SearchHit, error) {
	var raw struct {
		Items []struct {
			Number        int    `json:"number"`
			Title         string `json:"title"`
			HTMLURL       string `json:"html_url"`
			RepositoryURL string `json:"repository_url"`
		} `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/search/issues", url.Values{"q": {query}, "per_page": {"20"}}, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]SearchHit, 0, len(raw.Items))
	for _, item := range raw.Items {
		repo := repoFromAPIURL(item.RepositoryURL)
		if repo == "" || c.isExcluded(repo) {
			continue
		}
		out = append(out, SearchHit{
			Repo:   c.display(repo),
			Number: item.Number,
			Title:  item.Title,
			URL:    item.HTMLURL,
		})
	}
	return out, nil
}

// repoFromAPIURL turns "https://api.github.com/repos/owner/name" into
// "owner/name". The search API reports the owning repository only as this
// URL, and owner/name is the string every other surface here speaks.
func repoFromAPIURL(raw string) string {
	_, after, ok := strings.Cut(raw, "/repos/")
	if !ok {
		return ""
	}
	return strings.Trim(after, "/")
}

// Comment posts one comment on an issue or pull request and returns its URL.
// GitHub's issue-comment endpoint serves pull requests too — a pull request is
// an issue with a branch — so there is one method here, not two.
func (c *Client) Comment(ctx context.Context, repoName string, number int, body string) (string, error) {
	if err := c.checkRepo(repoName); err != nil {
		return "", err
	}
	if strings.TrimSpace(body) == "" {
		return "", errors.New("github: comment body must not be empty")
	}
	var out struct {
		HTMLURL string `json:"html_url"`
	}
	path := "/repos/" + repoName + "/issues/" + strconv.Itoa(number) + "/comments"
	if err := c.do(ctx, http.MethodPost, path, nil, map[string]string{"body": body}, &out); err != nil {
		return "", err
	}
	return out.HTMLURL, nil
}

// MergeMethods are the merge strategies GitHub accepts.
var MergeMethods = []string{"merge", "squash", "rebase"}

// MergePullRequest merges a pull request and returns the resulting commit SHA.
func (c *Client) MergePullRequest(ctx context.Context, repoName string, number int, method string) (string, error) {
	if err := c.checkRepo(repoName); err != nil {
		return "", err
	}
	if method == "" {
		method = "squash"
	}
	valid := false
	for _, m := range MergeMethods {
		if m == method {
			valid = true
			break
		}
	}
	if !valid {
		return "", fmt.Errorf("github: unknown merge method %q (valid: %s)", method, strings.Join(MergeMethods, ", "))
	}
	var out struct {
		Merged bool   `json:"merged"`
		SHA    string `json:"sha"`
	}
	path := "/repos/" + repoName + "/pulls/" + strconv.Itoa(number) + "/merge"
	if err := c.do(ctx, http.MethodPut, path, nil, map[string]string{"merge_method": method}, &out); err != nil {
		return "", err
	}
	if !out.Merged {
		return "", fmt.Errorf("github: %s#%d was not merged", repoName, number)
	}
	return out.SHA, nil
}

// scopeQualifiers are the search qualifiers that name where to look. A query
// carrying one chose its own scope.
var scopeQualifiers = []string{"repo:", "org:", "user:", "owner:", "involves:"}

// BoundQuery keeps a search inside what the user tracks: a query that names no
// scope of its own gets involves:@me appended, because an unscoped search would
// otherwise read all of public GitHub through the user's token. Excluded
// repositories are dropped from the answer by SearchIssues, not here.
func BoundQuery(query string) string {
	for _, field := range strings.Fields(strings.ToLower(query)) {
		for _, qualifier := range scopeQualifiers {
			if strings.HasPrefix(field, qualifier) {
				return query
			}
		}
	}
	return query + " involves:@me"
}
