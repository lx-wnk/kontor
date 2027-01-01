# MCP Endpoint

The dashboard exposes a stateless StreamableHTTP MCP server at `POST /api/mcp` for external agent control. Each request is self-contained — there is no server-side session map. `GET /api/mcp` (same bearer auth) opens a Server-Sent-Events stream that carries `notifications/tools/list_changed`; `initialize` declares this as `capabilities.tools.listChanged: true`. The stream sends a `: heartbeat` comment every 30 seconds (`sse.HeartbeatInterval`).

## Authentication

```
Authorization: Bearer mcp_<hex>
Accept: application/json, text/event-stream
```

Generate tokens in **Settings → Access → MCP keys**. Only the SHA-256 hash is stored; the raw token is shown once at creation and never again.

## Scopes

Scopes are hierarchical — a higher scope implies all lower ones.

| Scope | Access |
|---|---|
| `tasks:read` | List and read tasks, stage runs, audit log, permission requests, projects, spawners, schedules |
| `tasks:write` | Create, update, delete tasks; create projects (implies `tasks:read`) |
| `agent:coord` | Scratchpads, lease locks, and port waits shared between agents |
| `pipeline:control` | Progress, approve, cancel, retry tasks; manage permissions; refine and plan gates (implies `tasks:read` and `agent:coord`) |
| `memory:read` | Search and read entries from the system memory store, and the documents of a project |
| `memory:write` | Write entries to the system memory store |
| `obsidian:read` | Read and search notes in the configured Obsidian vault |
| `obsidian:write` | Create, overwrite, or delete a note in the configured Obsidian vault (implies `obsidian:read`) |
| `github:read` | List open pull requests and search issues/pull requests in the GitHub repositories you track |
| `github:write` | Post a comment on a GitHub issue or pull request (implies `github:read`; does **not** imply `github:merge`) |
| `github:merge` | Merge a GitHub pull request (implies `github:read`; does **not** imply `github:write`) |
| `keys:manage` | Full access including API key management |

## Tools (54)

**`tasks:read`** — `list_tasks`, `get_task`, `list_stage_runs`, `list_audit`, `list_permission_requests`, `list_projects`, `list_spawners`, `list_schedules`, `get_refine_draft`

**`tasks:write`** — `create_task`, `update_task`, `delete_task`, `manage_task`, `add_dependency`, `remove_dependency`, `create_project`, `manage_schedule`

**`agent:coord`** — `write_scratchpad`, `read_scratchpad`, `list_scratchpad`, `acquire_lock`, `release_lock`, `wait_for_port`

**`pipeline:control`** — `advance_task`, `hold_task`, `resume_task`, `progress_task`, `cancel_task`, `retry_task`, `grant_permission`, `resolve_permission_request`, `approve_all_pending`, `get_refine_status`, `approve_spec`, `refine_task`, `inject_concept`, `approve_plan`, `reject_plan`, `get_plan_status`

**`memory:read`** — `memory_search`, `project_knowledge_search`, `project_knowledge_read`

**`memory:write`** — `memory_write`

**`obsidian:read`** — `obsidian_read`, `obsidian_search`

**`obsidian:write`** — `obsidian_write`, `obsidian_delete`

**`github:read`** — `github_read`, `github_search`

**`github:write`** — `github_comment`

**`github:merge`** — `github_merge`

**`keys:manage`** — `list_api_keys`, `create_api_key`, `revoke_api_key`

`cancel_task` and `delete_task` stop the task's running agent. The task's worktree stays on disk when it
has uncommitted changes or unpushed commits, and is removed otherwise. `delete_task` leaves dependent
tasks alone. `cancel_task` also cancels those set to follow and stops their agents, but always keeps
their worktrees.

`refine_task` waits at most 30 seconds for the assistant. After that it answers `status: "refining"`
and the run goes on (up to five minutes): poll `get_refine_status` until it says `draft_ready` or
`failed`, then read the response with `get_refine_draft` and `include_turns: true`. It works only while
the task is in the backlog, and `approve_spec` is refused until the run has ended.

The four `obsidian_*` tools reach the vault configured under **Settings → Integrations → Obsidian**
(`server/internal/apps/obsidian`); when that vault is not fully configured (`obsidian.baseURL`,
`obsidian.vaultRoot`, and `obsidian.apiKey` are a required trio), none of the four are listed in
`tools/list` or callable via `tools/call`, rather than being offered and always failing. That check
is live, not a startup snapshot: a vault configured (or reconfigured, or turned off) while the
server is running changes what the very next `tools/list` or `tools/call` sees — no restart needed.
Every `obsidian.*` settings save also sends `notifications/tools/list_changed` on the `GET /api/mcp`
stream, so a connected client re-reads its tool list without polling. Module (plugin) tools do not
send it yet.
`obsidian_write` and `obsidian_delete` are irreversible: a write overwrites any existing note at
that path, and a delete cannot be undone.

The four `github_*` tools reach every repository you track under **Settings → Integrations → GitHub**
(`server/internal/apps/github`: everything but `github.exclude`); when no token is configured, none
of the four are registered, for the same reason. `github:write` implies `github:read` but deliberately
**not** `github:merge`, and `github:merge` implies `github:read` but deliberately not `github:write`
— a key that may comment must not be able to merge by accident, and a key that may merge has no
business editing discussions. That scope check is the coarser net above the capability gate:
`github_merge` still needs its own `github.merge` grant, and that capability's class (`spend`)
denies it outright with no grant at all, regardless of scope — see
[Security](security.md#githubs-token-and-repository-boundary).

### Project documents

`project_knowledge_search` finds the documents a project keeps beside its code, and lists them when called
without a query; `project_knowledge_read` returns one. Both take `project`, `folder` and `branch`, and
read the same documents as the Know-how page ([what counts](configuration.md#know-how-folders)).

- **Inside a task** all three can be left out: the agent reads the documents of its own worktree, and with
  `branch` those of any other branch. It can read only the project of its task, and needs no grant for it.
- **Every other key** must name the project and needs the `memory.read` grant for the folder
  (`--scope project:<folder>` or global).

Which folders count is set only in the project's settings, not over MCP.

### Attaching a task to a project

`create_task` takes either a `projectId` or a `projectSlug` — never both. The slug is resolved to
its project and the call fails if no project carries it, so a typo cannot silently produce an
unattached task. When no project matches, create one with `create_project` (slug and name required)
and use the returned id or slug. A project created this way has no folders yet, and the UI's New-Task
form takes its working directory *only* from a project's folders — so that form cannot be submitted
for the new project until a folder is added under **Settings → Agents → Projects**. `create_project` says so
in its tool description and returns it as `nextStep` on the created project, so the agent can pass
the handover on; tasks created over MCP are unaffected because `create_task` carries its own `cwd`.

`create_project` accepts `description`, `color`, and `defaultSpawnerId`, but **not** `setupCommand` or
`checkCommand`. Both are executed as `sh -c` in the project's worktrees, so `POST /api/projects`
accepts them only from [an admin](security.md#the-admin-role); the MCP tool omits the fields
unconditionally. It is the one tool whose schema declares `"additionalProperties": false`, and the
handler enforces it: any key outside `slug`, `name`, `description`, `color`, and `defaultSpawnerId`
fails the call by name instead of being dropped in silence. `name` is capped at 200 characters and
`description` at 10 000 — the same limits `POST /api/projects` applies, so the rule does not depend
on which door the caller used. Set them in the UI under **Settings → Agents → Projects** instead. For the same reason
`list_projects` and `create_project` report `hasSetupCommand` and `hasCheckCommand` (booleans) rather than the commands
themselves: the text is deliberately never put on the wire, because those strings routinely carry
registry tokens and `tasks:read` is enough to call `list_projects`.

No MCP tool sets `allowPush`, which decides whether a project's tasks push and open pull requests on their own.

A successful `create_project` publishes a `project_created` event on the `projects` topic of
`/api/stream` (and on `/api/projects/stream`), the same channel `POST /api/projects` uses, so the dashboard picks the new project up without a reload.

It is also attributed: an audit event (`project_created`, target `project:<id>`, metadata
`{slug, source: "mcp", actor, apiKeyId}`) is written, and a `mcp: project created` line is logged with
the slug, the project id, and the id of the API key that made the call. Neither records the name or
description — those are agent-supplied free text. Changes made in the dashboard leave the same kind of
event with `source: "ui"`: `project_created`, `project_updated` (`fields` names what changed, never the
values) and `project_deleted`. All of them are listed under **Settings → Access → Grants → Audit log**.

`approve_plan`, `reject_plan` and `approve_spec` are attributed the same way: each writes a
`plan_approved`, `plan_rejected` or `spec_approved` audit event (target `task:<id>`) with metadata
`{source: "mcp", actor, apiKeyId, stageRunId}` (for `approve_spec`, `stageRunId` only when the task
has a backlog run). `actor` is `user` for a key a person created and
`agent` for a key issued to a stage run or module, which also adds `callerStageRunId` or
`moduleId`. A rejection adds `rejectCount`, `requeued` and, when starting the next plan round
failed, `requeueError`. `reject_plan` answers `status: "requeued"` when a new plan round started and
`status: "rejected"` when the feedback was stored without one (iteration cap reached, or the
orchestrator declined); both carry `requeued`. `approve_spec` works only while the task is in the
backlog; a second approval is an error and changes nothing. The same decisions made in the dashboard record `source: "ui"`,
`actor: "user"` and the user's id.

Each tool checks its required scope at call time and returns an MCP error if the token's scope is insufficient.

## Pipeline agents already have a key

A stage run the dashboard's own task pipeline spawns needs none of the setup below: the spawner
mints a per-stage-run credential and writes it into the agent's `--mcp-config` as a second server,
`dashboard-tasks` (`http`, alongside the stdio `dashboard-channel` server every spawn already
gets) — no hand-made key, no `claude mcp add`. That spawn runs with `--strict-mcp-config`, so
the written file is the agent's whole MCP surface: your user-scope servers from
`~/.claude.json` are copied into it, but a user-scope `dashboard-tasks` registration is
deliberately not — the stage run uses its own narrower credential, never yours. That credential is scoped to the stage run that
holds it, expires with it, and is revoked the moment the run ends; see
[Security](security.md#capabilities-and-the-permission-gate) for what it can do and how long it
lives.

The rest of this page is for **your own** Claude Code client — a session you start yourself in a
terminal — which still needs a key from **Settings → Access → MCP keys**, because there is no stage run to
attribute it to.

## MCP applications

An MCP server the dashboard knows is an *application*. The dashboard holds the server definition and its secrets, a pipeline run gets an application only when its routine or a person attaches it, and grants decide which of its tools an agent may call.

### Add a server

**Settings → Integrations → Applications → Add server**: a name, then either the command with its arguments and any non-secret environment variables, or, for a server [reached over HTTP](#servers-reached-over-http), its address and headers. The server is available to the next run — no restart.

- The name must be a valid slug — lowercase letters, digits and hyphens (`^[a-z0-9][a-z0-9-]{0,63}$`). Anything else is refused with the pattern in the message.
- `dashboard-channel` and `dashboard-tasks` are the dashboard's own servers; those names are refused.
- A name that already exists is refused with `409`.
- Credentials do not belong here. Declare their variable names under [Secrets](#secrets) and store the values there.

The same over HTTP: `POST /api/applications` with `{"name": "mail", "command": "npx", "args": ["-y", "imap-mcp-server"], "env": {"IMAP_HOST": "imap.example.com"}}`. Editing a definition is `PATCH /api/applications/{resourceId}` with `{"entry": {...}}` — it replaces the fields the app knows (`type`, `command`, `args`, `url`, `env`, `headers`) and keeps any other key the entry carries, so a definition imported from Claude's config does not lose what the CLI wrote there.

**Removing** a server (`DELETE /api/applications/{resourceId}`) revokes the grants on its tools, deletes its secrets and drops the definition. It also stops a running setup and removes the application's home directory with everything the server stored there. If it was mirrored into `~/.claude.json`, that entry goes with it; a server the app never mirrored stays in the file and is then offered as found. It is refused with `409` while a routine or an open task you created still attaches it, and the message names them. The registry row stays behind as `orphaned` so grants anchored to it still resolve.

### Servers reached over HTTP

Choose **HTTP** under **Connection** (or **SSE** for servers that still speak that older protocol) and enter the address. Kontor starts nothing for such a server; it reads the tool list from the address, and a run's Claude Code connects to it directly.

- **Headers** take one `Name: value` per line. Write a token as `${NAME}`, for example `Authorization: Bearer ${WIKI_TOKEN}`. Saving adds the name under [Secrets](#secrets), where you store the value; until then, a run that attaches the application fails with a reason that names the secret.
- A header value without a `${NAME}`, typically a token in a server imported from Claude's config, is shown as `••••••` and not returned by the API. Leave the dots to keep the value, or replace them.
- `${NAME}` is filled in for headers only, not in the address.
- **A server that wants a sign-in in the browser (OAuth) is not supported.** Its tool list fails with `the server refused the credentials (401)`. Use a server that accepts a token.
- Kontor sends the headers only to the address's own origin, also when the server redirects. `http://` addresses are accepted, for servers on your machine or network; a token sent there is not encrypted.
- Known dangerous tools are [denied by a preset](#tools-and-grants) only for servers started with a command. For any other server every tool asks until a grant decides.

The same over HTTP: `POST /api/applications` with `{"name": "wiki", "type": "http", "url": "https://wiki.example/mcp", "headers": {"Authorization": "Bearer ${WIKI_TOKEN}"}}`. An address that is not `http` or `https`, or that contains credentials, is refused with `400`.

### Servers registered with Claude Code

Servers that existed in `~/.claude.json` when this version first started were imported once, definition and all, and are marked as mirrored back into that file. Afterwards the app's copy is the one runs use, and the two are compared rather than merged:

- A server in `~/.claude.json` that the app does not know is offered in Settings → Integrations → Applications as **Found `<name>` — import?**. Importing reads the definition out of that file; the browser never supplies one.
- A server the app mirrors whose entry in that file was edited elsewhere is shown as **Changed outside the app**, with two ways out: *Take the change* stops mirroring, so the edit stands, and *Write the app's version back* overwrites it with the stored definition.
- The dashboard watches the file and refreshes the panel when it changes, so neither banner needs a restart to appear. `GET /api/applications/drift` returns the same two lists. A config that cannot be read reports neither — no information is not evidence of an edit.

### Also available in Claude Code sessions

The switch on an application writes its definition into `~/.claude.json` as `mcpServers.<name>`, so a plain `claude` session sees the same server. The dashboard changes only that one key, keeps every other key and the file's mode, writes through a temporary file in the same directory, and refuses to write through a symlinked config. Secrets are never written: the exported entry is the stored definition, not the one a run gets with its secrets merged in. A `${NAME}` in a header stays as written; Claude Code fills it from its own environment.

The switch is off and cannot be turned on while the application is [limited to spawners](#limiting-an-application-to-spawners): an exported entry sits in a config directory that every session of that account sees, which would defeat the limit. `PATCH /api/applications/{resourceId}` refuses the combination with `400` and `exportToClaude: not allowed while allowedSpawners is set`. To limit an application that is already exported — servers imported when this version first started are — turn export off first; Settings → Integrations → Applications disables the **Allowed spawners** checklist while the application is exported and shows `Turn export off to limit this application to spawners.`

Export is also unavailable for an application that runs in [its own home](#setting-a-server-up) (today `imap-mcp-server`): the exported entry is the stored definition, which carries no isolated `HOME`. `PATCH /api/applications/{resourceId}` refuses turning it on with `400` and `exportToClaude: not available for applications with their own home`, and the switch is disabled with `Export is unavailable for applications with their own home.` unless the application is already exported, so it can still be turned off.

### Routine run modes over MCP

`manage_schedule` takes `runMode` on `create` and `update`: `job` (the default) fires one agent run in the routine's working directory, `pipeline` fires a pipeline task that starts in `ready`. A `pipeline` routine needs a git working directory — the tool refuses anything else with `working directory is not a git repository`, and an unknown value with `runMode must be job or pipeline`, exactly as `POST`/`PATCH /api/schedules` do.

### Which runs get a server

A run receives the dashboard's own servers, every application marked **Attach to every run**, and the applications of its task — nothing else from `~/.claude.json`.

- Servers that already existed when applications were introduced are marked **Attach to every run**, so existing setups keep working. Servers added later start unattached. Change it per application in Settings → Integrations → Applications.
- To attach an application to a routine, tick it under **Applications** in the routine form (**Build → Schedules**), or send `applications` — a list of application resource ids — with `POST` or `PATCH /api/schedules`. An unknown id is rejected with `400`. Attaching one, to a routine or to every run, needs a login or a [paired browser](security.md#attaching-an-application); a script without one gets `401`.
- The scheduler copies the routine's list onto every task it creates.
- To give a single task an application, such as a mailbox, tick it under **Applications** in the *New task* form or later in the task's **Details**. A change applies from the next stage that starts; the refinement chat never gets applications.
- **Only a [paired browser](security.md#attaching-an-application) or a login can do that**, with `POST /api/tasks/{id}/applications` and `{"applications": ["<resource id>", …]}`, which replaces the list. Creating or editing a task, over HTTP or MCP, cannot set the list. An unknown id is rejected with `400`.
- An application can be limited to chosen spawners, so a run reaches it only through a spawner on its list. See [Limiting an application to spawners](#limiting-an-application-to-spawners); it can be limited to [projects](#limiting-an-application-to-projects) the same way.

### Limiting an application to spawners

**An application with a list of allowed spawners reaches only those spawners.** The list is empty by default, which means unrestricted, so existing applications behave as before. Use it to keep a mailbox from reaching the wrong Claude account: a spawner is what selects the account, through its `CLAUDE_CONFIG_DIR` (or `~/.claude` when it sets none).

In **Settings → Integrations → Applications**, each application has an **Allowed spawners** checklist of the Claude spawners, labelled `<name> (<CLAUDE_CONFIG_DIR or ~/.claude>)`. None ticked means any spawner. An application using the `imap-mcp-server` preset with an empty list shows the warning `Any spawner can read this mailbox.` The routine form and the task show `Limited to: <names>` under each restricted application.

The same over HTTP: `PATCH /api/applications/{resourceId}` with `{"allowedSpawners": ["<spawner id>", …]}`; `[]` lifts the limit. A spawner ID that is not already stored and names no spawner is refused with `400` and `allowedSpawners: unknown spawner <id>`. Only Claude spawners can be listed: a new ID of a spawner that does not run Claude is refused with `400` and `allowedSpawners: spawner <id> does not run Claude`. The checklist is disabled while the application is exported (see above) and while a change is being saved.

- **The check runs per stage, against that stage's resolved spawner.** An application attached to the routine or the task explicitly and not allowed for the stage's spawner **fails the stage run before the agent starts**, with a reason beginning `MCP applications: application "<name>" is not allowed for spawner "<spawner>" (stage <stage>)`. An application reached only through **Attach to every run** is skipped for that run instead, and the skip is logged. A stage whose spawner cannot be resolved counts as not allowed.
- **Stages on a non-Claude spawner never receive applications.** Only the native Claude path attaches them, so such a stage is skipped by the up-front check below instead of failing it.
- **A task does not spend early stages first.** Whenever a fresh agent-stage run is about to start — the first start and every retry — the spawners of the remaining agent stages are resolved too, and the run fails right away if a later stage would be refused.
- **A deleted spawner stays on the list.** An ID already stored is still accepted after its spawner is deleted, and Settings shows it as `Removed spawner (<first 8 characters of the id>)`; untick it to remove it. It is never pruned silently, because an emptied list would mean unrestricted. A list whose IDs all belong to deleted spawners admits no spawner.
- **Export is unavailable while the list is not empty** (nor for an application with its own home), see [Also available in Claude Code sessions](#also-available-in-claude-code-sessions).

### Limiting an application to projects

An application can also be limited to projects, with the **Allowed projects** checklist or `{"allowedProjects": ["<project id>", …]}` on the same `PATCH`. Empty means every project. Both limits apply together: a run needs an allowed spawner and an allowed project.

- **A task without a project never reaches an application that is limited to projects.** Give the task a project, or the routine a **Project** in its form; its tasks get it.
- A run that may not use an application its task attaches fails before the agent starts; one attached to every run is skipped. Export to `~/.claude.json` is refused while the list is set.
- `request_send` checks the project again, so an agent whose run started before you set the limit cannot ask for a mail any more. A mail that already waits stays yours to send or reject.
- **This guards against mistakes, not against an agent that may create work.** A token with `tasks:write` can create a routine in any project.

**Recommended setup: one application per trust boundary.** For mail, add one `imap-mcp-server` application per account that must stay apart — say `mail-private`, limited to the private spawner, and `mail-work`, limited to the work spawner. The limit is per application, not per mailbox inside one application. Presets that declare `isolateHome` (today `imap-mcp-server`) also give each application its own `HOME`, so two applications never share a mailbox store; see [Setting a server up](#setting-a-server-up).

**What this does not stop.** The limit prevents a mailbox from reaching the wrong account by configuration or by default. It does not stop an agent with shell access as the same OS user from reading another application's home directory; that needs separate OS users and is out of scope.

### Approving an agent's mail

The `imap-mcp-server` preset denies agents every tool that sends. An agent writes a draft and calls `request_send` with the name of the mail server and the draft's account, folder and `uid`. Its run then waits, and the mail appears under **Needs you** and in the task, folded until you open it; several mails of one mailbox stand under one line. **Later** and **Ignore** only hide it from the list; it stays unsent, and the 72 hours keep running. **Send mail** sends it and deletes the draft; **Reject** passes your note to the agent. After the decision on every mail of the run the task goes on, and the agent reads what became of each.

- Kontor reads the draft again right before sending. If it changed after you read it, nothing is sent and the agent is told.
- *The mail could not be sent: send: …* means the mail server gave no clear answer. Look into the mailbox before you have it sent again.
- **From** is the sender in the draft. `imap-mcp-server` always sends from the account's own address, which it also writes into the drafts it saves; a draft made in another mail program can name a different sender than the one the mail goes out with.
- `imap-mcp-server` 2.0.0 drops **Bcc** when it saves a draft, so such a mail goes out without it. A **default Bcc** set on the account is added by that server while sending; the approval shows it as *Bcc set on the account*. Kontor reads it from the server's `~/.imap-mcp/accounts.json`. If that file cannot be read or does not hold the account, the request is refused.
- **Attached** lists every attachment with its type and size. Click a name to save the file and look at it before you decide; it is read from your mailbox at that moment. If the content of one changes after the request, nothing is sent. The attachments of one mail may hold 25 MB together, none may be empty, and each needs a name of its own; otherwise the request is refused and the agent is told why.
- **Reply** says whether an answer stays in its thread. `imap-mcp-server` keeps a thread only with a tool that sets the recipient and the subject itself, so Kontor uses it only when that gives exactly the mail you see. The draft must name the mail it answers (`inReplyTo`), go **To** its sender alone (from 2.4.0 on, to its Reply-To address if it has one) and carry its subject with `Re: ` in front. **Cc** needs `imap-mcp-server` 2.4.0. Any other reply goes out as a new mail, and the approval gives the reason.
- It sends only over TLS.

### Secrets

In Settings → Integrations → Applications, add the environment variable names the server reads its credentials from with **Add variable** (names match `^[A-Z_][A-Z0-9_]*$`), then enter a value for each. A server that takes per-account passwords from the environment might, for example, need `IMAP_MCP_ACCOUNT_OVH_IMAP_PASSWORD` and `IMAP_MCP_ACCOUNT_OVH_SMTP_PASSWORD`.

- Values are encrypted with AES-256-GCM using the dashboard's secret key and never returned by any API; the panel only shows whether a value is set and when it last changed. Without a configured key, storing a value fails with `503`.
- At spawn, the values are written into the `env` of that application's entry in the run's temporary MCP config, or into its headers for a server [reached over HTTP](#servers-reached-over-http). No other server in the run sees them.
- If an attached application is missing a required value, or has no server definition yet, the stage run **fails before the agent starts**, with a reason beginning `MCP applications:`. Add the value or the definition and retry the task.
- An application reached only through **Attach to every run** and still without a definition is skipped silently instead, so one half-finished application cannot block every run in the system.

The same over HTTP: `PATCH /api/applications/{resourceId}` with `{"requiredEnv": [...]}` or `{"attachAll": true}`; `PUT /api/applications/{resourceId}/secrets/{NAME}` with `{"value": "..."}`; `DELETE` on the same path.

### Tools and grants

**Refresh tool list** (`POST /api/applications/{resourceId}/refresh`) starts the server from the definition stored in the app, or connects to its address, with its secrets, and reads its tool list. Servers of type `ws` are refused with an error. A failed refresh keeps the previous list and shows the error. An application whose preset isolates its home is started in that home, see [Setting a server up](#setting-a-server-up).

Each tool becomes a capability named the way Claude Code names it, `mcp__<server>__<tool>`, with class `tool`. A later refresh never changes the class of a capability that already exists. The server's `readOnlyHint` and `destructiveHint` are shown for orientation only; the MCP specification says clients must not trust them.

Refresh before granting — the grants API rejects capability names it does not know. Then:

```bash
kontor grants add mcp__mail__search_emails --scope routine:<schedule id> --mode allow
kontor grants add mcp__mail__send_email --scope global --mode deny
```

Grants resolve from the most specific context: task, routine, project (the task's working directory), global. An allow lands in the run's `--allowedTools`, a deny in `--disallowedTools`.

**Dangerous tools are denied without being asked about.** A shipped preset lists the tools of a known server that must never run unattended — for `imap-mcp-server` that is sending, replying, forwarding, deleting, attachment download and upload, account and spam-list changes. The preset is found by what the server actually runs: its `match` string is looked for in the application's command line, so a definition is recognised without anyone naming a preset. Its denies are written as global `deny` grants when the application is added, when it is imported, and again on demand with `POST /api/applications/{resourceId}/denies`, which answers with the capability names it `created` and those already `existing`. It is idempotent, and it denies a tool the last refresh did not list — the window between adding a server and reading its tool list is exactly when an unguarded tool would be reachable.

Allows are not part of a preset. Everything the denies do not cover asks on first use, and the answer — once, always for this routine, always deny for this routine, deny once — is what writes the grant. A request for a tool that is already denied carries no decision at all: the needs-you card says so and points at Settings → Access → Grants, because answering it would change nothing — the run's allow list is built from the same resolution.

Settings → Integrations → Applications lists every tool with what it resolves to today: **denied by default**, **asks on first use**, or **allowed**, plus the contexts a live allow grant names (`routine:<id>`, for instance). The server's own `readOnlyHint` and `destructiveHint` stay visible beside it and stay untrusted.

### Setting a server up

A preset may also declare a `setup` block — a command, its arguments with a `{port}` placeholder, and a readiness path. **Set up** in Settings → Integrations → Applications then starts that command on a free port, passing the application's own environment and its stored secrets, and shows the server's own configuration page in a sandboxed frame once the readiness path answers.

- The port is also handed to the child as `SETUP_PORT`.
- **An application whose preset declares `isolateHome` always runs in its own home.** Every start of its server uses it: the setup page, agent runs, the account lookup below and **Refresh tool list**. The server runs with `HOME` set to `~/.claude/kontor/apps/<resourceId>` (created with mode `0700`) and `npm_config_cache` pointing at your real npm cache, so a setup does not reinstall the package. `imap-mcp-server` keeps its accounts, stored passwords and their key under `HOME/.imap-mcp`; every start uses the same home, so what you configure in the setup page is what the agent sees, and a second application starts with an empty store. **Upgrading:** an `imap-mcp-server` application created before this release ran with the shared `HOME`, so its accounts sit in `~/.imap-mcp`. It now uses an empty `~/.claude/kontor/apps/<resourceId>`, so run **Set up** again for each mail application. The old `~/.imap-mcp` is left in place; delete it once the accounts are set up again. If your user home cannot be determined, or is not an absolute path, each of those four fails instead of falling back to the shared `HOME`: a run does not start, and the setup, account lookup and refresh endpoints answer with an error (the refresh answers `502` with `tool catalogue: …` and records the error on the application). Adding or importing an application does not refresh its tools.
- One setup runs per application; starting a second replaces the first.
- It stops on **Done**, on fifteen minutes idle, after thirty minutes at most, and when the dashboard shuts down.
- Deleting the application stops a running setup and removes its home directory with everything the server stored there.
- **The setup page is reachable on your local network while it runs** — the panel says so for as long as the process lives. Click Done when you are finished.
- `POST /api/applications/{resourceId}/setup` answers the session, `GET` returns it, `DELETE` stops it. A server without a setup block answers `409`; a command that fails to start or never becomes ready answers `502` with the tail of its own stderr.

After a setup, `POST /api/applications/{resourceId}/accounts` asks the server which accounts it now knows and answers with the **variable names** those accounts need — `{"names": ["IMAP_MCP_ACCOUNT_WORK_IMAP_PASSWORD", …]}`. The accounts themselves are not part of the answer and nothing is stored: the panel renders one write-only password field per name, which you fill as any other secret. The names are built the way the server builds them, upper-casing the account name and replacing every character outside `A-Z0-9` with an underscore. This call reaches the server's own tool directly and consults no grant — an operator clicked it, no agent is involved.

**No grant is not an allow.** Pipeline runs are headless, so an ungranted tool is refused; the agent can ask through a permission request, and a human's approval is honoured for that task. Allow-all autonomy (`spec_gated`, `full`) does not allow application tools.

## Connect the dashboard to Claude

The fastest way to wire a Claude Code session to the dashboard's task tools is the one-command
method available in the key dialog.

### One-command setup (recommended)

1. Open **Settings → Access → MCP keys** in the dashboard.
2. Click **+ Add Key**, choose the **Developer** or **Admin** role, and click **Create Key**.
3. In the token-reveal dialog, find the **CLI command** block — it shows a ready-to-run command
   like:
   ```sh
   claude mcp add --scope user --transport http kontor \
     http://127.0.0.1:13120/api/mcp \
     --header "Authorization: Bearer mcp_<your-token>"
   ```
4. Click the copy button, then run the command in your terminal. It writes the MCP server config to
   `~/.claude.json` at user scope — every Claude Code session you open will auto-connect to the
   dashboard.

The `--scope user` flag makes the connection global (all sessions). To scope it to one project
only, replace `--scope user` with `--scope project` — this writes to the project's `.mcp.json`
instead.

> **Verify the exact `claude mcp add` flags for your Claude Code version** by running
> `claude mcp add --help`. The flags above match the HTTP-transport syntax (`--transport http`,
> `--scope <local|user|project>`, `--header`) as of Claude Code 2025. If a flag name differs, adapt
> accordingly and update this doc.

### Make the session controllable (`kontor live`)

The MCP connection above lets a session **report to** the dashboard (task tools, replies,
permission requests). To also **control** a session from the dashboard — answer its
AskUserQuestion prompts, inject prompts, drive it from the Terminal tab — start it with:

```sh
kontor live -- <your usual claude args>
```

`live` runs your normal, interactive Claude session (it proxies your real terminal, so you use it
exactly as before) but wraps it so the dashboard owns an input path to it: it auto-loads the
channel MCP and picks a transport automatically — inside/with tmux it uses the tmux pane, otherwise
a built-in pty broker (no tmux required). Either way the session becomes **live-injectable**: its
AskUserQuestion prompts surface as answerable cards in the needs-you band and Terminal tab, and you
can push prompts to it. Add `--yolo` to skip permission prompts.

Sessions the dashboard **spawns** for you already run this way. A plain `claude` you started
yourself (not via `live`, not in tmux) is monitor-only — the dashboard can see it but has no input
path. This cannot be retrofitted onto an already-running session (a session's terminal is owned at
launch); relaunch it via `kontor live` to make it controllable.

### Manual / JSON config alternative

If you prefer to manage the config file directly, add an entry to your `.mcp.json` (project-scoped)
or `~/.claude.json` (user-scoped):

```json
{
  "mcpServers": {
    "kontor": {
      "type": "http",
      "url": "http://127.0.0.1:13120/api/mcp",
      "headers": {
        "Authorization": "Bearer mcp_<your-token>"
      }
    }
  }
}
```

`.mcp.json` is gitignored to prevent accidental token commits. The JSON block is also available in
the key dialog's **JSON config** block for one-click copy.
