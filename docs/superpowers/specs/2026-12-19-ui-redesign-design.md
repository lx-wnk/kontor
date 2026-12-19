# UI Redesign: from the click dummy to the app

Status: approved by the owner on 2026-12-19 ("So sieht's schon besser aus … setze den Click-Dummy um").

## Source of truth

- **Click dummy:** `2026-12-19-ui-redesign-click-dummy.html` (artifact version `1797675251-64be`), sources in `2026-12-19-ui-redesign-dummy-src/`. Open it in a browser and toggle **Notes**: every numbered note states why a part looks the way it does. The dummy decides layout, wording, hierarchy and behaviour.
- **Design system:** `2026-12-19-ui-redesign-tokens/` (`tokens.json`, `tokens.css`, `bundle.css`, `README.md`). It decides colours, type, spacing, radii and component styles. Every colour pair in it passes 4.5:1 text contrast in all eight themes.
- Where the dummy and this spec disagree, this spec wins. Where both are silent, keep today's behaviour.

## Goal

Ship the dummy's information architecture and visual language in the real app without losing any feature the app has today. The dummy's sample data becomes live data from the existing APIs.

## Principles (binding)

1. **Nothing is lost.** Every view, panel and setting the app has today stays reachable. A feature the dummy does not show either moves to the place the dummy implies, or stays reachable from the sidebar's Pages group or from Settings. A removed entry point needs a replacement, named in the PR.
2. **One question per screen.** Zentrale leads with "N need you". Gold (signal) means only "needs you". Brick marks location. The primary action per page is an ink fill, and there is one per page.
3. **Shell is exactly 100dvh.** The document never scrolls; only the pane and lists inside it scroll. `tests/e2e/document-scroll.spec.ts` keeps passing.
4. **Tokens only.** Components use the design system's CSS variables and component classes. No hard-coded colours. Sizes in rem where the design system says rem.
5. **Words plus colour.** A status is never colour alone.
6. **Accessibility.** Keyboard reachable, visible focus (`--focus`), dialogs trap focus, live regions for async results, 4.5:1 text contrast in every theme.
7. **Server untouched unless a section below says otherwise.** The server binds to 127.0.0.1.

## Areas

### A. Tokens, themes, palettes
- Replace today's colour variables with the design system's tokens. Eight themes: `dark`, `light`, `graphite-dark`, `graphite-light`, `forest-dark`, `forest-light`, `plum-dark`, `plum-light`, set as `data-theme` on `<html>`.
- Settings › General › Appearance gets **Mode** (Light, Dark, System) and **Palette** (Kontor, Graphite, Forest, Plum). The theme id is `mode` for Kontor and `palette-mode` otherwise. Both persist in localStorage, as the mode does today.
- Type: IBM Plex Sans for UI and IBM Plex Mono for numbers and code, self-hosted (no runtime requests to Google Fonts). The type scale classes from the design system (`display`, `title`, `heading`, `body`, `body-strong`, `small`, `label`, `mono`, `mono-small`).

### B. Shell
- Sidebar groups: **Monitor** (Zentrale, Fleet with the gold needs-you count, Know-how, GitHub with the fresh count), **Build** (Pipeline with open count, Schedules), **Insights** (Insights), **Pages** (user pages + New page). Footer: History, Settings, Collapse sidebar. Rail mode at 56px with tooltips; forced below 800px.
- Top bar: page title, Search (⌘K), Kontor session (⌘J, toggles the dock), the page's single primary ink button.
- Status bar: Usage 5h / 7d, CPU, MEM, Disk, Today, from the data the current status bar uses.
- Existing views that the sidebar above does not list (for example Hub, Workflows, Analytics, Plugins, cockpit Dashboard) get a ruling in the plan: merged into a dummy view, or listed under Pages.

### C. Zentrale
Hero "N need you" with a one-line summary; Kontor session composer card (input + four suggestion chips, sends into the dock); Needs you card with inline actions (Allow/Deny, Answer, Review plan, Review on GitHub); Live work; Today (cost, tokens, sessions); Know-how card (notes recently changed by agents); GitHub card (failing checks, review requests). Two columns, one below 1180px or when the dock is open below 1640px.

### D. Fleet
One list for local, remote-control and cloud sessions (cloud from the per-account claude.ai list). Filter chips: All, Needs you, This Mac, Remote control, Cloud, with counts. Rows: status dot, `project · title`, where-label, doing, cost, action or status pill. Selecting a row opens a detail panel inside the pane (not a modal) with facts, last lines, **Know-how** this agent read or wrote, and actions including **Ask Kontor session**. Replaces the separate Dashboard and Cloud sessions entry points.

### E. Know-how
Vault notes (Obsidian) first-class: folder chips (All, Projects, Decisions, Lessons, Runbooks, derived from the vault's top folders), search, list with "N agents" per note. Note view: path, updated, title, rendered body, linked notes, **Used by agents** (read/wrote, links to Fleet), actions **Edit with Kontor session** and **Open in Obsidian**. The agent ↔ note relation is derived from tool calls (Read/Edit/Write) on vault paths. Without a configured vault the page shows one notice with the action that configures it.

### F. Kontor session dock
The existing Kontor session (`/api/kontor-session`) becomes a dock on the right of every page (400px; overlay below 1180px; full width on phones). Header, message list, suggestion chips while empty, "Looking at" context chips (current page + attached notes/agents, removable), textarea with send (Enter sends, Shift+Enter newline), ⌘J toggles, Esc closes from inside. Attaching a note or agent adds its reference to the next message. Agent actions the session proposes appear as confirm cards; nothing runs without the click.

### G. GitHub
Head line "Tracking every repository you are involved in · N repositories · M excluded" with Manage and Refresh; five chips (Review requested, Your pull requests, Assigned issues, Mentioned, All); rows with CI and review pills (word + colour); per-row menu with Open on GitHub and Exclude owner/repo (writes `github.exclude`, toast with Undo).

### H. Pipeline, Schedules, Insights, History, Setup
- Pipeline: five columns (Backlog, Ready, Plan review, In progress, Done) mapping today's stages; gold only where a plan waits.
- Schedules: rows with cron in words, last result pill, next run, Run now (secondary).
- Insights: KPI row, cost-per-day chart with labelled axis, top tool sequences (moved from Settings › Workflow patterns).
- History: search in place, table with where-label and outcome pill.
- Setup wizard: four checked steps with one current step, as in the dummy.

### I. Settings
One dialog, five sections: General (Appearance, Notifications, Updates, Setup), Agents (Spawners, Also watch, Projects, System prompts, Pipeline defaults), Integrations (GitHub, Claude Code hooks, Obsidian, Tracker, Plugins, Applications, Memory), Access (MCP keys, Grants, Saved permissions, Remotes), Advanced (Preview features, Server, Raw keys). In-section sub-navigation under the active section; on narrow screens a sticky chip row. Save per section, disabled until dirty. Every setting that exists today maps to exactly one group; the plan lists the mapping.

### J. Command palette
⌘K palette lists pages and actions (Go to …, New agent, Open settings, Run setup again, Open Kontor session), filters as you type, arrow keys + Enter.

## Out of scope
- New server features other than: what Know-how needs (a note body route and agent references, see E), what GitHub needs (per-item involvement and review state, `github.exclude` applied live, see G). Fleet's cloud rows are already served by `/api/cloud-accounts/sessions`.
- Mobile app, desktop wrapper changes.

## Acceptance
- All gates in `AGENTS.md` pass. E2E specs are updated to the new markup, never skipped.
- Screenshots at 1440 and 390 in dark and light for every sidebar page, attached to the PR.
- README, CHANGELOG (`### Changed`), CONTRIBUTING if commands change, SSOT rows in `layer2-project-core.md`.
