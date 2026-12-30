# Privacy Policy

**Kontor** is a local developer tool that runs entirely on your machine and binds exclusively to `127.0.0.1`. This document describes what data the tool reads, what it persists to disk, what (if anything) leaves your machine, and what it deliberately does not collect.

---

## 1. Data the Tool Reads

The dashboard reads the following data from your local filesystem at runtime. Nothing is transmitted unless you opt in to an integration described in section 3.

| Source | What is read | Why |
|---|---|---|
| `~/.claude/projects/{encoded_path}/*.jsonl` | Full Claude Code session transcripts — prompts, responses, tool calls, token counts | Real-time agent monitoring; finding the folder of a Remote Control session listed by claude.ai (by its ID or title, on this machine only) |
| `~/.claude/projects/{encoded_path}/{sessionId}/subagents/*.jsonl` | Subagent transcripts — token counts and timestamps are summed into the parent session | Insights cost and agent time |
| `~/.claude/usage-data/session-meta/*.json` | Session metadata — model, start time, token totals | Cost and status display |
| `~/.claude/sessions/{pid}.json` | Per-process record Claude Code writes: session ID, whether the session works or waits, and for what. The key files next to it are not read | Matching PIDs to sessions, status display |
| `ps`, `lsof` (macOS) / `/proc/<pid>/cwd` (Linux) | Running process list, working directories | Matching PIDs to session files |
| `ps ewww` (macOS) / `/proc/<pid>/environ` (Linux) | The environment block of monitored agent processes, read once per process scan. Only `CLAUDE_CONFIG_DIR` is extracted — nothing else is retained, logged, persisted, or transmitted. The whole block is read transiently because neither OS offers a single-variable read. | Resolving which config root a session's commands/skills load from, and attributing it to its configured spawner profile |
| Your login shell (macOS app only) | At launch the app runs `$SHELL -l -i -c` once (at most 5 s), which executes your shell's login and rc files, and reads only the `PATH` it prints. That `PATH` becomes the app's own and is inherited by every CLI it starts; it is not logged, persisted or sent anywhere | Finding `claude`, `gh`, `npx` and other CLIs that a Finder launch cannot see |
| `~/.claude/kontor-tasks.db` (`dashboard-tasks.db` on installations from before the rename) | Task pipeline state (see section 2) | Pipeline orchestration |
| Provider session logs (`~/.codex`, `~/.gemini`, `~/.junie`, `~/.pi/agent/sessions`, or the path from the provider's config-dir/env) | Local JSONL session logs of an enabled provider — tokens, model, cost | Monitoring Codex/Gemini/Junie/pi.dev agents (only when that provider is enabled) |
| Obsidian vault (Local REST API, once configured) | Note content read over HTTPS from the vault's Local REST API plugin, and (via the `obsidian_write` MCP tool) note content sent to it — `obsidian_delete` sends only the note's path, never content. The Know-how page receives full note bodies in the browser (`GET /api/obsidian/note`) | Seven production paths reach the vault, each gated through a `memory.Gate` before any request leaves the machine: (1) `POST /api/obsidian/index` reads and searches notes to build memory pointers (`obsidian.search`/`obsidian.read` plus `memory.write` for the pointer itself); (2) four MCP tools (`obsidian_read`, `obsidian_search`, `obsidian_write`, `obsidian_delete`) let a connected agent read, search, write, or delete a note directly, gated by the matching capability; (3) `GET /api/obsidian/graph` (hub, Know-how) lists each note's path, modification time, outgoing links and frontmatter `type` under `obsidian.vaultRoot`, no note body; (4) `GET /api/obsidian/note` (Know-how) returns one note's full body, only for a path the graph lists, after refusing an empty, absolute or `..` path, and reads it through the vault-root-confined client; (5) `GET /api/obsidian/references` pairs vault-relative note paths with the session ids that read or wrote them, taken from local session logs and kept only for notes the graph lists, so its one vault request is the graph; (6) `POST /api/obsidian/open` asks Obsidian to open a note the freshly rebuilt graph lists, sending only its path; (7) `GET /api/obsidian/search` (Know-how) sends the text you search for to the vault's own search and returns the passages found, only for notes the graph lists. Paths 3–7 authorize `memory.read` first and sit in the session-authenticated route group; `GET /api/obsidian/status` only checks reachability and reads no note. The vault client's `Read`/`Write`/`Search`/`Delete` methods themselves take no capability repos, so a future caller reaching them directly instead of through one of these paths would bypass the gate entirely |

**Obsidian is off until you configure it.** Set `obsidian.baseURL`, `obsidian.vaultRoot`, `obsidian.apiKey`, and `obsidian.tlsMode` under **Settings → Integrations → Obsidian**. All four apply as soon as they are saved, and the first three are a required trio — the integration stays off until `baseURL`, `vaultRoot`, and `apiKey` are all set, not just one or two of them; a half-set trio fails the server's boot instead of silently starting disabled. `obsidian.apiKey` is stored encrypted (AES-256-GCM via `internal/secretbox`) and reads back as `********` on every surface except the one accessor that decrypts it to build the client. To turn the integration back off, clear all three in the panel and save — an emptied API key field clears the stored key (the `********` sentinel is what means "leave unchanged"), and a cleared secret reads back as unset, not as the mask. See [`docs/guides/security.md`](docs/guides/security.md#obsidians-tls-trust-model) for the TLS trust model.

When a provider is enabled, the dashboard additionally performs a local `GET http://localhost:11434/api/tags` request to Ollama (when reachable) to classify local models and report them at $0 cost. This request stays on your machine; no data leaves it.

Custom provider descriptors placed in `KONTOR_PROVIDER_DIR` are trusted configuration: a descriptor's `configDir` and `sessionGlob` can direct the dashboard to read files anywhere your user account can access. Only add descriptors you trust, the same way you would trust any local config file.

**Important:** JSONL session files may contain sensitive information — API keys typed into prompts, file contents, credentials pasted during a session, or other PII. The dashboard does not sanitize or redact these files. The search in History reads them directly and shows the passage it found; it keeps the passages of the last search in memory and writes no copy or index to disk. You are responsible for protecting them using standard host-OS file permissions (e.g. `chmod 700 ~/.claude/projects/`).

---

## 2. Data the Tool Persists

All persistent data stays on your machine. No data is synced to a cloud service automatically.

### SQLite database (`~/.claude/kontor-tasks.db`, override via `KONTOR_DB_PATH`)

| Table | What is stored |
|---|---|
| `tasks`, `stage_runs` | Task definitions, stage outputs (LLM-generated text), audit entries, status history |
| `task_screenshots` | The newest picture of a task's running app, only for projects with a *Start command*. It shows whatever the app shows on that page. |
| `permission_requests` | Tool permission requests from spawned stage agents |
| `users` | GitHub user ID, login, and avatar URL (only when GitHub OAuth is configured) |
| `api_keys` | SHA-256 hashes of bearer tokens — never the plaintext token |
| `audit_events` | Pipeline and security events per task: stage transitions and failures, permission and capability decisions, live injections, plan/spec approvals and rejections, tasks marked done by hand (with the PR or commit reference you typed). Each row has an action, target and timestamp plus event metadata, which can include error messages. Who acted is stored only as an id: the user's id (`user_id`, the OAuth subject, or `local` in bypass mode) or the id of the calling MCP key — never a login or email address. |
| `outbound_mail` | Mails an agent asked to have sent: the draft's sender and recipients, the default Bcc of its mail account, subject and body as read from your mailbox, name, type, size and checksum of its attachments (the files themselves are kept only in a temporary directory while they are read or sent), its place there, who decided and when, a rejection note, the sent Message-ID or the error |
| `web_push_subscriptions` | Web-Push endpoint URLs and VAPID keys (see section 3) |
| `spawners`, `presets`, `remotes`, `refine` | User-configured pipeline settings |
| `mcp_applications` | MCP application definitions (command, arguments, non-secret environment, or address and headers; a header value written out instead of as `${NAME}` is stored in clear) and, per application, the IDs of the spawners and projects it is limited to (`allowed_spawners`, `allowed_projects`). Secret values are encrypted in a separate table. |
| `cloud_sessions` | One row per claude.ai cloud session you start or import in Fleet (a started session's title is the first line of its description, at most 120 characters; the description itself is not stored): the session ID, its URL, the ID of the spawner it is sent through, a title, its origin, the text of the last message you sent to it, up to its first 2,000 characters (earlier messages are overwritten, replies are never read), the time of that message, and the text of the last error, if any. The last error can quote the `claude` CLI's stderr: a short prefix (`claude <command> failed: `) plus at most 4096 bytes of cleaned stderr. It is stored for a failed send and for a failed sign-in check alike. **Remove from Kontor** (`DELETE /api/cloud-sessions/{id}`) deletes the row; the session on claude.ai is untouched. |
| `cloud_routines` | One row per claude.ai routine you add on Schedules (Preview features only): `id`, `created_at`, `updated_at`, a name, the fire URL, the ID of the spawner it runs under, and the routine's token as `token_ciphertext` and `token_nonce`. The token is encrypted with AES-256-GCM (secretbox) and decrypting it needs the server's secret key; no API returns it, only whether one is stored. A session a routine starts is stored in `cloud_sessions` like any other. Deleting the routine (`DELETE /api/cloud-routines/{id}`) deletes the row and the token; sessions it already started stay. |
| `agent_cost_trends` | One row per session for the Insights page: project, model, start and record time, cost (real from Claude Code's `cost-state` records, otherwise a token estimate), token counts, turns, lines changed, agent time, and a `title` — the first prompt, or a custom or AI title, whitespace-collapsed, secret-scrubbed and cut to at most 120 characters. Subagent usage is added to its parent session. Rows recorded before per-session tracking existed are marked `legacy` (estimates; no subagents, no agent time). Stored locally only; no API delete path (see below). |
| `agent_cost_days` | One row per session and local day: token counts, cost and agent time of that day. Together they add up to the session's `agent_cost_trends` row. A session imported before this table existed whose log is gone has a single row, on the day of its last activity. |
| `response_owners` | For each response in your session logs, its message ID and the ID of the session it counts for, so that a forked session does not count the responses it copied from its original again. No content. No API delete path (see below). |
| `cost_history` | Aggregated per-session token and cost data imported from JSONL files |
| `capabilities` | The permission catalogue — one row per grantable capability (a Claude Code tool name, or a coarser named action such as `memory.read`/`memory.write`) with its class and which enforcement points may apply it. Seeded on boot from the built-in tool list plus a small fixed set of non-tool actions; no user content. |
| `grants` | Capability grants bound to a context (global, project, task, routine, or agent session): pattern, mode (allow/deny/ask), optional expiry and rate limit, and who granted or revoked it. Existing `task_permissions` and `permission_presets` rows are backfilled into this table on boot (`granted_by = "migration:legacy"`). Also created and revoked in Settings › Access › Grants, over `/api/grants`, with the `kontor grants` CLI, and by your answers to permission requests for application tools; a revoked grant's row is kept (tombstoned via `revoked_at`/`revoked_by`), not deleted, so revoking a grant does not remove data. |
| `grant_usages` | Timestamps of successful uses of a rate-limited grant, counted toward that grant's limit. No call content — only the grant id and when it was used. |
| Memory spaces (`resource` rows, `kind = "memory_space"`) | A memory space's identity: slug, display name, and scope (global/project/application). Not a separate table — a space is one row in the same `resource` table used for plugins, routines, and applications. No entry content is stored here. |
| `memory_entries` | Facts, preferences, and lessons written by agents (via the `memory_write` MCP tool) or you (via `POST /api/memory/entries`): a short `summary` (what gets pushed into a spawn's prompt, see below) and a full `content` (retrievable on demand), plus `kind`, `source_kind`/`source_ref`, `confidence`, a validity window, and an optional `user_id`. When Obsidian is configured (see section 1), an on-demand indexing pass (**Settings → Integrations → Obsidian → Index now**, or `POST /api/obsidian/index`) writes rows here too, of `kind = "pointer"`: `summary` is the note's first line (capped at 200 characters) and `content` is the note's path relative to the configured `VaultRoot` — **never the note's body**. The vault stays the content; memory only ever holds a pointer into it. Both `summary` and `content` are sanitized before being written — invisible/control characters (e.g. bidi overrides) are stripped, then known secret patterns (API keys, tokens, PEM blocks, JWTs, and similar) are redacted to `[REDACTED]`. This is a best-effort, pattern-based scrub, not a guarantee that no sensitive text survives it. The two fields are sanitized asymmetrically: `summary` is also collapsed to a single line, since it is concatenated into a prompt and must never be able to forge a section boundary there; `content` keeps its original line structure (code blocks, PEM bodies, numbered steps) intact. |
| `memory_injections` | An audit record of what memory was offered to a stage's spawn: the stage-run id, which entry ids were selected, the character budget, how many characters were used, and how many candidates existed. No entry content — only ids and counts. |

### Application home directories (`~/.claude/kontor/apps/<resourceId>`)

An MCP application whose preset isolates its home (today `imap-mcp-server`) runs with this directory as its `HOME`, created with mode `0700`. It holds whatever the server itself stores there; for `imap-mcp-server` that is its account list, the stored passwords and the key that protects them, under `.imap-mcp`. Kontor does not read these files. The directory is removed when you delete the application. Anyone who can run commands as your OS user can still read it.

### Hooks secret

Set via the `KONTOR_HOOKS_SECRET` environment variable. The secret is **always required** — if you do not set it explicitly, one is auto-generated and persisted on first boot (see `config.Load`). `hooks.New` panics at startup if a secret cannot be supplied, so there is no unauthenticated hook path.

### Pairing secret

`~/.claude/kontor-pairing-secret` (mode `0600`, generated on first boot) proves that a browser was opened by you, so that it may answer permission prompts without a login. It never leaves your machine; a paired browser keeps a key derived from it in its IndexedDB, valid for a year, and sends only one-time proofs made with it. Deleting the file ends every pairing.

### VAPID private key

The VAPID private key used for Web-Push is stored in the SQLite database under a configuration key. It never leaves your machine unless you explicitly copy it. Treat database access as equivalent to key access.

### Retention & deletion

Most persisted data has **no automatic expiry** — rows live until you delete them via the paths below. Memory is the one exception, and it needs a more careful description than "delete": `DELETE /api/memory/entries/{id}` does not remove the row. It sets the entry's `valid_until` to the current time (`server/internal/db/repo/memory_repo.go`, `ExpireEntry`), which hides the entry from future retrieval but leaves its `summary`/`content` in the database indefinitely. Nothing runs on a schedule to expire an entry by age — expiry only happens when a caller with a `memory.write` grant makes that call. `PATCH /api/memory/entries/{id}` behaves the same way for the opposite reason: it marks an entry superseded rather than removing it, so the chain of what replaced what survives as an audit trail. Concrete deletion paths:

| Data | How to delete |
|---|---|
| `users` (account record) | `DELETE /api/me` — permanently removes the authenticated user's account (GDPR right-to-erasure; `server/internal/api/auth/handler.go`, `DeleteMe`). |
| `tasks` + their `stage_runs`, `permission_requests`, `task_screenshots` | `DELETE /api/tasks/{id}` — deletes the task and cascades its stage history and its picture. |
| `web_push_subscriptions` | Switch off *In this browser* under Settings › General › Notifications, which deletes the row of that browser, or delete the row. |
| `audit_events`, `agent_cost_trends`, `agent_cost_days`, `response_owners` | **No API delete path.** Prune manually with a SQLite client (e.g. `DELETE FROM audit_events;`) or delete the entire database file at `KONTOR_DB_PATH` (default `~/.claude/kontor-tasks.db`, or `dashboard-tasks.db` on installations from before the rename). |
| `memory_entries`, `memory_injections`, and memory spaces (`resource` rows) | **No delete path of any kind exists today**, not even the manual-prune kind above. `DELETE`/`PATCH /api/memory/entries/{id}` mark a row expired or superseded (see above) but never remove it, and there is no path at all for a memory space or an injection record. A future deletion path for a space must first refuse while any `memory_entries` still reference it — `memory_entry.space_id` is a loose string with no foreign key, so deleting the space row out from under existing entries would silently orphan them instead of failing loudly (`CreateSpace`'s own comment in `memory_repo.go` records this constraint). Until such a path exists, the only way to remove memory content is to delete the entire database file, which erases everything else in it too. |

To erase everything at once, stop the dashboard and delete the database file at `KONTOR_DB_PATH`. Filesystem-derived monitoring data (the JSONL session logs under `~/.claude/projects/`) is never written by the dashboard — delete those files directly if needed.

---

## 3. Data That Leaves the Machine

### Update check (on by default)

Once a day Kontor asks `api.github.com` (US) for the latest release of `lx-wnk/kontor`. The request carries your IP address and a `User-Agent: kontor/<version>` header, nothing else. Turn it off with **Check for updates** under Settings › Advanced › Raw keys (`updates.check`); the **Check now** button in Settings › General › Updates still asks when you press it. A source build never asks on its own. With **Beta: release candidates** on (`updates.prerelease`, off by default) the check asks for the list of recent releases (`/releases`) instead of the latest one (`/releases/latest`); the request carries the same data. Installing an update (one-liner copies and the macOS app), which only happens when you press **Update and restart**, downloads the release archive and `checksums.txt` from `github.com`, which forwards to GitHub's download servers. These requests carry the same data. **Transfer basis:** GitHub Inc. is a US entity covered by the EU–US Data Privacy Framework (DPF).

None of the integrations below are active by default. Data only leaves your machine through them when you explicitly configure and enable them.

### GitHub OAuth plugin (if configured)

- OAuth flow redirects your browser to `github.com` (US). GitHub's privacy policy applies.
- Scope requested: `read:user` only.
- The access token is used once to fetch your GitHub user ID, login name, and avatar URL, then discarded. It is never stored.
- Only the GitHub user ID, login, and avatar URL are persisted locally (in the `users` table).
- **Transfer basis:** GitHub Inc. is a US entity covered by the EU–US Data Privacy Framework (DPF).

### New mails as tasks

- Off until you add a rule for a mailbox under **Settings → Integrations → New tasks**. Kontor then reads the rule's folder every five minutes through the mail server you set up as an MCP application (`imap-mcp-server`), which connects to your mail provider.
- Sender and subject of new mails are read to apply the rule. Only a mail that matches is stored, as a task with its sender, subject and text, without attachments. Kontor does not mark it as read or change anything in the mailbox.
- The task stays until you delete it, also after you removed the rule or the mail. Its text goes to the model provider of your agents once you start the task.

### Web-Push notifications (VAPID)

- If you subscribe to browser push notifications, your browser generates a push endpoint URL (hosted by Mozilla Autopush, Google FCM, or Apple APNs depending on your browser) and sends it to the dashboard.
- This endpoint URL is stored locally in the SQLite database. For each new item of the events you picked under Settings › General › Notifications, Kontor sends the push service of every registered browser an encrypted message with the text listed under "Webhook notifications" below. The push service cannot read it, but sees your IP address and the time. It keeps an undelivered message for up to one hour.
- Push endpoint URLs are device-specific and qualify as pseudonymous personal data under GDPR.
- **Retention:** Push subscriptions persist until you unsubscribe in the browser or delete the database row. There is no automatic expiry — delete entries manually if no longer needed.
- **Transfer basis:** Mozilla (IE/EU entity), Google LLC (US, DPF), Apple Inc. (US, DPF).

### LLM adapters (OpenAI / Ollama / Anthropic / custom)

**OpenAI** — If you configure an OpenAI-backed spawner, stage agent prompts (including task descriptions and stage outputs) are sent to `api.openai.com` (US). **Transfer basis:** OpenAI Inc. is a US entity covered by the EU–US Data Privacy Framework (DPF).

**Ollama** — Defaults to `http://localhost:11434`; in the default configuration no data leaves the machine. If you configure a remote `base_url`, full stage-agent prompts (task descriptions, stage outputs, possibly source-code excerpts) are sent to that host. You are responsible for that host's data-residency and applicable transfer basis.

**Anthropic** — If you configure an `anthropic` spawner (`adapter_type: "anthropic"`), stage-agent prompts (task descriptions, stage outputs, and possibly source-code excerpts) are sent to `api.anthropic.com` (US) via the `anthropic-spawner` binary, which reads the `ANTHROPIC_API_KEY` environment variable from the server process. **Transfer basis:** Anthropic PBC is a US entity covered by the EU–US Data Privacy Framework (DPF) where applicable.

**ACP** — An `acp` spawner without its own `command` downloads the pinned `claude-agent-acp` release archive from `github.com` (GitHub release assets) on first use. The request carries nothing but the archive URL; GitHub sees your IP address. The agent then runs Claude Code under your local Claude login, so stage prompts go to Anthropic exactly as with the `claude` adapter.

**Memory content in a stage prompt:** every one of the three bullets above says "stage agent prompts" leave the machine when a remote adapter is configured. As of the memory store (section 2), that prompt can include up to 2,000 characters of ranked memory-entry summaries — text you or an agent previously wrote into the memory store — appended to the stage's own instructions before the spawn happens. This travels to whichever provider that stage's spawner targets, under the same transfer basis named above; it never goes anywhere on its own, and a stage run against a local adapter (default Ollama, or no adapter at all) keeps that memory content on your machine like everything else in the prompt.

### Office365 OAuth plugin (if configured)

- If you configure the Office365 OAuth plugin, the OAuth flow redirects your browser to Microsoft identity endpoints. Data residency depends on your Microsoft tenant region; DPF applies for US-based tenants.
- **Scopes requested:** `openid profile email User.Read` (always). `GroupMember.Read.All` is added when `OFFICE365_ALLOWED_GROUP_ID` is set to gate access to a specific Azure AD group.
- When `GroupMember.Read.All` is requested, the plugin calls `/me/memberOf` on Microsoft Graph and reads the signed-in user's Azure AD group memberships to check for the required group ID. Group IDs are used only to evaluate membership in memory and are **not persisted**.
- The user's `UserPrincipalName` (an email address) is persisted as `login` in the `users` table, alongside the Microsoft user ID and display name. The access token is used once and then discarded — it is never stored.
- **What is persisted:** Microsoft user ID, UserPrincipalName (email address as `login`), and display name — in the `users` table. No group IDs are stored.

### Webhook notifications

Off by default. When you switch on *Webhook* under Settings › General › Notifications, Kontor sends one `POST` request to the URL you saved for each new item of the events you picked (several items at once become one summary), and one when you press *Send a test*. If the endpoint does not answer in time or reports an error on its side, Kontor sends the request once more, so it can arrive twice.

- **What is sent:** the event (`needs_you`, `task_failed`, `task_finished`, `summary` or `test`), a fixed title such as "Permission needed", the title of the task, the name of the project folder or the capability asked for, at most one tool name such as `Bash`, and the address of your local dashboard (`http://127.0.0.1:<port>/`). You write task titles yourself, and agents that create tasks write them too, so a title can hold whatever was put into it.
- **What is not sent:** prompts, questions, command lines, file contents, file paths.
- **To whom:** the operator of that URL, who also sees your IP address. You are responsible for that endpoint's data handling and transfer basis. Kontor refuses private and local addresses and does not follow redirects.
- **What is stored:** the URL in clear text and the optional signing secret encrypted, both in the SQLite database. The result of the last delivery is kept in memory only.

Notifications *On this computer* are handed to the operating system (by the macOS app itself, else by `osascript` or `notify-send`) with the same text and leave the machine only if your desktop forwards notifications. Kontor sends no e-mail.

### Calendar links

- Nothing is fetched until you add a link in Settings › Integrations › Calendar. Kontor then requests it when you look at the Zentrale, at most every ten minutes.
- **What is sent:** the request for the link itself. The provider of the calendar sees your IP address and the user agent `Kontor`.
- **What is stored:** the links and their names, encrypted, in the SQLite database. Appointments are held in memory only.

The calendars of your Mac are read through macOS inside the Kontor app, after you allowed it, and are not stored. Of these, Kontor stores whether they are on and the IDs of the calendars you hid.

### Cloud sessions (`claude` CLI)

- When you start a cloud session in **Fleet**, Kontor runs `claude --cloud "<description>"` under the spawner's Claude account, in a project folder you stored in Kontor. The CLI sends the description to Anthropic. By default the cloud session clones the folder's GitHub remote at its current branch; if the folder has no GitHub remote or the repo is not connected to the Claude GitHub App, the CLI instead bundles and uploads the local repository (the history of all branches plus uncommitted changes to tracked files; on macOS and Linux it leaves out uncommitted changes to `.env`, `*.tfvars`, `id_rsa`, `*.pem` and LFS files). Kontor does not choose between the two, so either the repo and branch or that local repository reach Anthropic. Unlike a message, the description is passed in the CLI's arguments, so other local users can see it in the process list while the CLI runs (up to 90 s).
- When you send a message to a cloud session in **Fleet**, Kontor runs `claude -p --cloud <session id> --output-format json` under the Claude account of the session's spawner and passes the message text on stdin. The CLI sends the text to Anthropic over your claude.ai login, so sending a message makes no request from Kontor itself.
- To list the cloud sessions of an account (listed in **Fleet**), Kontor runs `claude -p --input-format stream-json --output-format stream-json --verbose --strict-mcp-config --no-session-persistence --setting-sources ""` under that account and sends it only control requests, never a prompt; the CLI asks Anthropic for the account's sessions over your claude.ai login. Kontor keeps the ID, title, status words, repository, branch, model and timestamps of each session in memory for 30 seconds and stores nothing; the session summaries in the CLI's answer are dropped as it is read.
- Kontor never reads or stores the OAuth token of that login. The CLI starts with an allow-listed environment only: `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `TMPDIR`, `TZ`, `TERM`, `LANG`, `LC_*`, `CLAUDE_CONFIG_DIR`, the proxy variables and `SSL_CERT_FILE`, `SSL_CERT_DIR`, `NODE_EXTRA_CA_CERTS`. Every other variable, including all `ANTHROPIC_*` and all other `CLAUDE_*` variables, is dropped, so a key or token in the server's environment is not used or forwarded. `TZ`, every `LC_*` except `LC_ALL`/`LC_CTYPE`, and the proxy and CA variables reach the CLI only from the spawner's own environment; the server's values for them are not forwarded. A spawner without `CLAUDE_CONFIG_DIR` uses the server's explicit config dir when one is set, else the default account.
- The sign-in status of each account comes from `claude auth status --json`. Kontor keeps only `loggedIn`, `authMethod`, `apiProvider` and `subscriptionType`, in memory for 60 seconds; the email address and organisation fields in that output are not decoded.
- The last message and the last error of each session are persisted locally (see section 2). Removing a session from Kontor does not remove it, or the message, from claude.ai.
- **Transfer basis:** Anthropic PBC is a US entity covered by the EU–US Data Privacy Framework (DPF) where applicable.

### Cloud routines (`api.anthropic.com`)

- Only when **Preview features** is on (Settings; off by default). While it is off, the routine routes answer 404 and nothing is sent.
- When you fire a routine on **Schedules**, Kontor itself (not the `claude` CLI) sends one HTTPS POST to the routine's stored fire URL, which must be `https://api.anthropic.com/v1/claude_code/routines/trig_<id>/fire`. The request carries the routine's token as a bearer `Authorization` header, the `anthropic-beta`, `anthropic-version` and `Content-Type` headers, the Go HTTP client's default `User-Agent` and `Accept-Encoding`, and a JSON body holding the optional text you typed (`{"text": "…"}`; empty when you typed none). Redirects are not followed.
- Anthropic's reply is used for the new session's ID only; Kontor stores a claude.ai session URL it builds from that ID. On an error, the upstream status and at most 4096 bytes of the reply body, with the token redacted, are shown to you and are not stored.
- The token is stored encrypted at rest (see section 2). It is decrypted in memory for the call.
- **Transfer basis:** Anthropic PBC is a US entity covered by the EU–US Data Privacy Framework (DPF) where applicable.

### Pull requests of tasks (`gh` and `git`)

- Used with the GitHub CLI you logged in yourself; Kontor passes no token of its own
- **Open pull request** and **Push update** push the task's branch to `origin` and send the pull request's title and text to GitHub. With `git.allowPush` on, or *Open automatically* chosen for the project, a finished task does this by itself
- Opening a task that has a pull request asks GitHub for its state and checks, again every 30 seconds while checks run
- For a pull request whose merge you approved, Kontor asks GitHub every minute for its state, checks, reviews and comments, and sends the merge. Only in projects where *Merge pull requests on GitHub* is chosen
- Where the pipeline may push, Kontor also asks GitHub every five minutes for the state, checks, reviews and comments of the open pull requests of finished tasks. Failed logs and comments of the repository's owner, members and collaborators, with their GitHub names, go to the task's agent and are stored with its run. Turn it off with `git.followPullRequests`
- **Request changes** on such a task fetches its branch from `origin`
- **Send failing checks to the agent** downloads excerpts of the checks' logs and puts them, with known secrets masked, into the agent's prompt, so they reach the agent's model provider

### MCP applications reached over HTTP (if configured)

- **Refresh tool list** and every run that has such an application connect to the address you entered and send the headers you set, with their secrets filled in. In a run it is Claude Code that connects, and it sends what the agent passes to the server's tools.
- Kontor stores the tool list, or the error, that the server answers with. What the server does with the data is up to its operator.

### Issue-tracker import (Jira / GitHub)

- If you paste a GitHub or Jira issue reference into the **Import from issue** field and click **Fetch**, the dashboard sends the configured GitHub personal-access token, or the account email and API token of one Jira connection, together with the issue reference, to `api.github.com` or to the address of that Jira connection. A Jira link only goes to a connection of the same site; if a key fits several connections, nothing is sent until you choose one. Linking a task to a ticket, in the form or in the task's Details, sends the same request.
- While the **Tickets** page is open, Kontor asks every Jira connection for its open tickets: when the page opens, when you change the filter or the search, and on **Refresh**. That request holds the account email, the API token and the words you search for. The list is not stored.
- With a rule for new Jira tickets (**Settings → Integrations → New tasks**), Kontor also asks that connection every five minutes, with the same credentials, for tickets changed since the last check. Each new one is stored as a task: title, description and link.
- **Writing to tickets is off by default.** If you turn on *Tickets* for a project, Kontor writes to the tickets its tasks are linked to without another click: fixed comments with the link of the pull request or the ID of the merge commit and, if you choose that, the ticket's status. Before it writes, it reads the ticket's status and latest comments; it stores none of that. Whoever can read the ticket can read these comments, under the name of the account whose token you entered.
- The response (issue title, body, URL, labels) is pulled into the local task description — this content may include personal data of third parties (e.g. issue reporters or commenters quoted in the body).
- Tokens are stored encrypted at rest (AES-GCM secretbox) in the SQLite database and never shown again in the settings UI (**Settings → Integrations → Tracker**). Removing a Jira connection deletes its token.
- **Transfer basis:** GitHub Inc. is a US entity covered by the EU–US Data Privacy Framework (DPF). Jira Cloud's transfer basis depends on your Atlassian tenant's data-residency region — you are responsible for confirming it meets your compliance requirements.

### Remote dashboard proxy

- If you configure remote instances, the local dashboard acts as a proxy and aggregates session data from those instances over your network.
- No data flows to a third-party service — only between self-hosted instances you control.
- **Security requirement:** Remote instances must be reachable only via a VPN or SSH tunnel. Never bind a remote instance to `0.0.0.0` on an untrusted network. The local dashboard logs a security warning if a non-loopback bind address is detected.

---

## 4. What Is NOT Collected

The following is explicitly absent from the codebase and has been grep-verified during an audit (2026-07-12):

- No telemetry or usage analytics
- No phone-home pings other than the update check in section 3, which you can turn off
- No Sentry, Datadog, or error reporting services
- No third-party analytics pixels or tracking scripts
- No advertising identifiers
- No background sync to any cloud service

Apart from the update check and the pull requests of tasks, the dashboard makes no outbound network connections unless you configure an integration in section 3 — this now explicitly includes the issue-tracker import feature (GitHub / Jira), which is opt-in and only triggered when you fetch or link an issue, open the Tickets page, add a rule for new tasks or let a project report back to its tickets.

---

## 5. Multi-User and Multi-Machine Responsibilities

### Multi-user machines

If you run this dashboard on a shared machine (e.g. a shared CI runner or team server) and other users can access it, you are acting as a **data controller** under GDPR for any personal data processed on their behalf. You must:

- Inform those users about the data practices described in sections 1–3.
- Set up a login with an [auth plugin](docs/plugin-guide.md#run-an-auth-plugin) to enforce per-user authentication. Without one, any process with access to `127.0.0.1:13120` has full dashboard access.
- Ensure appropriate access controls on the SQLite database file.

### Multi-machine mode

When you add remote instances to aggregate agents across machines:

- Session data (transcripts, tokens, costs) from remote instances is fetched and displayed locally.
- Remote instances must only be reachable via a VPN or SSH tunnel — never via a public IP or by binding to `0.0.0.0`.
- Each remote instance operator is independently responsible for the data practices described in this document.

---

## Questions

This is an open-source tool (MIT license). If you have questions about data handling, open an issue in the repository or inspect the source code directly — the relevant files are `server/internal/parser/`, `server/internal/merger/`, `server/internal/memory/`, `server/internal/api/`, and the plugin directories.
