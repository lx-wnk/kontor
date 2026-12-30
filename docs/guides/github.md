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
Each route, and its matching `github_*` MCP tool, is gated by one of four capabilities. On a fresh
install `github.read`, `github.search` and `github.comment` ask you in the dashboard on every use, and are
refused if nobody there can answer; `github.merge` is denied. To stop the questions for reading:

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

## Look at a task's work and send it back

The **Changes** tab of a task shows every file it changed since its branch began, uncommitted files included. Select a
line number to comment on that line. Comments stay in your browser until you send them.

**Request changes** sends a finished or stopped task back to its agent with your message and comments (up to 50). The
agent goes on in the same branch, first taking over what was pushed to the pull request since. This needs no pairing.

If the task has a pull request, the dialog shows its state and checks, read with your `gh` login. When checks failed,
*Send failing checks to the agent* adds their output to the request; see
[Security](security.md#landing-a-tasks-work) for what that text can do.

## Merge, publish or discard a finished task

A finished task keeps its branch, and its worktree if work in it is not on `origin`. What happens to it is your
decision, from a [paired browser](security.md#who-may-answer-a-permission-prompt). None of this needs a token or a
grant from above: git and the `gh` CLI run as you.

**Merge** creates a merge commit in the project folder and never pushes. The folder has to have the target branch
checked out, without changes to tracked files and without a merge or rebase in progress; Kontor never switches
branches there. Changes inside a submodule don't matter, a moved submodule does. Kontor refuses before it touches the
folder if:

- the merge would conflict (with git before 2.38, Kontor starts the merge and undoes it instead);
- a file that git does not track is where the merge would put one. That includes ignored files such as `.env`, and
  files in an ignored clone; plain `git merge` overwrites both without a word;
- the merge changes a file whose changes you told git to overlook (`git update-index --assume-unchanged` or
  `--skip-worktree`).

Your hooks and commit signing run, for at most 10 minutes. If one fails, Kontor undoes the merge and compares the
folder with its state before. It leaves the merge open if you staged something there or edited a merged file in the
meantime, because undoing would take that away too; it then names the files and the commands. If you switched the
folder to another branch during the merge, the work counts as merged only when the target has it.

After a merge the worktree goes, and so does the branch if Kontor created it. A worktree that still holds files git
does not track, such as `node_modules`, stays together with its branch.

**Open pull request** pushes the branch to `origin`, without tags and never by force, and opens a pull request with
`gh`, or updates the one that is open. A new one is ready for review if the agent's self-review passed and nothing was
implemented after it, otherwise a draft. It works with `git.allowPush` off, because that setting, like the project's own
choice, governs what agents and the pipeline do unasked. The default branch of `origin` is never pushed this way. If
your clone does not know which one that is, Kontor asks `origin`, and pushes nothing without an answer. Nothing is
pushed either while the branch points to a commit of a checked-out submodule that is on no remote. If only `gh` fails,
the branch stays pushed and you can try again after, for example, `gh auth login`.

Kontor may not know the target of a branch that existed before the task. For a pull request, let git ask `origin` for
its default branch; for a merge, name the target yourself. Run it in the project folder:

```bash
git fetch origin && git remote set-head origin --auto                  # pull request
git config branch.feat/my-task.gh-merge-base main                      # merge
```

Merge and pull request refuse a worktree with uncommitted files. Ignored files (`.env`, build output) go with the worktree.

**Discard** saves a recovery copy first, with the commits and every uncommitted and untracked file as it is on disk,
and removes nothing if that fails. Not in the copy are ignored files, and a staged version that differs from the file
on disk. A branch that existed before the task stays, with the agent's commits; a pushed branch and its pull request
stay on GitHub. Commits that another task or you made on the task's branch go with it and are in the
copy. A worktree that contains another git repository, submodules included, is refused, because git would
save only a pointer to it.

To get discarded work back, run this in the project folder (the task shows the command with its own values):

```bash
git branch feat/my-task refs/kontor/discarded/my-task-1767225600
```

Files that were uncommitted come back in one extra commit on top. Recovery copies stay until you delete them; `git gc`
keeps them, and `git push` does not send them (`git push --mirror` does):

```bash
git for-each-ref refs/kontor/discarded                                 # list
git update-ref -d refs/kontor/discarded/my-task-1767225600             # delete one
```

### Kontor follows the pull request

Every five minutes Kontor looks at the open pull requests of finished tasks. A task goes back to its agent when

- checks fail, once all of them have ended or an hour after the last failure. A cancelled check does not count;
- someone writes a comment or a review there. Only the owner, members and collaborators of the repository count, no bots
  and nobody else, because what they write becomes the agent's instructions. An approval counts only if it has comments
  on lines.

The agent gets the end of the failed logs and the comments, works in the same branch, and the result goes through
self-review and is pushed to the same pull request. Kontor writes nothing on GitHub and resolves no threads. Each round
uses tokens like any other run.

This happens only where the pipeline may push: with `git.allowPush` on or *Open automatically* chosen for the
project, or with `metadata.allowGitPush=true` on the task. A project set to *Only when I click* is left alone.
It covers pull requests opened or updated by Kontor from 0.4.0 on. To switch it off, turn off **Follow pull requests of
finished tasks** (`git.followPullRequests`) under Settings › Advanced › Raw keys.

Kontor stops and lists the task under *Needs you* when the checks still fail on a commit the agent has already worked on,
after five rounds, when the agent cannot go on in the branch, or when it could not read the pull request for an hour.
**Request changes** starts the count anew. Once the pull request is merged or closed, Kontor no longer looks at it.

### Kontor merges an approved pull request

Kontor can merge a task's pull request on GitHub once its checks are green, so you need not come back for it. This is
off, for every project. An admin turns it on under Settings › Agents › Projects › *Merge pull requests on GitHub*, by
choosing how: squash, merge commit or rebase. Turn it on only where you may decide about merges.

Nothing is merged without you. The finished task then offers **Approve merge**, which needs a login or a
[paired browser](security.md#landing-a-tasks-work). You can approve while the checks still run. The approval covers the
commit and the target branch you saw, and only if your branch here ends at the same commit. **Withdraw** takes it back.

Kontor looks once a minute and merges with your `gh` login when

- every check has passed or was skipped, at least one exists, and the last one ended at least a minute ago;
- GitHub itself calls the pull request ready. A missing review or another rule of the repository makes Kontor wait, even
  if your account could pass over it.

Kontor stops, lists the task under *Needs you* and wants a new approval when the pull request has another commit or
target, a check fails or is cancelled, somebody of the repository writes a comment or review (an approval without comments does
not count), the branch conflicts or is behind, the task goes back to its agent, or GitHub refuses. With more than 100
checks, merge on GitHub.

The merge is in the task's audit log as `merge_pull_request`. Kontor deletes no branch and does not update your
project folder; run `git pull` there. If the task has a ticket, [its report](configuration.md#reporting-back-to-tickets)
follows within minutes.

### If the worktree stayed

Kontor says so when it could not remove the worktree after a merge or discard, and offers neither action again. Remove
it with **Remove** under *Worktree* in the task's Overview, or with git in the project folder:

```bash
git worktree unlock ~/kontor-worktrees/my-task                         # only if it is locked
git worktree remove --force ~/kontor-worktrees/my-task                 # deletes all files in it
git branch -D feat/my-task                                             # its commits are merged or in the recovery copy
```

**Remove** does not unlock a worktree and does not delete the branch.
