# GitHub integration

Point the dashboard at GitHub from **Settings → Integrations → GitHub**: a personal access token (or the
GitHub CLI's, below) and, optionally, repositories to exclude and a base URL (defaults
to `https://api.github.com`; override it for GitHub Enterprise). That is all: with a token and
nothing else, Kontor tracks **every repository the token can see that you are involved in**. All
settings apply only after a server restart, except **Exclude repositories**, which applies on the next request.

**Exclude what you do not want.** **Exclude repositories** (`github.exclude`) takes comma-separated
`owner/name` entries and `owner/*` for everything an owner or organisation holds, matched
case-insensitively: `noisy-org/*, lx-wnk/archive`. An excluded repository never appears in the tile
or in search results, and a comment or merge on it is refused before any capability is consulted. A
malformed entry fails the client rather than being skipped, since a skipped exclusion would track
what you asked not to see; the reason is in the server log.

**Upgrading from `github.repos`.** That setting used to be the allow-list of every repository
Kontor could see. It now means "also list the open pull requests of these", even ones you are not
involved in, so an install that set it keeps exactly what it saw (plus issues and the rest of what
you are involved in). The field in **Settings → Integrations → GitHub** (*Also list pull requests of*) is shown
only while it holds a value; clear it to drop the extra repositories. A token is no longer one half
of a required pair: `github.repos` without a token is the same as GitHub not being configured.

**Or no token at all.** Set **Token source** to *From the GitHub CLI* (`github.tokenSource =
gh-cli`) and the dashboard reads the token from `gh auth token` at each start instead of holding
one. The token field disappears and nothing is stored: the credential stays in the GitHub CLI's own
store. A `gh` that is missing or logged out leaves GitHub off, with the reason in the server log,
rather than booting into GitHub calls that all answer 401. This narrows what is *stored*, not what
an agent on this machine can *reach* — an agent with Bash runs as the same OS user and can invoke
`gh` itself either way.

Once configured, the **GitHub** page (Monitor › GitHub), the Zentrale's GitHub card and the Ops board's GitHub
tile read open pull requests and issues from `GET /api/github/summary`. The page lists every item with a CI pill
and a review pill, and five filter chips: Review requested, Your pull requests, Assigned issues, Mentioned and
All. A **Sort** select orders items by last update or creation date, ascending or descending (default: most
recently updated first). A **Group by repository** toggle collects items under repository headings; both choices
persist in the browser. A row's menu excludes its repository (it writes `github.exclude`, with Undo). The sidebar counts the items
updated since you last opened the page (kept in the browser as `github-seen-at`). The server keeps each
search's hits for 60 seconds, so opening the page and the sidebar count cost one round of searches; **Refresh**
asks again with `?refresh=1`. The exclude list still applies to every request at once. Searches find what you are involved in (`involves:@me`, plus one per reason: `review-requested:@me`
for pull requests, `author:@me`, `assignee:@me` and `mentions:@me`), and each item carries its reasons as
`involvement` (`review_requested`, `author`, `assignee`, `mentioned`); a pull request also carries
`reviewState` (`approved`, `changes_requested`, `review_required`, or `null` for a draft). All minus the excluded
repositories; each repository in `github.repos` adds its own open pull requests. Pull requests are
deduped, sorted by most recently updated and capped at 20, issues likewise; each pull request's check
state is looked up after the cap, resolving the head commit first for ones the search found. Each
search returns at most the 30 most recently updated hits, so a history dominated by excluded
repositories can leave fewer than the cap. A failed search fails the summary instead of drawing an
empty tile. The response is `{"repos": [{"repo", "pullRequests", "issues", "error?"}]}`.
`GET /api/github/search` reads what you are involved in too, unless the query names its own
`repo:`, `org:`, `user:`, `owner:` or `involves:`; hits in excluded repositories are dropped.
`POST /api/github/comment` and `POST /api/github/merge` act on any repository that is not excluded.
Each route, and its matching `github_*` MCP tool, is gated by one of four capabilities. A fresh
install denies all four by default:

```bash
kontor grants add github.read --pattern '*' --scope global --mode allow
kontor grants add github.search --pattern '*' --scope global --mode allow
```

`github.comment` and `github.merge` are deliberately not on that list. Posting a comment is public
and irreversible the moment it lands, so it is not something an initial setup script should hand out
sight-unseen — grant it explicitly, the same way, once you actually want an agent to comment.
`github.merge` is class `spend`, so with no grant it is denied outright rather than surfaced as a
prompt, regardless of whether you ever add one to that list — see
[Security](security.md#githubs-token-and-repository-boundary) for why. See
[MCP endpoint](mcp.md#scopes) for the `github:read`/`github:write`/`github:merge` scopes.

**GitHub Enterprise on a LAN address is not reachable today.** The client dials through the same
SSRF guard the rest of the server uses (`validation.SafeDialContext`), which refuses loopback,
private, link-local, and CGNAT addresses at connection time — so a GHE host on `10.x`/`192.168.x`
fails to dial, with no clearer error than a failed connection. Widening the shared guard for one
application was rejected the same way it was for Obsidian's own TLS trust model; the fix, if this is
ever needed, is a narrow per-client dial policy, not a change to `validation.IsBlockedIP`.
