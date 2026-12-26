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

## Permissions

Stage agents run with an allow-list derived from `task_permissions` rows. Grants flow through a single validated path (`bulkGrantPermissions`) checked against an allow-list and a dangerous-bash block-list. Permission templates provide quick presets: `feature_implementation`, `research_only`, `test_only`, `review_only`.

Spawned agents request anything missing via the channel's `request_permission` MCP tool — prefer the bulk form so the user grants everything as one batch decision. The full self-service flow is documented in [`.agent-context/permissions.md`](../../.agent-context/permissions.md).

### Answering a permission prompt from the dashboard

By default a session that needs approval stops and asks in its own terminal, and
the dashboard can only watch. The **permission bridge** shows that prompt in the
dashboard as well, for any session — including ones you started by hand — by
registering two Claude Code hooks:

```bash
kontor hooks install
```

Or, without a terminal: **Settings › Integrations › Claude Code hooks › Install hooks** does the
same and shows whether the installed hooks are current.

That writes the hook script to `~/.claude/kontor-hooks/` (mode `0700`,
extracted from the binary — nothing needs to stay in a checkout) and registers a
`PermissionRequest` and a `Notification` entry in `~/.claude/settings.json` (or
`$CLAUDE_CONFIG_DIR/settings.json`). Existing hooks are kept; re-running the
command rewrites the script and repairs the registered path if the binary moved.
Settings are read when a session starts, so restart anything already running.
`kontor hooks uninstall` removes the entries that point at that script
and leaves every other hook alone.

An installation from before 0.4.0-rc.4 registered a `PreToolUse` entry instead.
**Settings › Integrations › Claude Code hooks** then reads *Installed by an older version* —
click **Update hooks** (or re-run `kontor hooks install`), which replaces that
entry, and restart the sessions. Until then their prompts stay in the terminal.

`docs/hooks-setup.md` describes registering hooks by hand for the notification
receiver — that is a separate mechanism. `hooks install` manages only the
entries it wrote and preserves whatever else is in the file. An entry running
your own copy of the same script from somewhere else is left alone: install
refuses rather than replacing it, and uninstall names it on stderr rather than
deleting it.

**Then let your browser answer.** Without a login, any local process can call
Kontor's API, so a browser has to be paired once before it may answer:

```bash
kontor open
```

This opens Kontor in your default browser and pairs it for a year. Use
`kontor open --print` to get the link instead, for another browser or a machine
without one; it works once, for one minute. Add `--url` when Kontor listens on
another address than `http://127.0.0.1:13120`. A browser that is not paired shows
the prompt with the command to run and no buttons. Use `127.0.0.1`, not
`localhost`: a page opened as `localhost` cannot be paired and links to the right
address. Neither can one opened over plain `http` from another machine; that needs
`https`. The desktop app pairs itself,
and with a login configured (`auth.mode` = `plugin`) being signed in is enough.
[Security](security.md#who-may-answer-a-permission-prompt) says what pairing
protects against and what it does not.

With both in place:

- Claude Code calls the hook when it is about to ask, after its own rules decided
  nothing. Its terminal prompt opens at the same time, and the needs-you list, the
  agent dialog and Fleet show the same prompt with the complete tool call, its
  folder, and **Allow** / **Deny**.
- Whichever side answers first counts. An answer in the browser closes the
  terminal prompt; an answer in the terminal, or `Esc`, removes the item from the
  dashboard within about a second. An answer that comes too late says so.
- The prompt stays answerable in the dashboard for as long as it stands in the
  terminal, up to about ten minutes. After that the item reads **Answer in
  terminal**.
- A background subagent's terminal prompt waits for the hook, so it is offered
  here for 25 seconds only and then opens in the terminal. The same limit applies
  to a Claude Code too old to write its status to disk.
- A call that contains invisible characters shows them as `\u{…}` and says so, and
  a call too long for its box says that there is more below.
- Several prompts of one session are answered one by one, at most 8 per session
  and 64 in total; any more stay in their terminals.
- **Allow** covers this one call. There is no "always allow" here, and no way to
  change the call; use the terminal for both.

**Questions are answered the same way.** `AskUserQuestion` shows as an answer card
in the needs-you list, and your answer goes back to Claude Code as the tool's
answers. **Skip** tells the agent you did not answer. Answering a question needs
no pairing: it lets no tool run.

**What stays in the terminal.** Approving a plan (`ExitPlanMode`), because that
dialog also asks which mode to go on in, and Claude Code ignores a plain allow for
it. `claude -p` and SDK sessions have no terminal prompt and are never held.

**Your own deny rules stay the floor.** Claude Code applies them before it asks.
As a second line, a held call covered by a `permissions.deny` entry in your user
or project `settings.json` shows that rule and offers only **Deny**, and the
server refuses an allow for it regardless of what the client sends. A rule shape
the bridge cannot parse is treated as a match.

Without an answer the hook says "no decision", never "allow". A dashboard that is
stopped, slow, or unreachable, a missing secret, a machine without `curl` — every
one of those leaves you with the terminal prompt you have without the bridge.
Nothing is approved because something failed. Only a background subagent's prompt
can be late, because it waits for the hook: by up to 30 seconds when Kontor accepts
the call and then hangs, and not at all when Kontor is stopped.

The hook authenticates with the secret in `~/.claude/kontor-hooks-secret`
(mode `0600`, generated on first boot). It is deliberately not written into
`settings.json`, which is a file people share and check in. In the other
direction, the script prints an answer only when it is signed with
`~/.claude/kontor-pairing-secret` for that very prompt, so another program on
Kontor's port cannot approve anything. Both are read from the home directory of
the user running the session: a Kontor running under another home has to share them.

Why hooks rather than ACP or the MCP endpoint: both of those are established
when a session **starts**, so they cannot reach a session that is already
running or one launched outside the dashboard. Hooks are ambient configuration —
a file, not a handshake — which is what makes a foreign terminal session
reachable at all.
