# Controlling & Spawning Agents

## Controlling running agents

Agents spawned from the dashboard get the `dashboard-channel` MCP server automatically. When a channel is active, a green **CH** badge appears in the agent table. Open the agent modal to send follow-up messages, send `/btw` interrupts, and view replies.

For agents started **manually** outside the dashboard, inject the channel binary yourself:

```bash
claude --mcp-config '{"mcpServers":{"dashboard-channel":{"command":"/path/to/bin/dashboard-channel"}}}'
```

Use the built-in `kontor live` command, which loads the channel MCP automatically and selects the best transport (tmux if available, pty broker otherwise):

```bash
kontor live
kontor live --resume <session-id>
kontor live --yolo   # adds --dangerously-skip-permissions
```

### Interrupting and stopping

The agent's panel in Fleet and the agent dialog carry both controls. They cover Claude sessions that
run on this machine, also ones you started by hand; a session on another machine or in the cloud has neither.

- **Interrupt** presses `Esc` in the session's terminal: the current turn ends, the session stays. It shows
  while the session works and Kontor can type into it (`kontor live`, sessions started from Kontor, tmux).
  Elsewhere press `Esc` in its terminal yourself. If Claude had not answered yet, it puts your prompt back
  into its input box; Kontor then empties the box (up to about 50 lines), so that your next message is not sent
  together with it.
  `Ctrl+Y` in the terminal brings the text back, also a draft you had typed there. An older Claude Code that
  does not report whether it works keeps the text in the box. In vim mode the first `Esc` only leaves insert
  mode: Kontor says that the session is still working, interrupt it again.
- **Stop** ends the session's process with `SIGTERM`, after asking once. The conversation is kept and can be
  resumed from **History**. A session that is still running five seconds later is reported as such; Kontor
  sends nothing stronger, so end it in its terminal. End a background session (`claude --bg`) with
  `claude stop <id>`.

Both refuse when Kontor cannot tell for sure which session a process runs, for example an old Claude Code
without a record of its own in a folder with several sessions. Use the session's terminal then.

An agent that works on a pipeline task offers **Cancel task** instead, because the pipeline takes an agent that
just disappears for a crash. The Kontor session is ended with its own **End** button.

## Spawning new agents

Click **"+ New Agent"** in the header to open the spawn dialog.

| Field | Required | Description |
|---|---|---|
| Prompt | Yes | What the agent should do |
| Working Directory | Yes | Project path the agent runs in |
| Model | No | e.g. `claude-opus-5-6`, `claude-sonnet-5-6`, `claude-haiku-5-5` |
| System Prompt | No | Custom system instructions |
| Enable Channel | No | Dashboard control channel (default: on) |

Spawned agents run **detached** — they survive dashboard restarts and appear in the table within ~3 seconds.

## Slash commands

Typing `/` in the prompt input opens a menu with two kinds of command.

**Dashboard commands** are executed by the dashboard itself against its own API — the agent never
sees them:

| Command | Arguments | Needs a linked task |
| --- | --- | --- |
| `/spawn` | `<slug> <description>` | no |
| `/grant` | `<toolName>` | yes |
| `/cancel` | — | yes |
| `/retry` | — | yes |
| `/promote` | — | yes |
| `/help` | — | no |

**Session commands** are everything the connected Claude session itself knows — its built-ins, your
`~/.claude/commands`, project commands, plugin commands, and every installed skill (each skill is
typeable as `/<name>`). They are discovered per session via `GET /api/slash-commands` and forwarded
to the agent verbatim, so what works is whatever that session supports.

Claude's own built-in commands are the one group the dashboard cannot discover — the CLI exposes no
machine-readable listing, so they are curated per version (`CuratedBuiltinsVersion`). When a session
reports a different version, the menu says so on every `/` query — including one that matches no
command at all, which is the case the note exists for: a command missing from the list may still
work if you type it in full. Re-curating means checking both directions — the CLI binary ships a "Recently
changed surfaces" document naming removed and renamed commands, while additions have to come from
the release notes.

Each entry shows its argument template next to the name, read from the command file's
`argument-hint:` frontmatter — `/branch-review` displays `[base-branch] [--apply-fixes]`, for
example. Commands without that key show no template; built-ins never carry one, since they have no
file on disk to read it from.

That template is file content, and the file may belong to an installed plugin rather than to you, so
it is sanitised server-side before it reaches the API: a value that is not valid UTF-8 is dropped,
control characters and Unicode bidi overrides are stripped, and the hint is capped at 120
characters. The menu clips it to 60 characters for display and shows the full value on hover. Treat
a hint as what the command's author suggests you type, not as advice from the dashboard.

## How a session's status is known

Claude Code writes a small record per running process, `sessions/<pid>.json` in its config directory, and
updates it the moment its state changes. Kontor reads it with every scan (every 3 seconds) and shows:

| Claude Code reports | Kontor shows |
| --- | --- |
| A turn is running, also a long tool call or a background subagent | *Working*, however long it lasts |
| A permission prompt, also one of a subagent | *Waits for a permission*, and an item in the needs-you list |
| A question (`AskUserQuestion`) | *Waits for an answer*, and an item in the needs-you list |
| Any other dialog, such as `/model` or a sandbox request | *Waits in the terminal*, and an item in the needs-you list |
| The turn is over, also while a background command it started still runs | The session is yours to continue |

A session open in two terminals has one row. It shows the terminal that waits for you, else the one at
work, else the one opened last. If both wait, the other prompt shows up once the first is answered.

The item goes away with the first scan after you answered. The file is not a documented interface of
Claude Code. When it is missing or says something Kontor does not know (an old Claude Code, another agent
CLI), Kontor guesses as before: from the age of the last log line (active under 30 seconds, quiet under
5 minutes, then idle), and it learns of a permission prompt only from the `Notification` hook, about
6 seconds late and for at most 15 minutes.

## Permissions

Stage agents run with an allow-list derived from `task_permissions` rows. Grants flow through a single validated path (`bulkGrantPermissions`) checked against an allow-list and a dangerous-bash block-list. Permission templates provide quick presets: `feature_implementation`, `research_only`, `test_only`, `review_only`.

Spawned agents request anything missing via the channel's `request_permission` MCP tool — prefer the bulk form so the user grants everything as one batch decision. The full self-service flow is documented in [`.agent-context/permissions.md`](../../.agent-context/permissions.md).

### Answering a permission prompt from the dashboard

By default a session that needs approval stops and asks in its own terminal, and
the dashboard can only watch. The **permission bridge** moves that decision into
the dashboard for any session — including ones you started by hand — by
registering two Claude Code hooks:

```bash
kontor hooks install
```

Or, without a terminal: **Settings › Integrations › Claude Code hooks › Install hooks** does the
same and shows whether the installed hooks are current.

That writes the hook script to `~/.claude/dashboard-hooks/` (mode `0700`,
extracted from the binary — nothing needs to stay in a checkout) and registers a
`PreToolUse` and a `Notification` entry in `~/.claude/settings.json` (or
`$CLAUDE_CONFIG_DIR/settings.json`). Existing hooks are kept; re-running the
command rewrites the script and repairs the registered path if the binary moved.
Settings are read when a session starts, so restart anything already running.
`kontor hooks uninstall` removes the entries that point at that script
and leaves every other hook alone.

`docs/hooks-setup.md` describes registering hooks by hand for the notification
receiver — that is a separate mechanism. `hooks install` manages only the two
entries it wrote — the ones running the script out of `~/.claude/dashboard-hooks/`
— and preserves whatever else is in the file. An entry running your own copy of
the same script from somewhere else is left alone: install refuses rather than
replacing it, and uninstall names it on stderr rather than deleting it.

**Then arm the sessions you want intercepted.** Nothing is held by default: the
`PreToolUse` hook fires *before* Claude Code decides whether to prompt at all, so
holding every call would stall every session on the machine. Click the lock on an
agent's card, or **Intercept next** on a card whose prompt already reached its
terminal. Arming lasts 30 minutes per session.

With it installed:

- Claude Code calls the hook **before** it draws its own prompt. The dashboard
  holds that call open for 25 seconds and shows **Allow** / **Deny** on the
  agent's card in the needs-you band.
- Answering there releases the run immediately. The terminal never prompts.
- If nobody answers in time, the hold lapses and the session falls back to
  asking in its terminal exactly as it does without the bridge — the card then
  reads **Waits for a permission** until the prompt is answered. With a Claude
  Code that does not report its status, that is up to 15 minutes, answered or not
  (see [How a session's status is known](#how-a-sessions-status-is-known)).
- The standing rule for future runs is offered beside that only when the bridge
  can name the call the prompt is about, which it can when it held that call.
  The terminal notice fires once when a prompt opens and never when it is
  answered, and the trail's own pending tool call is reconstructed separately —
  so without a name, the rule would be written for whichever tool the trail
  happens to show, not the one on screen.

**Questions are answered the same way.** The `PreToolUse` entry also covers
`AskUserQuestion`. For an armed session the dashboard holds that call for up to
590 seconds and shows the questions as an answer card in the needs-you list. Your
answer goes back to Claude Code as the tool's answers, so the terminal never
opens its question screen. **Skip** tells the agent you declined to answer.
Unanswered, the hold lapses and the session asks in its terminal as before. An
installation from before this change registered the entry without
`AskUserQuestion`; Settings › Integrations › Claude Code hooks then reads *Installed by an
older version* — click **Update hooks** (or re-run `kontor hooks install`) and
restart the session.

**Your own deny rules stay the floor.** A hook answering "allow" short-circuits
Claude Code's permission evaluation entirely, deny rules included — so the bridge
checks them first. When a held call is covered by a `permissions.deny` entry in
your user or project `settings.json`, the card shows the rule instead of an
**Allow** button and only **Deny** is offered. The server refuses an allow for
such a call regardless of what the client sends. A rule shape the bridge cannot
parse is treated as a match: it declines to offer rather than release something
it did not understand.

**Under `auth.mode=none` the bridge answers questions only.** That mode
drops JWT, leaving loopback and an `Origin` header any non-browser process sets
for itself — so "a human decided" would reduce to "any local process decided",
while a hook allow short-circuits Claude Code's own evaluation. The respond
endpoint is therefore not mounted and no tool call is held: permission prompts
stay in the session's terminal, and the dashboard still reports that one is
waiting there. Arming still works, for `AskUserQuestion` alone: an answer there
does what typing it in the terminal does, the same reach
`/api/agents/{pid}/answer-question` already has in that mode.

The lapse is the important property: the hook answers "no decision", never
"allow". A dashboard that is stopped, slow, or unreachable, a missing secret, a
machine without `curl` — every one of those paths degrades to the behaviour you
have today. Nothing is approved because something failed.

The hook authenticates with the secret in `~/.claude/kontor-hooks-secret`
(mode `0600`, generated on first boot). It is deliberately not written into
`settings.json`, which is a file people share and check in.

Why hooks rather than ACP or the MCP endpoint: both of those are established
when a session **starts**, so they cannot reach a session that is already
running or one launched outside the dashboard. Hooks are ambient configuration —
a file, not a handshake — which is what makes a foreign terminal session
reachable at all.
