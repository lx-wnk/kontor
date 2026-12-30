<div align="center">

<img src="public/icon.svg" alt="" width="96" height="96">

# Kontor

**A real-time monitoring and control plane for locally running Claude Code agents.**

[![CI](https://github.com/lx-wnk/kontor/actions/workflows/ci.yml/badge.svg)](https://github.com/lx-wnk/kontor/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/lx-wnk/kontor)](https://github.com/lx-wnk/kontor/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](./LICENSE)
[![Go 1.27](https://img.shields.io/badge/go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/vue-3-4FC08D?logo=vue.js&logoColor=white)](https://vuejs.org/)
[![pnpm](https://img.shields.io/badge/pnpm-10-F69220?logo=pnpm&logoColor=white)](https://pnpm.io/)

</div>

**Kontor** — a Hanseatic merchants' word for the counting house from which a trading office ran its business. Here: the browser window from which you monitor and steer your agents.

<p align="center">
  <img src="docs/assets/hero.png" alt="Kontor Ops board — live agent hub map grouped by project, needs-you items, pipeline, GitHub and cost tiles" width="900">
</p>

## Why Kontor

Most agent monitors require hooks or wrappers in every project. This one doesn't — it reads what Claude Code already writes to disk and watches the processes you already run.

- 🔌 **Zero-config monitoring** — scans processes and reads `CLAUDE_CONFIG_DIR` to discover agents; no per-project setup
- 🔁 **Task pipeline** — a state machine that spawns isolated git worktrees and runs multi-stage tasks
- 🎛️ **MCP control plane** — authenticate agents and grant scoped permissions from the dashboard
- 🔐 **Auth & permissions** — GitHub OAuth + JWT, scoped API keys, and a capability gate (see [Security](docs/guides/security.md) for detail)
- 🏠 **Local-first** — binds to `127.0.0.1`, no telemetry, no SaaS

## Quickstart

**Prerequisite:** [Claude Code](https://claude.ai/code) installed and run at least once. macOS 13 or later, or Linux.

### Install

On a Mac, download **[Kontor.dmg](https://github.com/lx-wnk/kontor/releases/latest/download/Kontor.dmg)**, open it and drag **Kontor** onto **Applications**. If macOS says it cannot verify Kontor on the first start, choose **Open Anyway** in System Settings › Privacy & Security once, see [Desktop app](docs/guides/install.md#desktop-app-macos).

On Linux, or for the browser version on a Mac, install the `kontor` command:

```sh
curl -fsSL https://raw.githubusercontent.com/lx-wnk/kontor/main/install.sh | sh
```

### First run

The desktop app needs no command. With the `kontor` command, run:

```sh
kontor serve
```

Then run `kontor open` in a second terminal: it opens **http://127.0.0.1:13120** and lets that browser answer permission prompts. Any running Claude Code agents appear automatically.

For Docker, manual binary download, and all options, see [Install guide](docs/guides/install.md). Kontor shows when a new release is out, what is new in it, and updates itself in one click where it can (the one-line install and the signed macOS app), see [Updating](docs/guides/install.md#updating). To try release candidates first, turn on **Beta: release candidates** in Settings › General › Updates, see [Beta: release candidates](docs/guides/install.md#beta-release-candidates).

### Develop from source

Requires Go 1.27+, [Task](https://taskfile.dev), [air](https://github.com/air-verse/air), Node.js 22+, and [pnpm](https://pnpm.io/).

```bash
git clone https://github.com/lx-wnk/kontor.git
cd kontor
pnpm install
task dev            # hot-reload on :13120
```

See [CONTRIBUTING.md](./CONTRIBUTING.md) for the full dev setup and command reference.

## Screenshots

| | |
|---|---|
| ![Fleet view](docs/assets/fleet.png) | ![Pipeline view](docs/assets/pipeline.png) |
| Fleet — every agent and cloud session in one list, with the needs-you band | Pipeline — tasks across stages, each in its own worktree |
| ![Insights — cost tab](docs/assets/cost.png) | ![Agent detail](docs/assets/agent-detail.png) |
| Insights — spend by model and project, with per-session metrics | A session in Fleet — its conversation, with the facts beside it |

*Images generated from demo data. Regenerate with `pnpm screenshots`.*

## Features

**Shell** — a sidebar with the pages in three groups (Monitor: Zentrale, Fleet, Know-how, GitHub; Build: Pipeline, Schedules, Tickets; Insights) plus your own pages under *Pages* and History in the footer; each nav item shows a count (gold when something needs you). The top bar holds Search (`Cmd+K`), the Kontor session toggle (`Cmd+J` / `Ctrl+J`) and the page's one primary action (New agent, New note, New task or New schedule). Eight themes: four palettes, each in dark and light (Settings › General › Appearance), set in IBM Plex Sans and Mono, self-hosted. The window itself never scrolls; panes and lists do.

**Zentrale** — the landing page: a headline with how many things need you, a composer that hands its text to the Kontor session, *Needs you* with inline actions (allow, deny, answer, resume, retry, open), *Finished* (tasks and sessions that are done, until you open them or put them away), *Live work* (a click opens the session in a dialog), *Calendar* (your appointments of today and tomorrow, from this Mac or iCal links), *Today* (cost, tokens, sessions against yesterday), *Know-how* (notes agents changed lately) and *GitHub* (failing checks, review requests).

**Ops board & hub** — the customisable grid (stored under the page id `zentrale`, listed under Pages as *Ops board*): what needs you in the centre, live work, GitHub, pipeline, memory and today's cost around it. Every tile can be moved, resized, added or removed with **Edit layout**: drag a tile (a drag held at the top or bottom edge scrolls the grid, `Escape` cancels it) or use the arrow keys, with `Shift` to resize. Below the medium breakpoint the grid is a single column, so tiles move by keyboard only. The centre tile is a zoomable map of running agents and your Obsidian vault's notes on the same coordinate system. Notes are placed by your vault's folder hierarchy: each first-level folder is a category circle around the core, each second-level folder a project circle inside it, and every note sits in its project's circle, all sized in proportion to what they hold; older notes are drawn fainter. Agents sit on the rim of their project's circle: the Kontor project's **Vault folder** (Settings › Agents › Projects, as `category/project`) when it is set and exists, otherwise the project folder whose name matches the agent's project name, or failing that the folder it runs in (a Claude worktree under `.claude/worktrees/` counts as the repository it was cut from). The hub renders three semantic levels (Overview shows the circles; Topics labels every project and draws know-how links inside it; Notes labels notes and draws every link); each level switches at a zoom threshold. Notes display their kind (frontmatter `type`, folder path, or `note` by default). Agents without a matching vault folder sit on the rim of an `Other` circle, shown only while such agents run. Press `?` for a legend; the Unlinked / Stale toggle (also in the Memory tile) highlights know-how notes that nothing links to or that have not been touched for 90+ days.

**Needs-you inbox** — the list of what waits for you (the Zentrale's *Needs you* card, the hub on the Ops board, a strip at the top of other pages). It holds what agents ask, every session that waits for a permission, an answer or another dialog in its terminal (*Allow* and *Deny*, or the answer card, when Kontor holds the call, otherwise *Open session*, because only its terminal can answer), and every pipeline task or scheduled run that waits for you, is on hold, has a dependency that can never be met, or failed, with the reason and the action the server offers (*Resume* or *Retry*). A task opens where it waits: *Open chat* for its refinement, *Review plan*, *Open session* for a running agent, otherwise *Open task*. A refinement that is still working is not in the list. A task shows once: its permission, plan or question stands for it, and its agent does not show next to it. Of a scheduled job only the newest ended run counts. Kontor says that nothing needs you only when the list is loaded and empty. A session that is only silent is not in the list, because nothing says that it waits; Fleet's band shows it as *No activity*, unless Claude Code reports that the session is working. Each item is a card with labels for its kind, where it comes from (project and stage, or the mailbox) and a priority that is not medium. **Later** brings it back in an hour, tomorrow or on Monday at 9:00, without a notification of its own; **Ignore** hides it until the agent posts something new or the task stops again (finished items have **Put away** for that). An ignored mail stays unsent and waits in its task until it expires. All of this is stored on the server, so it syncs across browsers and survives a reload. Items clear like this:

| Item | Clears when |
| --- | --- |
| Failed agent | You use **Ignore**, or Kontor accepts a message you send to that agent. |
| Question, dialog, session at a permission prompt | You answer it, or use **Ignore**. |
| Permission, capability, plan | You approve or deny it, or use **Ignore**. |
| Waiting or failed task, failed scheduled run | You resume, retry, cancel or finish it, or use **Ignore**. |
| Finished task whose pull request Kontor gave up on, or did not merge after your approval | The checks pass, you approve the merge again or withdraw it, you send the agent back with **Request changes**, the pull request is merged or closed, or you use **Ignore**. |

What is only finished does not count as needing you: the Zentrale's *Finished* card lists it, one row for a finished task and one for each other session whose turn has ended. Finished and failed agents from before the first read after this release stay hidden. On every view, `n` focuses the next item, `a` allows and `d` denies the focused permission or capability request, and `⇧A` allows every permission in the list; the keys act only while a needs-you queue is on screen and the list is not empty, and holding one down does not repeat it. On Fleet they act on its triage band instead; `n` goes on to the task rows above it.

**Kontor session** — one Claude session per installation that can read and steer Kontor through its task API. It is a dock on every page: open it with the top bar button or `Cmd+J` / `Ctrl+J`; `Enter` sends, `Shift+Enter` adds a line, `Esc` closes and keeps the draft. Drag its left edge to make it wider, or use *Pop out* to work with it in a large window; `Esc` brings it back to the side. Every message carries the page you are on; notes and agents attached with *Edit with Kontor session* or *Ask Kontor session* go with the next message as a short `Context:` block. Nothing is sent unless you send it. The Zentrale composer and `Cmd+K` text that matches nothing hand their text to the dock. It can also set Kontor up for you: ask for a page with your costs or a dark theme, and undo any change with one click ([what it may change](docs/guides/configuration.md#changes-by-the-kontor-session)). It can also build tiles of your own from your data, which run once you approved them ([own tiles](docs/guides/configuration.md#own-tiles)). On the Ops board, the Kontor tile still offers **Log in** when the session's Claude login expires, which opens its terminal to run `/login`.

**Fleet** — every local agent and claude.ai cloud session in one list over SSE, with cost, uptime and badges for its status, where it runs and its spawner; chips *All*, *Waiting* (sessions that wait for you), *This Mac*, *Remote control* and *Cloud* with a count each; search; one *View options* menu for sort, grouping, project and spawner; a needs-you band that approves or denies permission prompts in bulk. A row says what its session waits for: *Waits for a permission*, *Waits for an answer* or *Waits in the terminal*. Claude Code reports this itself (see [How a session's status is known](docs/guides/agent-control.md#how-a-sessions-status-is-known)). Cloud sessions are grouped under their own project: the Kontor project whose folder has the session's repository, else the repository's name. For a Remote Control session of this computer, Kontor looks for its folder in the local session logs; one it cannot place is listed under *No project*. A row opens the session on the whole page: the other sessions on the left, the conversation in the middle, and the session's facts, tasks, changed files (those its edit tools wrote), vault notes and hook events on the right, behind the *Details* button in a narrow window. What the agent did between two messages is one folded line (*Read 6 files, ran 2 commands*), its subagents are one folded line with their state, and a permission or question it waits for ends the conversation. The header holds *Ask Kontor session*, *Open in window*, and **Interrupt** and **Stop** for a local Claude session ([how they work](docs/guides/agent-control.md#interrupting-and-stopping)). `Esc` or the arrow leads back to the list as you left it. A cloud session gets the same page with its actions in place of the conversation. A stored `dashboard` or `cloud` view opens Fleet.

**Know-how** — your Obsidian vault's notes by folder, with a search over their names and text; a note shows its rendered body, linked notes and the agents that read or wrote it (from their Read/Edit/Write tool calls and Kontor's own vault tools), plus *Edit with Kontor session* and *Open in Obsidian*. See [Obsidian](docs/guides/obsidian.md).

**Tickets** — the open tickets of all your Jira connections, the latest change first: those assigned to you, or everyone's, with a search over their text or for a key. *New task* opens the form with the ticket filled in and links the task to it; the list then shows that task and its stage. The link is a field of the task: its card shows the ticket key, and its *Details* link, open or unlink a ticket, also a GitHub issue. Each connection contributes its 50 most recently changed matches. A project can also have Kontor [report back](docs/guides/configuration.md#reporting-back-to-tickets): the pull request and the merge as comments, and the status, for Jira tickets and GitHub issues. A [rule](docs/guides/configuration.md#tasks-from-mails-and-tickets) can put newly assigned tickets, and new mails, into the backlog by itself; you start them.

**History** — every past Claude Code session on this machine, newest first, with project, agent time and cost from the same data as Insights; the search covers titles, projects and the conversations of all sessions, and a session found in its conversation opens at the match (of a very long session, only the last 10 MB are shown). Tool output and subagents' own conversations are not searched. A session that is still running is in Fleet and joins History when it ends; its cost follows with the next cost scan (five minutes by default). A row opens the transcript and resumes the session in the folder it started in; when Claude Code has deleted the transcript, the row stays but can't be read or resumed.

**Shortcuts** — `Cmd+,` opens the settings, `Cmd+B` pins the sidebar. In the Mac app and in an installed window, `Cmd+1` to `Cmd+8` open the pages in the order of the sidebar, your own included, and `Cmd+9` always the last one (History and Settings in the footer are left out); in a browser tab those keys belong to the browser. On Linux use `Ctrl`.

**Search** — `Cmd+K` lists pages and actions (New agent, Open Kontor session, Open settings, Run setup again) and searches tasks, agents and notes; a note opens in Know-how.

**Live sessions** — agents spawned from the dashboard run interactively via tmux or a built-in pty broker; the agent modal has a real terminal tab and answers `AskUserQuestion` prompts inline. ACP stages and sessions with Kontor's Claude Code hooks (`kontor hooks install`) hand their `AskUserQuestion` calls to an answer card in the needs-you list instead, and with the hooks a session's permission prompts can be allowed or denied there, in the agent dialog and in Fleet as well as in the terminal, from a browser opened with `kontor open`. Commands that open a terminal picker (`/login`, `/model`, `/mcp`, …) open the terminal for you, and a picker left open is flagged as *Waits in the terminal*. The dashboard terminal attaches to pty-broker sessions only; for a tmux session, attach to its pane.

**Cloud sessions** — Fleet lists the claude.ai cloud sessions you started or imported, plus every other session on each account (see *On claude.ai* below), per Claude account (the exact `CLAUDE_CONFIG_DIR` the spawner's CLI gets; a symlink and its target count as two accounts, and a spawner without one uses the server's explicit config dir when one is set, else the default account). Start a session with *New cloud session* (spawner, project, a folder of that project, and a description; the folder must be a stored project folder; by default the cloud session clones its GitHub remote at the current branch, but if the folder has no GitHub remote or the repo is not connected to the Claude GitHub App, the CLI instead bundles and uploads the local repository (the history of all branches plus uncommitted changes to tracked files; on macOS and Linux it leaves out uncommitted changes to `.env`, `*.tfvars`, `id_rsa`, `*.pem` and LFS files). Kontor does not choose between the two), import one by its `https://claude.ai/code/<id>` URL (*Import by link*), send it a message, or remove it from Kontor; an account that is not signed in with claude.ai gets a notice with the `claude auth login` command to run (only when the account is known to be signed out; if the check itself fails, the error is shown instead). The sign-in check times out after 15 s and a send after 60 s, so a send can take about 75 s. A start runs `claude --cloud "<description>"` under a pseudo-terminal (the CLI refuses `--cloud` without a terminal) in that folder, takes the session only from the CLI's `View:` line and gives up after 90 s, so it can take about 105 s with the sign-in check; only one start per Claude account runs at a time (a second answers 409). Quitting or restarting Kontor stops a sign-in check, start or send that is still running. If the CLI printed `Created cloud session:` and the start then failed, or Kontor could not record the session, the answer is 502 with `mayHaveStarted: true` and the view says the session may exist on claude.ai instead of claiming nothing happened. The description must not contain control characters other than newline and tab, start with `-`, or contain a line starting with `View:` or `Created cloud session:`, which the start would read as the CLI's own output (400). The description is passed as an argument, so it is visible in `ps` while the CLI runs, unlike a send's text, which goes over stdin. Claude keeps folder trust per account: in a folder the account has not trusted, the start answers 409 with the command to run once (`cd '<folder>' && [CLAUDE_CONFIG_DIR='<dir>' ]claude`). The session title is the first line of the description, at most 120 characters. A failed check or send is kept on the session as its last error and is never retried. The `claude` child runs with a minimal allow-listed environment, so it always uses the account's claude.ai login; `TZ`, most `LC_*` and the proxy and CA variables reach it only from the spawner's own environment. Messages go through your own `claude` CLI (`claude -p --cloud <id>`; a start uses `claude --cloud "<description>"`) under the spawner's account, so the text reaches Anthropic and Kontor never handles the login token. Fleet also lists every cloud session claude.ai serves each account, wherever it was started (claude.ai, the CLI, the iOS app, a routine), including Remote Control sessions running on any of your computers (marked *Remote Control*, with *offline* when that computer is not connected); sessions Kontor already tracks show above instead. Archived sessions show only with *Show archived*. Kontor asks your own `claude` CLI for the list through its `list_cloud_sessions` stream-json control request (undocumented, so a CLI update may change or drop it), keeps it 30 s per account (*Refresh* asks again), reads at most 10 pages and says so when claude.ai holds more. No prompt is sent, so listing runs no model turn, and the CLI starts with `--setting-sources ""`, so your hooks do not fire. The CLI refuses to list from a program started inside a Claude Code session, so a Kontor that an agent launched shows that refusal instead. *Track in Kontor* adds a listed session to Kontor through the import route, so you can send it messages. The CLI cannot stop a session or return the reply, so Kontor offers neither. Open the session on claude.ai to read the reply or stop it. Removing a session deletes Kontor's row only.

**Routines (preview)** — Settings › Advanced › *Preview features* is off by default and needs no server restart: a Schedules page open in the same browser window picks the switch up once it is saved in Settings, any other open view shows it the next time it is opened; while it is off, the routine API answers 404 and Schedules shows a one-line hint pointing to that setting instead of its *Cloud routines* section. With it on, that section stores a claude.ai routine's fire URL (`https://api.anthropic.com/v1/claude_code/routines/trig_…/fire`) and its token for a Claude spawner, and fires it with optional text. The token is encrypted at rest and never shown again; Kontor makes the call itself (not the `claude` CLI), so the token and your text go to `api.anthropic.com`. The session the routine starts is added to Fleet. This is a preview built on an experimental Anthropic endpoint and may change or go away. If a fire fails after Kontor connected to Anthropic (a timeout, a dropped connection, an unusable reply, or a session that could not be recorded), the run may still have started: the API answers 502 with `mayHaveStarted: true` and that routine's Fire button turns into an *Open claude.ai* link, with a separate *Fire anyway* button for when you have checked that no run started. A timeout before a connection counts as not started. See [PRIVACY.md](PRIVACY.md) and [docs/guides/security.md](docs/guides/security.md).

**Pipeline & schedules** — tasks move through backlog, optional plan review, implementation, self-review and finalization, each stage a `claude` process in its own git worktree behind permission gates; per-stage engine, model and reasoning effort. With a *Check command* set for the project, Kontor runs it itself after every implementation, shows the result and starts the review only once it passes ([guide](docs/guides/configuration.md#project-check)). With a *Start command* it also starts the app in the worktree and shows a picture of the page that changed ([guide](docs/guides/configuration.md#picture-of-the-result)). A plan-usage gate blocks spawns when Claude's five-hour or seven-day rate-limit window exceeds a configurable threshold, resuming automatically after the window resets. A task's *Autonomy* decides who answers tool requests: *Manual* asks you for each tool that has no grant, *Automatic* allows every built-in tool (git push and application tools keep their own rules); neither pauses the task between stages. A task whose work landed outside the pipeline (a hand-made PR or commit) is closed with **Mark Done** under *More* or `kontor tasks done <id> --ref owner/repo#123`; the reference lands in the audit log. A task's bottom bar says what happens next and has one button for it; *Hold*, *Mark Done* and *Cancel* are under *More*. The **Changes** tab shows its diff. Send the agent back with line comments or its failing checks, or, from a browser opened with `kontor open`, merge a finished task's work, publish it as a pull request or discard it with a recovery copy ([guide](docs/guides/github.md#merge-publish-or-discard-a-finished-task)). Cancelling, marking done or deleting a task stops its running agent; a worktree with uncommitted or unpushed work stays on disk. Where Kontor may push, it goes on watching the pull request of a finished task and sends the task back to its agent when checks fail or a reviewer asks for changes ([guide](docs/guides/github.md#kontor-follows-the-pull-request)). In a project that allows it, Kontor merges a pull request you approved once its checks are green ([guide](docs/guides/github.md#kontor-merges-an-approved-pull-request)). The board has five columns: Backlog, Ready, Plan review, In progress (implementation, self-review, finalization and on-hold tasks) and Done (done and cancelled, the latter with a *Cancelled* pill); a card that needs you carries a gold *Needs you* or *On hold* word. A task has no budget unless one is set (`costBudgetCents` and `tokenBudget`, over the API or MCP); without one, only its iteration limit and the stage timeout end it. A budget counts every run of the task with its subagents and stops the agent once it is exceeded; a cost budget also stops a run whose model has no known price, because it could not be checked. Budgets apply only to runs whose session log Kontor reads, not to ACP and other adapter spawners. The task's *Details* tab shows the budgets that are set. Schedules fire recurring tasks from a cron expression (written in plain language, translated once); the Schedules page lists each with its last result and next run, and creates one with the top bar's *New schedule*.

**Insights** — one page with a KPI header (cost, agent time, tokens, sessions, with the change against the previous period), a period and project filter, and the tabs Overview, Sessions, Cost, Quality and Workflows. Overview charts cost over the period with a labelled axis and lists the *Top tool sequences* (three-tool runs; *Refresh* recomputes them). Sessions is a sortable table of every session with its title (the first prompt, or a custom or AI title; whitespace-collapsed, secrets scrubbed, at most 120 characters), cost, agent time, tokens, turns and lines changed; a row opens a drawer with the model split and the session's tool DAG. Cost shows the spend by model, by project for each week (weeks start on Monday, the newest comes first), per day and as a weekly trend. Cost uses the real total from Claude Code's `cost-state` records; what follows the last record is estimated from the token counts, shown with a `≈` prefix. A model without a known price is never priced as another one: its cost is missing, shown as `?` or, in a sum, with a `≥` prefix. Usage is booked on the local day it happened, so a session over several days counts on each of them and 7d means today and the six days before; a day without usage is shown as 0. Usage of a session's subagents counts toward the session. A forked session counts the responses it copied from the original again, also on the days they came from. Quality shows eval drift over past stage runs and Workflows the Sankey, spawn tree and co-occurrence charts (the project filter does not apply to those two tabs). The former Cost, Eval and Workflows views now live here.

**Plan limits** — with Kontor's Claude Code hooks (`kontor hooks install`), an interactive session reports how much of the five-hour and weekly limit its account has used. The status bar warns when a limit will be reached before it resets (*5h limit full in ~1h 6m*) and lists every account's limits when opened, as does the *Plan usage* widget on the Ops board. The forecast takes the average pace since the limit window started. `claude -p` runs, such as pipeline stages, report nothing, so their usage counts only once an interactive session reports again.

**Settings** — a page of its own with every group in one list and a search, in five sections: General (appearance, notifications, updates, session changes, setup), Agents (projects, spawners, pipeline defaults, system prompts, also watch), Integrations (GitHub, Claude Code hooks, Obsidian, calendar, tracker, plugins, applications, memory), Access (MCP keys, grants, saved permissions, and with a login users and remotes) and Advanced (preview features, server, raw keys). Projects are added several at a time, from the folders of your past Claude sessions or the system's folder dialog, and each is edited on one page with one save. Setup is a five-step dialog (Claude CLI, Connect the dashboard, Add your projects, Make a session controllable, Done), reachable from Settings › General › Setup and `Cmd+K`.

**Integrations** — MCP endpoint with scoped tokens, MCP applications such as mail that can be [limited to chosen spawners](docs/guides/mcp.md#limiting-an-application-to-spawners) (Claude accounts) and projects, mails an agent drafts and [you approve](docs/guides/mcp.md#approving-an-agents-mail), Obsidian vault ([guide](docs/guides/obsidian.md)), your calendar ([guide](docs/guides/calendar.md)), GitHub pull requests and issues on the GitHub page ([guide](docs/guides/github.md)), several Jira connections to list and import tickets from, each for all or chosen projects, pluggable LLM adapters (OpenAI-compatible, Ollama, `anthropic`), notifications on this computer, in the browser or to a webhook ([guide](docs/guides/notifications.md)). Codex, Gemini and Junie CLI agents can be monitored opt-in.

**Security & permissions** — GitHub OAuth + JWT, scoped API keys, and one capability gate (allow / deny / ask) for spawned agents, memory, Obsidian and GitHub access. See [Security](docs/guides/security.md).

The full reference lives in [`docs/`](docs/README.md).

## How it works

Kontor scans the processes you already run (`ps`/`lsof`) and reads the `CLAUDE_CONFIG_DIR` each one reports, discovering Claude Code sessions on disk. It tail-reads their `.jsonl` session logs, merges them with process metadata (PID, status, token cost), and broadcasts live updates to your browser over SSE. Agents answer back through an authenticated MCP endpoint that gates every tool by permission — GitHub OAuth for the dashboard, scoped bearer tokens for spawned agents — and you steer multi-stage tasks through git worktrees, capture memory, and answer permission prompts from the dashboard instead of their terminals.

See [Architecture overview](docs/architecture/overview.md) for the full stack, package layout, and data flow.

## Documentation

| | |
|---|---|
| [Install](docs/guides/install.md) | Download, Docker, build from source |
| [Configuration](docs/guides/configuration.md) | Every environment variable |
| [MCP endpoint](docs/guides/mcp.md) | Scopes, tools, connecting Claude |
| [Agent control](docs/guides/agent-control.md) | Channel control, spawn dialog, permissions |
| [Security](docs/guides/security.md) | Threat model, auth hardening, capability gate |
| [Desktop app](docs/guides/desktop.md) | macOS native shell |
| [Troubleshooting](docs/guides/troubleshooting.md) | Restart, locked out, common issues |
| [Obsidian vault](docs/guides/obsidian.md) | Local REST API setup and indexing |
| [Calendar](docs/guides/calendar.md) | Calendars of the Mac, iCal links for Google, Outlook and iCloud |
| [Notifications](docs/guides/notifications.md) | Events, desktop, browser push, webhook format and signature |
| [GitHub integration](docs/guides/github.md) | Token, tracked pull requests and issues, excluded repositories, merge from dashboard |
| [Architecture](docs/architecture/overview.md) | Stack, packages, data flow, pipeline |
| [Shell statusline](docs/guides/statusline.md) | PS1 integration |
| [Agent skills](docs/guides/agent-skills.md) | Registry-owned skills |

Full index: [`docs/`](docs/README.md).

## Contributing

Contributions welcome. See [CONTRIBUTING.md](./CONTRIBUTING.md) for setup, commands, and PR process.

## Security

See [SECURITY.md](./SECURITY.md) for hardening, defaults, and the threat model.

## License

[MIT](./LICENSE) © Alexander Wink
