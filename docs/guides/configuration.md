# Configuration

Configuration comes from two places:

1. **Bootstrap configuration** — host, port, secrets, and filesystem paths the server needs before it can read its own database. These live in environment variables (or a JSON config file). A documented template lives in [`.env.dist`](../../.env.dist).
2. **Runtime settings** — operational config (auth mode, rate limits, scan intervals, plugin/provider enablement, …) stored in the database `app_setting` table. Edit these in the **Settings UI** or with the `kontor settings` CLI. They are **no longer read from the environment** — a still-set env var for a moved key is ignored and logs a warning on boot.

```bash
cp .env.dist .env
```

Every value in the template is commented out, so the copy changes nothing until you
uncomment a line. A leading `~` in a path setting means your home directory.

A `.env` file in the working directory is loaded automatically at startup for
`task dev` and `./bin/kontor serve`, and by the `settings`, `grants`, `plugins` and
`module` commands — no manual sourcing needed. An explicit
shell `export` always wins over a value in `.env`. The file is read from the current
working directory (the repository root in the standard layout); run the binary from
there, or export the variables, if you keep `.env` elsewhere. Only the bootstrap
variables below are read from `.env`/env; runtime settings live in the database.

## Bootstrap configuration (env / flags)

These environment variables configure the core server. They cannot be set through the Settings UI because they are needed before (or independently of) the database.

> **Renamed from `DASHBOARD_*`.** Every variable in this and the next table except `KONTOR_SECRET_KEY` is also read under its
> old `DASHBOARD_` name; when both are set the `KONTOR_` one wins, and the server
> warns once at boot when it found only old ones. The same applies to the files:
> a new installation writes `~/.claude/kontor-tasks.db` and `kontor-secret.key`,
> while an installation that already has `dashboard-tasks.db` keeps using it. The
> encryption key is the exception — it is copied to the new name on first boot and
> the old file is kept as a backup, because a key that cannot be found is replaced
> rather than reported, and every stored plugin secret would become unreadable.
> `DASHBOARD_SECRET_KEY` is no longer read: if it is set and `KONTOR_SECRET_KEY` is
> not, the server and the settings CLI refuse to start until you rename it.

| Variable | Default | Description |
|---|---|---|
| `KONTOR_HOST` | `127.0.0.1` | Bind address. A non-loopback address fails to boot unless `KONTOR_REMOTES_ENABLED=true` |
| `KONTOR_PORT` | `13120` | HTTP server port |
| `KONTOR_JWT_SECRET` | auto-generated (ephemeral) | Secret for signing JWT session tokens (min 32 chars). Set a stable value to survive restarts |
| `KONTOR_DB_PATH` | `~/.claude/kontor-tasks.db` | SQLite path for the task pipeline and the settings store |
| `KONTOR_PLUGIN_DIR` | — | Directory of auth/route-extension plugins to load. Empty disables plugin loading. Which discovered plugins are active is stored in the database, see [Plugin lifecycle](#plugin-lifecycle) |
| `KONTOR_PROVIDER_DIR` | — | Optional directory of user provider descriptors merged over the built-ins |
| `KONTOR_WORKTREE_ROOT` | `~/kontor-worktrees` | Per-task git worktree root. An existing `~/dashboard-worktrees` stays in use |
| `KONTOR_HOOKS_SECRET` | auto-generated & persisted | Shared bearer token for `/api/hooks/*`. Persisted to `~/.claude/kontor-hooks-secret` if unset; an existing `dashboard-hooks-secret` stays in use |
| `KONTOR_SECRET_KEY` | auto-generated & persisted | Master key (64 hex chars / 32 bytes) that encrypts plugin **secret** settings and claude.ai routine tokens at rest (AES-256-GCM). If unset, a key is generated and persisted to `~/.claude/kontor-secret.key` (mode `0600`). Set a stable value to share encrypted secrets across machines. **Losing it makes stored plugin secrets and routine tokens unreadable — you must re-enter them** |
| `KONTOR_MCP_TOKEN` | — | Bearer token for dashboard MCP access |
| `KONTOR_AUTH_PLUGIN_SECRET` | — | Shared secret between the core server and an auth plugin (`POST /api/auth/session`). Required when using an auth plugin. Min 32 chars |
| `KONTOR_REMOTES_ENABLED` | `false` | Opt-in to binding on a non-loopback address. The dashboard reads sensitive Claude session data — only enable behind a VPN or SSH tunnel |
| `KONTOR_RESTART_MODE` | `reexec` | How `POST /api/admin/restart` relaunches the server: `reexec` replaces the process image in-place (no supervisor needed); `exit` exits 0 so an external supervisor (systemd/launchd) restarts it |

**Flag:** `--config <path>` — load a JSON config file whose keys mirror the variables above (without the `KONTOR_` prefix, lowercased). Precedence: defaults → JSON file → environment variables.

### Other env vars (not migrated)

A few operational env vars are read directly by their subsystems and are **not** part of the runtime settings store:

| Variable | Default | Description |
|---|---|---|
| `KONTOR_CLAUDE_CONFIG_DIRS` | — | Comma-separated extra Claude config dirs to scan for sessions, e.g. `~/.claude-personal,~/.claude-work` |
| `KONTOR_INJECT_TOKEN_ROTATE_MS` | `300000` | Discovery bearer-token rotation interval (ms); `<= 0` disables. Previous token honored one extra interval (grace). Read by the `channel`/`live`/`pty-host` child processes (which have no DB access), so it stays a child-process env var rather than a runtime setting |
| `KONTOR_ANTHROPIC_SPAWNER_CMD` | — | Absolute path of the `anthropic-spawner` binary when it is not on `PATH`, see [`anthropic` adapter](#anthropic-adapter) |
| `KONTOR_SPAWN_COMMAND` | — | Deprecated. While set, each start imports it as the spawner *Custom (imported)* unless that spawner exists, so remove the variable after the import. Create a spawner with adapter `custom` instead |

### Injected automatically (do not set by hand)

The orchestrator injects these into spawned stage agents, still under their old prefix:

| Variable | Description |
|---|---|
| `DASHBOARD_MCP_URL` | Dashboard MCP URL injected into stage agents |
| `DASHBOARD_MCP_TOKEN` | Bearer token for that URL |
| `DASHBOARD_STAGE_RUN_ID` | Stage-run ID injected into stage agents |
| `DASHBOARD_TASK_ID` | Task ID injected into stage agents |

## Runtime settings (Settings UI or `kontor settings` CLI)

These keys live in the database `app_setting` table — the single source of truth is `server/internal/settings/registry.go`. Edit them in the **Settings** UI (the generic **Server** panel, plus the **Plugins** and **Providers** panels) or with the `kontor settings` CLI.

> The environment variables that used to set some of these (`DASHBOARD_AUTH`, `DASHBOARD_ALLOW_GIT_PUSH`, …) are **no longer read** under either prefix. If one is still set, it is ignored and the server logs a warning on boot.

**Apply** is when a change made in the Settings UI takes effect: `live` applies without a restart; `restart` requires a server restart.

| Key | Type | Default | Apply |
|---|---|---|---|
| `auth.mode` | enum (`none`, `plugin`) | `none` | restart |
| `git.allowPush` | bool | `false` | restart |
| `git.followPullRequests` | bool | `true` | live |
| `git.allowPull` | bool | `false` | restart |
| `worktree.force` | bool | `true` | restart |
| `sse.intervalMs` | int | `3000` | restart |
| `shutdown.timeoutSeconds` | int | `10` | restart |
| `hooks.debounceMs` | int | `100` | restart |
| `hooks.eventsPerSession` | int | `50` | restart |
| `spawn.rateLimit` | int | `5` | restart |
| `spawn.allowedCommands` | string list (comma) | — | restart |
| `spawn.rateWindowMs` | int | `60000` | restart |
| `inject.rateLimit` | int | `30` | restart |
| `inject.rateWindowMs` | int | `60000` | restart |
| `cost.scanIntervalMs` | int | `300000` | restart |
| `eval.scanIntervalMs` | int | `3600000` | restart |
| `eval.windowHours` | int | `168` | restart |
| `eval.minSamples` | int | `20` | restart |
| `eval.rateDropPP` | float | `15` | restart |
| `eval.stddevK` | float | `3` | restart |
| `features.preview` | bool | `false` | live |
| `updates.check` | bool | `true` | live |
| `updates.prerelease` | bool | `false` | live |
| `updates.skipped` | string (a version) | — | live |
| `usage.budget.session` | int | `0` | live |
| `usage.budget.weekly` | int | `0` | live |
| `usageGate.fiveHourPct` | int | `90` | live |
| `usageGate.sevenDayPct` | int | `95` | live |
| `usageGate.staleMinutes` | int | `15` | live |
| `claude.configDir` | string (absolute path) | — | restart |
| `onboarding.completed` | bool | `false` | live |
| `workspace.layout` | string (JSON) | — | live |
| `workspace.ownTiles` | bool | `true` | live |
| `appearance.mode` | enum (`dark`, `light`, `system`, empty) | — (each browser's own) | live |
| `appearance.palette` | enum (`kontor`, `graphite`, `forest`, `plum`, empty) | — (each browser's own) | live |
| `obsidian.baseURL`, `obsidian.vaultRoot` | string | — | live |
| `obsidian.apiKey` | secret | — | live |
| `obsidian.tlsMode` | enum (`verify`, `pinned`, `insecure-loopback`) | `verify` | live |
| `calendar.feeds` | secret (JSON, edited in Settings › Integrations › Calendar) | — | live |
| `calendar.mac` | bool | `false` | live |
| `calendar.macHidden` | string list (calendar IDs) | — | live |
| `github.tokenSource` | enum (`setting`, `gh-cli`) | `setting` | restart |
| `github.token` | secret | — | restart |
| `github.repos` | string list (comma) | — | restart |
| `github.exclude` | string list (comma) | — | live |
| `github.baseURL` | string | `https://api.github.com` | restart |

`git.allowPush` governs what happens unasked: whether an agent may run `git push`, and whether the pipeline pushes a finished task and opens its pull request. Only then does `git.followPullRequests` have an effect: Kontor [follows that pull request](github.md#kontor-follows-the-pull-request). A project can decide otherwise under Settings › Agents › Projects › *Pull request of a finished task*, without a restart: *Open automatically* or *Only when I click*. `metadata.allowGitPush=true` switches it on for one task, whatever the project or the setting says. It does not govern **Open pull request** on a finished task: that is your own click, and it needs a [paired browser](security.md#landing-a-tasks-work) instead. Neither does it govern whether Kontor [merges an approved pull request](github.md#kontor-merges-an-approved-pull-request): that is a choice of the project alone, *Merge pull requests on GitHub*, and off by default.

The UI marks restart-only changes with a warning. A change made with the CLI reaches a running server only after a restart, whatever the table says: the server reads its settings once at startup.

**Not settings keys:** which plugins are active lives in the `plugin` table and is edited in the **Plugins** panel, which starts and stops the affected plugin processes, or with `kontor plugins`. Provider enablement lives in the `provider_setting` table and is edited in the **Providers** panel (`/api/providers`).

### CLI / lockout recovery

The `kontor settings` CLI edits the SQLite database **directly**, so it works even while the server is down — the recovery path when a setting (e.g. an auth mode that requires a plugin you can no longer load) locks you out of the UI.

```bash
kontor settings list            # all keys with effective values, type, and apply mode
kontor settings get <key>       # one value (falls back to the registry default)
kontor settings set <key> <value>
```

The CLI opens the database the server opens: `--db <path>` flag → `KONTOR_DB_PATH` (from the environment or a `.env` in the working directory) → the old `DASHBOARD_DB_PATH` → an existing `~/.claude/dashboard-tasks.db` when there is no `kontor-tasks.db` → `~/.claude/kontor-tasks.db`. When that file does not exist yet, the command creates it and says so.

It cannot see how a running server was started. Pass `--db` when the server got its path from a `--config` file, from a `.env` in another directory, or from an environment variable your shell does not have.

`auth.mode` is an ordinary settings key, so the CLI doubles as lockout recovery:

```bash
# Locked out of a 'plugin' auth mode whose plugin won't load? Reset to no-auth:
kontor settings set auth.mode none
# Then restart the server (auth.mode is restart-apply).
```

If the server does not start at all because an active `auth_provider` plugin fails its health check, this is not enough: it refuses to start whatever `auth.mode` says. [Disable the plugin](#plugin-cli--lockout-recovery) as well.

Provider enablement is **not** a `kontor settings` key — it lives in the `provider_setting` table and is edited through the Providers panel.

### Grants CLI

The `kontor grants` CLI also operates directly on the SQLite database — no HTTP, no auth gate, no running server required. **Settings → Access → Grants** and the HTTP API (`GET`/`POST /api/grants`, `DELETE /api/grants/{id}`, `GET /api/capabilities`) do the same while the server runs. See [Security](security.md#creating-and-revoking-grants) for what a grant does, why specificity beats mode, and what `ask` does.

```bash
kontor grants add <capability> --pattern '*' [--scope kind:ref] [--mode allow|deny|ask]  # create a grant
kontor grants list [--capability <name>] [--json]                                       # list grants, newest first
kontor grants revoke <id>                                                               # tombstone a grant
kontor grants capabilities                                                              # list grantable capability names
```

`--pattern` is required on `add`: `'*'` covers every value, `'git status*'` is a prefix pattern. A non-`global` `--scope` must carry a ref (`project:/home/me/app`, not bare `project`), and `--expires-in` must be a positive duration — both are rejected at write time rather than stored as a grant that can never apply. `revoke` refuses an already-revoked grant. `add` still writes the grant when no enforcement point reads that capability, but says so on stderr; `list`'s `ENFORCEMENT` column shows the same per row. `server` means the server checks the grant on every use, `spawn` that it decides which tools of an [MCP application](mcp.md#tools-and-grants) a pipeline run may use, `none` that nothing reads it.

It opens the same database as the settings CLI, see the resolution order above.

### Users CLI

The `kontor users` CLI manages who holds the [admin role](security.md#the-admin-role), directly in the SQLite database and without a running server. A running server sees the change at once.

```bash
kontor users list                    # everyone who has signed in, oldest first
kontor users grant-admin <login>     # give a user the admin role
kontor users revoke-admin <login>    # take it; refused for the only admin
```

It opens the same database as the settings CLI, see the resolution order above.

### Plugin CLI / lockout recovery

The `kontor plugins` CLI also operates directly on the SQLite database — no HTTP, no auth gate, no running server required.

```bash
kontor plugins list              # list all discovered plugins with active state
kontor plugins disable <id>      # set active=false
kontor plugins enable <id>       # set active=true
```

It opens the same database as the settings CLI, see the resolution order above.

Use `disable` to recover when a broken `auth_provider` plugin prevents the server from booting:

```bash
kontor plugins disable my-auth-plugin
# Then restart — the change applies on next boot.
```

Lifecycle hooks (activate/deactivate) are **not** run by the CLI — it is a recovery tool, not the normal activate path. `enable` only flips the DB flag; the plugin's full start sequence runs on the next server start.

### Changes by the Kontor session

The Kontor session can change these settings when you ask it to, and no others:

- `workspace.layout`: your pages and their tiles, including the Ops board
- `appearance.mode` and `appearance.palette`
- `notify.needsYou`, `notify.taskFailed` and `notify.taskFinished` (not where notifications go)
- `usage.budget.session` and `usage.budget.weekly` (they only scale the usage bar)

A change applies at once, and a message with **Undo** shows it. **Settings › General › Session changes** lists the
last 50, also after a restart. Undoing one brings back the value from before it, even if you changed the setting by hand
since. The undo is itself listed, so you can take it back too.

The list of settings is the `Adjustable` field in `server/internal/settings/registry.go`. It limits the session's own
tools. A session with a shell can still reach Kontor's local HTTP API like any other program of your user account; its
instructions tell it not to.

### Own tiles

Ask the Kontor session for a tile that Kontor does not have, such as your costs per project as bars. It writes the tile,
places it on a page if you want, and Kontor tells you that it waits for you.

- **Preview and approval.** The review shows the tile with your data, the data it can see, and its code. It runs on your
  pages only after **Approve and show**, which needs a [paired browser](security.md#who-may-answer-a-permission-prompt)
  or a login as an [admin](security.md#the-admin-role). The session cannot approve.
- **Versions.** A change is a new version that waits in the same way, while the approved one stays. The last 10 versions
  are kept. **Settings › General › Own tiles** opens any of them, turns a tile off or deletes it for good.
- **Data.** A tile reads only the sources it lists: sessions, tasks, projects, schedules, costs, limits, GitHub,
  calendar. It gets them about every 30 seconds and cannot change anything. How it is closed off is in
  [Security](security.md#own-tiles).
- **Pages.** A page of your own is a page of the workspace with one or several of these tiles.

Up to 30 tiles, each with up to 100,000 bytes of code.

**Starting without them.** Kontor's page notes when own tiles or plugin add-ons start, and forgets it after five
seconds. If a page hung or crashed in between, the next one starts without both and says so, with a button to start with
them again. You can ask for it with `?safe` in the address (`http://127.0.0.1:13120/?safe`), or turn all own tiles off
with `kontor settings set workspace.ownTiles false`.

## LLM adapters

Spawners can use different `adapter_type` values to route stage-agent calls to different LLM backends:

| `adapter_type` | Description | Required env / config |
|---|---|---|
| `claude` (or empty) | Native Claude Code CLI subprocess (default) | None — uses the installed `claude` binary |
| `openai` | OpenAI-compatible HTTP endpoint | `base_url`, `api_key_env`, `default_model` in `AdapterConfig`; the named env var must hold the key |
| `ollama` | Ollama local server | `host`, `default_model` in `AdapterConfig`; defaults to `http://localhost:11434` |
| `anthropic` | Anthropic Messages API via `anthropic-spawner` binary (see below) | `ANTHROPIC_API_KEY` in server env; binary on `PATH` or `KONTOR_ANTHROPIC_SPAWNER_CMD` |
| `custom` | Any binary following the custom-exec contract | `spawner.command` must point to the binary |
| `acp` | An agent speaking the Agent Client Protocol over stdio (see below) | None by default; optional `command` and `args` in `AdapterConfig` |

### `acp` adapter

An `acp` spawner runs each stage as one ACP session. Permission requests and the agent's
`AskUserQuestion` calls reach the dashboard as structured requests: permissions go through the stage's
permission gate, questions appear as an answer card in the needs-you list. The stage waits up to 30
minutes for an answer; with none, the question is declined and the agent carries on without it.

With no `command` set, Kontor runs `claude-agent-acp` 0.118.1. On first use it downloads that
release's archive for your platform from GitHub, checks it against the sha256 kept in Kontor's source
(the values the [ACP Agent Registry](https://github.com/agentclientprotocol/registry) publishes), and
unpacks it into `~/.claude/kontor/acp/claude-acp/0.118.1/`. The archive is about 210 MB because it
bundles the `claude` CLI the adapter drives. A checksum mismatch fails the stage; nothing is run. On
a platform the release has no binary for, Kontor falls back to
`npx -y @agentclientprotocol/claude-agent-acp@0.118.1`. Set `command` (and `args`) to run any other
ACP agent, for example `npx` with `-y @zed-industries/codex-acp`.

### `anthropic` adapter

The `anthropic` adapter runs pipeline stage agents and refinement chat against the Anthropic Messages API. It works through an out-of-process binary (`anthropic-spawner`) so that the `anthropic-sdk-go` dependency never enters the server module.

**Prerequisites:**

1. `ANTHROPIC_API_KEY` set in the server environment (inherited by the spawner binary).
2. The `anthropic-spawner` binary on `PATH`, or its absolute path in `KONTOR_ANTHROPIC_SPAWNER_CMD`.

**Default model:** `claude-opus-5-6`, the newest Opus model (can be overridden per-spawner via the model resolution chain described in the [Pipeline stage configuration](#pipeline-stage-configuration) section).

**Building the binary:**

```bash
cd plugins/anthropic-spawner
GOWORK=off go build -o anthropic-spawner .
# Move to somewhere on PATH, e.g.:
mv anthropic-spawner "$(go env GOPATH)/bin/"
```

### OpenAI-compatible gateways (OpenRouter, Together AI, …)

Any multi-model gateway that speaks the OpenAI **chat completions** protocol works with the
existing `openai` adapter — **no new adapter is needed**. This is how you reach "basically any
model" through one provider: point `base_url` at the gateway, name the env var holding its key,
and set a default model in the gateway's string format. The adapter POSTs to
`<base_url>/chat/completions` with an `Authorization: Bearer <key>` header, so `base_url` must
include the version prefix (usually `/v1`).

| Gateway | `base_url` | `api_key_env` | `default_model` (example) |
|---|---|---|---|
| OpenRouter | `https://openrouter.ai/api/v1` | `OPENROUTER_API_KEY` | `anthropic/claude-opus-4`, `meta-llama/llama-3.3-70b-instruct` |
| Together AI | `https://api.together.xyz/v1` | `TOGETHER_API_KEY` | `meta-llama/Llama-3.3-70B-Instruct-Turbo` |
| Inflection | (Inflection inference host) | `INFLECTION_API_KEY` | `inflection_3_productivity` |

Set these three keys in the spawner's `AdapterConfig` with `adapter_type: openai`, and make sure
the named env var is present in the server's environment. The per-spawner model override and the
per-stage model resolution chain still apply, so a single gateway spawner can serve different
models per stage. Streaming (refinement chat) works too — the `openai` adapter parses the standard
OpenAI SSE stream.

> A native `anthropic` adapter exists separately because the Anthropic Messages API is **not**
> OpenAI-compatible. Aggregators almost always are, so they need no dedicated adapter.

## Tasks from mails and tickets

A rule under **Settings → Integrations → New tasks** turns new mails or Jira tickets into tasks in the backlog of one
project. It needs a mailbox (an `imap-mcp-server` application) or a Jira connection. Kontor checks every rule every five
minutes while it runs, and right after you save one.

- **What counts as new:** what arrives after you saved the rule. Editing or resuming it starts over from that moment.
  What arrives while Kontor is not running is picked up at the next start.
- **Mail:** all new mails of one folder, `INBOX` unless you name another. *Sender contains* looks at the address, not the
  display name; *Subject contains* at the subject. Both ignore case. Attachments are not taken over, and the mail stays unread.
- **Jira:** tickets newly assigned to you, also older ones, or with *Also tickets that are not assigned to me* every newly
  created ticket the connection can see. The task is linked to its ticket.
- **What you get:** a task in the backlog that does not start. Its agents ask for every permission (autonomy *manual*), and it
  has no application attached. Change both in its *Details* if you want to.
- **Limit:** with 25 tasks of a rule waiting in the backlog, the rule pauses until you start or cancel some. Nothing is lost.
- The spawner and project limits of the mailbox and the project limits of the Jira connection apply at every check.

Why it is built this way: [text from outside](security.md#text-from-outside).

## Project check

An agent may report that all tests pass when they do not. With a **Check command** under
**Settings → Agents → Projects → General** (`pnpm lint && pnpm test`, for example), Kontor runs the
project's checks itself after every implementation run, also after a review or a follow-up sent the
task back. Without one, nothing changes.

- The command runs as `sh -c` in the task's worktree, or in the task's folder if it has none.
- **It passes** (exit code 0): the task goes on to the self-review. Later stages and the pull request
  Kontor opens say that it passed.
- **It fails:** the task goes back to the implementation agent with the exit code and the end of the
  output. After as many failed attempts in a row as review rounds are allowed (`maxReviewCycles`, 3 by default),
  the task waits for you.
- **It cannot be run** (exit code 126 or 127, or the folder is missing): the task waits for you, because
  no agent can fix that.

The time limit is the one of a stage (`stageTimeoutSeconds`); a check that reaches it counts as failed.
The task keeps its runner slot while the check runs. Cancelling the task stops the check, and after a
restart Kontor starts it again. The last 16 KB of the output are stored with the run, with known kinds
of secrets masked, and shown in the task's *Overview* and *Activity* tabs.

The command gets the environment variables a stage agent gets, such as `PATH` and `HOME`, without any
`KONTOR_…` or `DASHBOARD_…` variable. Files it leaves behind that git does not ignore count as
uncommitted work. What the command may do is described under
[Security](security.md#the-project-check).

## Picture of the result

With a **Start command** under **Settings → Agents → Projects → General**, Kontor starts the project's
app after every implementation run whose [check](#project-check) passed, takes a picture of one page and
shows it in the task's *Overview*. Then it stops the app and the review starts.

- The command runs as `sh -c` in the task's worktree, or in the task's folder if it has none, with the
  same environment as the check and a free port in `PORT`. The app has to answer over HTTP on that port on
  `localhost` and stay in the foreground: `pnpm dev --port $PORT`, for example. What it needs before that,
  such as a build, can go in front of it: `pnpm build && pnpm preview --port $PORT`.
- **Which page:** the agent names the one that shows its change. If it names none, it is `/`.
- **Which browser:** Chrome, Chromium, Edge or Brave as installed on this machine, without a window and with an
  empty profile, so no page is logged in. Without one of them there is no picture.
- Kontor waits up to three minutes for an answer without a server error, and counts a build as part of it.

The picture decides nothing: if the app does not start, the task says why, with the end of the app's
output, and goes on. The task keeps its runner slot meanwhile, and cancelling it stops the app. Kontor
keeps the newest picture of each task in its database until the task is deleted.

## Reporting back to tickets

Kontor can keep the Jira ticket or GitHub issue a task is linked to up to date.
Choose what it writes under **Settings → Agents → Projects → General → Tickets**:

| Tickets | When the work begins | Pull request | Merge |
| --- | --- | --- | --- |
| Write nothing (default) | – | – | – |
| Comment the pull request and the merge | – | Comment with the link | Comment |
| Comment, and change the status | Jira: in progress, if nobody has started it yet | Comment with the link | Comment, then Jira: finished, GitHub: closed as completed |

- A merge counts when the pull request is merged on GitHub or when you merge the task in Kontor. Work you
  discard, a cancelled task or a pull request closed without a merge writes nothing more.
- A ticket with several tasks is finished only after the last of them.
- Only work that is under way while this is turned on is reported, so turning it on does not touch old tickets.
- The comments are fixed sentences of Kontor. Nothing an agent wrote goes into the ticket.
- **Jira statuses:** Kontor takes the status that fits if the ticket's workflow offers exactly one. If it offers
  several, such as *Done* and *Won't do*, it changes nothing and says so on the task. Name the ones you want under
  *Status when Kontor starts* and *Status after the merge* of the connection (**Settings → Integrations → Tracker**).
  The second one can also be a step before the end, such as *QA*.

Kontor looks once a minute, and asks GitHub about an open pull request every five minutes. If a ticket cannot be
updated, the task's *Details* say why, and Kontor tries again, at the latest after an hour. It writes with the account of the
Jira connection, within its project limits, or with the GitHub token of the tracker. The token needs the right to
comment and to change issues (GitHub: *Issues: read and write*). Every write is in the audit log as `ticket_report`.

## Pipeline stage configuration

Per-stage engine (spawner) and model are stored in the `pipeline_config` table and
exposed via two endpoints:

| Endpoint | Scope |
|---|---|
| `GET`/`PUT /api/pipeline/config` | Global defaults — `stageModels` and `stageSpawners` maps are included in the response |
| `GET`/`PUT /api/projects/{id}/pipeline-config` | Per-project overrides — same `stageModels` / `stageSpawners` shape; empty string means "inherit global" |

Supported stages for both maps: `backlog` (the concept chat), `plan_review`, `implementation`, `self_review`, `finalization`. Without a model for `backlog`, the concept chat uses the default of its CLI; the task's `metadata.model` does not apply to it.

**Spawner resolution order** (first match wins):

1. `task.spawner_id` (explicit task override)
2. Project `stageSpawner.<stage>` config row
3. Project `default_spawner_id`
4. Global `stageSpawner.<stage>` config row
5. The `is_default` spawner row, falling back to the seeded `claude-default`

**Model resolution order** (first match wins):

1. Spawner's own `ModelOverride` field
2. Task `metadata.model`
3. Project `stageModel.<stage>` config row
4. Global `stageModel.<stage>` config row
5. Coded default per stage

The UI exposes these pickers in **Settings → Agents → Pipeline defaults** (global) and in the
*Pipeline* tab of each project under **Settings → Agents → Projects** (per-project). *Use …* next to a stage switches it to the newest model of the series it has; the button below does that
for all stages. A model you never changed moves on with new releases by itself.

## Scheduler (pipeline DB config keys)

These keys live in the `pipeline_config` table, not in environment variables. There is no API for them; write them with a direct SQL update.

| Key | Default | Description |
|---|---|---|
| `scheduleTickIntervalMs` | `30000` | How often the scheduler checks for due schedules (ms). Minimum enforced: 1000 ms |
| `scheduleCatchup` | `none` | Global fallback catchup policy after downtime. `none` = skip missed windows; `once` = fire a single catch-up run. Overridable per schedule via its `catchup` field. A window counts as missed when it is more than two ticks (at least one minute) old; skipped windows appear in the schedule's "Skipped … times" note |

Each routine also carries a **run mode**, stored on the routine itself rather than in config: `job` (the default for new routines) fires one agent run in the routine's working directory with no git worktree, `pipeline` fires a pipeline task that starts in `ready` and therefore needs a git working directory. Both run with `full` autonomy: every built-in tool is allowed without asking. Routines that existed before run modes were migrated to `pipeline` once. A fire that is refused because the routine's previous run is still in flight is counted on the routine (`skippedCount`, `lastSkippedAt`) and shown on its card.

## Plugin lifecycle

Plugins are discovered from `KONTOR_PLUGIN_DIR` at startup, when the plugin settings open and
on `POST /api/plugins/discover`, and tracked in the database `plugin`
table, which is the source of truth for each plugin's state. The legacy `plugins.enabled`
runtime setting is **superseded** by this table; on first boot the server migrates any
existing `plugins.enabled` value into it automatically.

### Manifest (`plugin.json`)

`contract` (currently `1`), `id` and `name` are required; the server refuses to start a
plugin without them. Alongside `version`, `capabilities`, `addr`, `command` and `env`, a
manifest may declare two optional sections. See the [plugin guide](../plugin-guide.md) for
every field.

| Field | Shape | Purpose |
|---|---|---|
| `settings` | list of `{ key, type, label, secret, enum? }` | Per-plugin configurable settings. `type` is `string\|url\|int\|bool\|enum`. `secret: true` fields are encrypted at rest and masked in the API |
| `lifecycle` | `{ install, postInstall, activate, deactivate, update, uninstall }` | Optional HTTP hook paths (on the plugin's `addr`) invoked on the matching state transition. An empty path means the transition runs without a hook |

UI slots are not part of `plugin.json`: a `ui_extension` plugin serves them in its own
[`ui-manifest.json`](../plugin-guide.md#ui_extension).

### States

A plugin moves through three states, persisted in the `plugin` table:

- `discovered` — found on disk, not yet installed
- `inactive` — installed but not serving
- `active` — installed and serving

Activating takes effect at once: the server starts the plugin's process (if it has a
`command`), waits for its health check, runs the `activate` hook, and from then on serves its
routes under `/api/plugins/{id}/proxy/*`. UI slots load the next time they render. Deactivating
stops the process, and the routes answer `503`. Only `auth_provider` plugins need a restart.

### Lifecycle API

All endpoints live under `/api/plugins` and need a session when a login is configured. Plugin
addresses, commands, and secrets are never returned to the client.

| Endpoint | Purpose |
|---|---|
| `GET /api/plugins` | List plugins with `state`, `healthy`, `updateAvailable`, capabilities, and `hasSettings` |
| `POST /api/plugins/discover` | Scan the plugin directory again; returns the list. Starts nothing |
| `POST /api/plugins/{id}/install` | `discovered` → `inactive` |
| `POST /api/plugins/{id}/activate` | `inactive` → `active`; installs a `discovered` plugin first |
| `POST /api/plugins/{id}/deactivate` | `active` → `inactive` |
| `POST /api/plugins/{id}/update` | Accept a changed `plugin.json` (runs the `update` hook); needs an installed plugin |
| `POST /api/plugins/{id}/uninstall` | back to `discovered`; deletes the plugin's stored settings |
| `GET /api/plugins/{id}/settings` | Schema + current values; secret values are returned masked as `********` |
| `PUT /api/plugins/{id}/settings` | Update values; sending the `********` sentinel for a secret leaves the stored value unchanged |

### Secret settings at rest

Settings marked `secret: true` are encrypted with AES-256-GCM using the
`KONTOR_SECRET_KEY` master key (see [Bootstrap configuration](#bootstrap-configuration-env--flags))
before they touch the database, and are masked in every API response. Losing the master
key makes existing secrets undecryptable — you must re-enter them.

## Multi-machine (advanced)

Binding to a non-loopback address is gated by the `KONTOR_REMOTES_ENABLED` bootstrap variable (see [Bootstrap configuration](#bootstrap-configuration-env--flags)). Remote dashboard instances to aggregate are registered through the API and stored in the database — there is no longer a `KONTOR_REMOTES` env var.

> Multi-machine mode requires remote instances to be network-accessible. Use a VPN or SSH tunnel — **never** bind to `0.0.0.0` on an untrusted network. The dashboard reads sensitive Claude session data.

## Eval / drift detection

Passive drift detection measures agent execution quality over time per `(spawner, model, stage)` from the data the pipeline already persists in `stage_run`, and flags degradation against a rolling baseline. No agents are spawned — it only reads existing rows.

Its tuning knobs are runtime settings (`eval.scanIntervalMs`, `eval.windowHours`, `eval.minSamples`, `eval.rateDropPP`, `eval.stddevK`) — see the [Runtime settings](#runtime-settings-settings-ui-or-kontor-settings-cli) table.

> Drift is detected by comparing the recent window against the immediately preceding baseline window. Because the baseline is built from prior metric snapshots, no alerts fire until roughly `2 × eval.windowHours` of history exists — this cold-start gap is expected. Alerts surface at `GET /api/eval/drift` and in the dashboard's Eval view.
