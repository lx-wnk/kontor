# UI Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development. Streams run in parallel git worktrees (skills:atom-operating-model); each stream is one SDD task with its own implementer and task review.

**Goal:** Ship the click dummy's information architecture and visual language in the real app without losing a feature.

**Architecture:** Two foundation tasks land first (F1 tokens and themes, F2 view ids, contracts and stub views). Seven streams then fill their own files in parallel worktrees. A last integration task wires counts, runs every gate and the full e2e suite, and writes the docs. The PM merges stream branches into `claude/friendly-bardeen-gtex0s`; one PR.

**Tech Stack:** Go 1.26 (chi, ent, modernc/sqlite), Vue 3 + TypeScript (Vite, Tailwind v4, Vitest, Playwright).

**Spec:** `docs/superpowers/specs/2026-12-19-ui-redesign-design.md`

**Design references (read the parts your task names):**
- Dummy sources: `docs/superpowers/specs/2026-12-19-ui-redesign-dummy-src/` (`02-data.js` routes, sample data, notes; `04-views.js` every page; `05-dock.js` dock; `05-dialogs.js` dialogs and settings; `06-app.js` behaviour and keys; `app.css` layout). The built page is `2026-12-19-ui-redesign-click-dummy.html` next to it.
- Design system: `docs/superpowers/specs/2026-12-19-ui-redesign-tokens/` (`tokens.css`, `bundle.css` = `k-*` component classes, `README.md` rules).

## Global Constraints

- Production grade. Every artifact is English. Comments only for the why the code cannot show.
- **Tokens only.** No hard-coded colours in new or touched markup. Use the design system variables (`--bg`, `--surface-1/2/3`, `--line`, `--line-strong`, `--ink`, `--ink-soft`, `--ink-mute`, `--on-ink`, `--brick`, `--brick-soft`, `--patina`, `--patina-soft`, `--signal`, `--signal-fill`, `--signal-soft`, `--on-signal`, `--danger`, `--danger-soft`, `--info`, `--info-soft`, `--focus`, `--status-*`) and `k-*` classes, or the Tailwind utilities F1 maps onto them.
- **Colour meaning:** gold (`--signal*`) only for "needs you". Brick marks the current location. Each page has exactly one primary action, an ink fill (`k-btn--primary`). A status always carries a word, never colour alone.
- **Shell is 100dvh.** The document never scrolls; panes and lists scroll inside. `tests/e2e/document-scroll.spec.ts` stays green.
- **Nothing is lost.** A feature the dummy does not show moves where the rulings below say. Removing an entry point needs the replacement named in the task report.
- **Keep test ids** where the element survives (`nav-item-<view>`, `nav-page-<id>`, `sidebar-*`, `footer-*`, `statusbar-*`, `seg-*`, `panel-*`, `workspace-*`, `kontor-*`, `cockpit-*`, `cloud-*`, `onboarding-*`, `spotlight-*`). New elements get `data-testid` in the same style.
- **Accessibility:** keyboard reachable, visible `--focus` ring, dialogs trap focus and restore it, `aria-live` for async results, 4.5:1 text contrast in all eight themes.
- **Bundle budget** (`scripts/check-bundle-size.sh`, gzip): entry `index-*` and any unmatched chunk ≤ 100 KB, CSS total ≤ 30 KB. Every new view, the dock and every settings section load through `defineAsyncComponent` or a dynamic import.
- **SSOT** (`.agent-context/layer2-project-core.md`): import shared values, never copy them. New shared modules from this plan get an SSOT row in the integration task.
- Server binds `127.0.0.1`. New routes mount in the protected group of `server/internal/api/router.go`; route changes update the golden file (`cd server && go test ./internal/api -run 'TestRouteGolden' -update-golden`) and `buildBypassRouter` in `bypass_auth_smoke_test.go` when a new handler type appears. Reads of vault data use the same gate as `GET /api/obsidian/graph` (`authorizeRead`, memory.read).
- TDD: a failing test first for every new composable, util, Go handler and non-trivial component behaviour.
- Conventional Commits (`feat(ui): …`, `feat(server): …`, `test(e2e): …`). Commit bodies end with the two trailer lines the PM gives you. No model names anywhere.
- Hygiene before every commit: `git checkout HEAD -- server/frontend/dist/.gitkeep go.work.sum 2>/dev/null || true`.
- Stream e2e: set `E2E_APP_PORT` to your stream's port (F2 adds the override) so parallel worktrees never share a server. Run only the specs your task owns; the integration task runs the whole suite.
- Gates for a stream: `pnpm lint && pnpm typecheck && pnpm test`; Go streams also `task test` (or `cd server && go test -race ./...` for the touched packages plus `go vet ./...`) and `task lint`; owned e2e specs. Paste raw output in the report file.
- Docs (README, CHANGELOG, CONTRIBUTING, SSOT rows) are written only by the integration task. Streams list doc facts in their report under "Docs notes".

## Rulings (PM, binding for every task)

- **R1 Tokens by alias.** New tokens live in `src/styles/tokens.css` under `[data-theme="…"]`. The legacy variables (`--app`, `--card`, `--raised`, `--line*`, `--fg*`, `--accent*`, status families, `--hub-bg`, `--halo`, `--sector-0..7`) stay defined and point at new tokens. `useTheme` sets `data-theme` and keeps the `.dark` class in sync, so the 44 files with `dark:` variants keep working without a sweep.
- **R2 Theme ids** come from one module, `src/utils/themes.ts`. Theme id = `mode` for palette Kontor, else `palette-mode` (spec A). Palette persists in localStorage `agent-palette`; mode stays in `agent-theme`.
- **R3 Fonts.** IBM Plex Sans (400, 500, 600) and IBM Plex Mono (400, 500), latin subset, self-hosted through `@fontsource/*` packages imported in the Vite pipeline. Fira Code is removed. The Google Fonts `@import` in `bundle.css` is never shipped (CSP `font-src 'self'`).
- **R4 View ids.** `CoreView = 'zentrale' | 'fleet' | 'knowhow' | 'github' | 'pipeline' | 'schedules' | 'insights' | 'history'`. Stored `dashboard` and `cloud` resolve to `fleet`. Folded legacy views (`cost`, `eval`, `workflows`) keep resolving to Insights tabs.
- **R5 Zentrale vs Ops board.** `zentrale` renders the new fixed `ZentraleView`. The workspace page with id `zentrale` (the customisable grid with Hub, widgets, edit mode) stays in the stored layout untouched and is shown under Pages as **Ops board** at view `page:zentrale`. No layout migration, Go mirror untouched.
- **R6 Fleet replaces Dashboard and Cloud sessions.** Fleet keeps: sort, group, project and spawner filters (one "View options" menu), triage keys a/d/n, the triage band and auto-approving strip, the agent detail (`AgentSessionPane`) inside the side panel, cloud start form ("New cloud session"), import by link, archived toggle, refresh. Cards layout and the `c` key are dropped (the dummy is a list; named in the PR). Cloud routines move to Schedules as a "Cloud routines" section (component stays in `src/features/cloud/`).
- **R7 Hub, Workflows, Analytics, Plugins.** Hub stays a widget on Ops board and user pages. Workflows and Analytics (cost, quality) stay Insights tabs. Workflow patterns move from Settings to Insights ("Top tool sequences"). Plugins sit in Settings › Integrations.
- **R8 History** is a page (`history`). The footer "Sessions" entry becomes the History nav item (`footer-sessions` test id kept on it). `SessionList.vue` is deleted once History covers search and resume.
- **R9 Dock confirm cards** reuse the existing held-question and permission cards for the Kontor session's own pid. No new server protocol.
- **R10 Settings save.** Panels that already save on change or with their own button keep doing so. A section-level Save, disabled until dirty, exists only where a section holds plain fields without their own save (General › Appearance applies live, so it needs none). The dirty dot in the nav marks only those.
- **R11 Know-how server.** Two new routes, both behind the graph's read gate: `GET /api/obsidian/note?path=` → `{path, body, mtimeMs}` (path must be a graph member, same check as `open`), and `GET /api/obsidian/references` → `{configured, refs: [{path, sessionId, kind: 'read'|'wrote', atMs}]}` derived from Read/Edit/Write/MultiEdit/NotebookEdit tool calls (and Obsidian MCP read/write tools if present) whose path is inside `obsidian.vaultRoot`, over the sessions the server currently tracks.
- **R12 GitHub server.** Each pull request and issue in `/api/github/summary` gains `involvement: ('review_requested'|'author'|'assignee'|'mentioned')[]`; pull requests gain `reviewState: 'approved'|'changes_requested'|'review_required'|null`. `github.exclude` becomes `ApplyLive` and the handler reads it per request. "Fresh" = items updated after the last visit of the GitHub page (localStorage `github-seen-at`).
- **R13 Pipeline columns.** Backlog = backlog; Ready = ready; Plan review = plan_review; In progress = implementation group + finalization; Done = done + cancelled (cancelled rows carry a "Cancelled" pill). The mapping lives in `src/utils/stageLabels.ts`.
- **R14 Setup** keeps the existing three server checks (CLI, MCP, session) and adds the dummy's fourth step as "Done" summary; it stays a dialog, reachable from Settings › General › Setup and the palette.

## Contracts (created by F2, consumed by streams)

| Module | Exports | Producer / consumers |
|---|---|---|
| `src/composables/useViewState.ts` | `CoreView` (R4), `ACTIVE_VIEWS`, `activeView` ref | F2 / all |
| `src/utils/navConfig.ts` | `NAV_GROUPS = ['Monitor','Build','Insights']`, `NAV_ITEMS` (no emoji; icon names), `viewTitle`, `navItemTestId` | F2 / S7, INT |
| `src/composables/kontorDock.ts` | `DockRef = {kind:'note'\|'agent'\|'page', id, label}`; `useKontorDock()` → `{open, toggle, show, hide, context, attach(ref, {open?}), detach(id), prefill(text), takePrefill(), queue(text), takeQueued()}` | F2 / S5 renders; S2, S3, S5 call |
| `src/composables/crossLinks.ts` | `openFleetAgent(key)`, `fleetFocusKey`, `openNote(path)`, `noteFocusPath` (set the ref and `activeView`) | F2 / S2, S3, S5 |
| `src/composables/primaryAction.ts` | `requestPrimary(view)`, `onPrimary(view, fn)` (component-scoped listener) | F2 / App.vue topbar; S3 (New note), S6b (New schedule) |
| `src/features/knowhow/noteRefs.ts` | `NoteRef = {path, sessionId, kind, atMs}`, `fetchNoteRefs()`, `fetchNote(path)` → `{path, body, mtimeMs}`, `useNoteRefs()` (poll 60 s; `byPath`, `bySession`, `configured`) | F2 types + fetch; S3 server; S2, S5 read |
| `src/features/cockpit/composables/useGitHubSummary.ts` | `Involvement`, optional `involvement`, `reviewState` on the types (R12) | F2 adds types; S4 fills server + client; S5 reads |
| View roots (stubs by F2) | `src/features/fleet/FleetView.vue`, `src/features/knowhow/KnowHowView.vue`, `src/features/github/GitHubView.vue`, `src/features/history/HistoryView.vue`, `src/features/zentrale/ZentraleView.vue`, `src/features/dock/KontorDock.vue` | F2 wires in App.vue; streams own the content |
| Count composables | `useFleetCounts()` → `{needsYou, total}` (S2), `useGitHubFresh()` → `{fresh, markSeen}` (S4) | streams / INT wires into the sidebar |
| `AppShell` | `#dock` slot (right column, 400px; overlay below 1180px; full width on phones) | F2 adds / S7 styles, S5 fills |
| `AppTopbar` | props `title`, `dockOpen`; emits `open-search`, `toggle-dock`; `#cta` slot | F2 adds / S7 styles |
| `AppSidebar` | prop `navCounts: Partial<Record<CoreView, {n: number, tone: 'signal'\|'neutral'}>>` | F2 adds / S7 renders, INT feeds |

## Settings mapping (S6a)

| Section › group | Today's `SECTIONS` id(s) |
|---|---|
| General › Appearance, Notifications, Updates, Setup | `appearance`, `notifications`, `updates`, "Re-run first-run setup" |
| Agents › Spawners, Also watch, Projects, System prompts, Pipeline defaults | `spawners`, `providers`, `projects`, `systemPrompts`, `pipelineConfig` |
| Integrations › GitHub, Claude Code hooks, Obsidian, Tracker, Plugins, Applications, Memory | `github`, `hooks`, `obsidian`, `tracker`, `plugins`, `applications` + `registry`, `memory` |
| Access › MCP keys, Grants, Saved permissions, Remotes | `apiKeys`, `grants` (+ audit log), `permissionPresets`, `remotes` |
| Advanced › Preview features, Server, Raw keys | `features.preview`, `server`, raw settings + history import |
| moved to Insights | `analytics` (workflow patterns) |

`OPEN_SETTINGS(section)` keeps accepting every old id through an alias table old id → `{section, group}`.

## Stream ports and worktrees

| Task | Branch | Worktree | `E2E_APP_PORT` |
|---|---|---|---|
| F1 | `redesign/f1-tokens` | `/home/user/kontor-wt/f1` | 13201 |
| F2 | `redesign/f2-contracts` | `/home/user/kontor-wt/f2` | 13203 |
| S2 | `redesign/s2-fleet` | `/home/user/kontor-wt/s2` | 13211 |
| S3 | `redesign/s3-knowhow` | `/home/user/kontor-wt/s3` | 13213 |
| S4 | `redesign/s4-github` | `/home/user/kontor-wt/s4` | 13215 |
| S5 | `redesign/s5-dock` | `/home/user/kontor-wt/s5` | 13217 |
| S6a | `redesign/s6a-settings` | `/home/user/kontor-wt/s6a` | 13219 |
| S6b | `redesign/s6b-pages` | `/home/user/kontor-wt/s6b` | 13221 |
| S7 | `redesign/s7-shell` | `/home/user/kontor-wt/s7` | 13223 |

## Review Focus

1. Theme switch: all eight `data-theme` values render with readable text; `.dark` and `data-theme` never disagree (F1).
2. Stored `agent-active-view` = `dashboard`, `cloud`, `cost`, `page:zentrale`, `page:<deleted>` all land on a valid view (F2).
3. The dock never sends a message the user did not send; attaching a ref only changes the next message (S5).
4. `GET /api/obsidian/note` refuses paths outside the graph, `..`, absolute paths (S3).
5. A GitHub exclude takes effect on the next summary request without restart, and Undo restores the previous list exactly (S4).
6. No document scroll at 1440×900 and 390×844 on any page, dock open or closed (S7, INT).

---

## Foundation (F1 and F2 run in parallel; both merge before the streams start)

### Task 1: F1 — tokens, themes, fonts

**Files (own):** `src/styles/main.css`, new `src/styles/tokens.css`, new `src/styles/components.css`, `src/composables/useTheme.ts` (+ new `src/composables/__tests__/useTheme.test.ts`), new `src/utils/themes.ts` (+ test), `src/utils/chartColors.ts` (only if a read var disappears), `package.json`/`pnpm-lock.yaml` (fonts), `index.html` (only if needed).

**Do:**
- Copy `tokens.css` and `bundle.css` from the design system into `src/styles/tokens.css` and `src/styles/components.css`; drop the Google Fonts `@import`; import both from `main.css` before the app rules.
- Alias layer per R1 inside `main.css`: every legacy variable keeps a value in every theme, pointing at a token. Pick mappings that keep meaning: surfaces → `--bg/--surface-*`, text → `--ink*`, accent → `--info` (links) unless the element is a primary action, success → `--patina`, warning → `--signal`, danger → `--danger`, info → `--info`. Hub variables keep working (`--hub-bg`, `--halo`, `--sector-0..7`) in all eight themes.
- `themes.ts` per R2: `MODES`, `PALETTES` (`kontor`, `graphite`, `forest`, `plum` with labels), `ThemeId`, `THEME_IDS`, `themeId(palette, resolvedMode)`.
- `useTheme`: keep the existing API (`theme`, `preference`, `setTheme`, `toggleTheme`) and add `palette`, `setPalette`. Apply sets `data-theme` on `<html>` and toggles `.dark` for dark modes. System mode follows `prefers-color-scheme` changes.
- Fonts per R3; Tailwind `--font-sans`/`--font-mono` map to the Plex stacks. Remove `firacode`.
- Type scale and `k-*` classes come from `components.css` as shipped.

**Tests:** `themes.test.ts` (ids for all 4×2 combos), `useTheme.test.ts` (persist palette, `.dark` sync, system listener), existing `SidebarFooter`, `SpawnDialog`, `PipelineBoard.contrast`, hub tests stay green. Check CSS budget: `pnpm build && bash scripts/check-bundle-size.sh server/frontend/dist/assets`.

**Done when:** gates green, bundle check green, a screenshot of Zentrale today in `dark` and `plum-light` shows readable text (attach paths in the report).

### Task 2: F2 — view ids, contracts, stub views, wiring

**Files (own):** `src/composables/useViewState.ts` (+ test), `src/utils/navConfig.ts` (+ test), new contract modules from the Contracts table (+ tests), new stub view files, `src/features/cockpit/composables/useGitHubSummary.ts` (types only), `src/App.vue`, `src/components/shell/AppShell.vue`, `AppTopbar.vue`, `AppSidebar.vue`, `SidebarFooter.vue` (only the props/slots/emits in the Contracts table and the footer History hook-up), `src/components/SpotlightSearch.vue` (only what the new view ids need), `src/features/workspace/layout.ts` only if `pageView` needs it, `tests/e2e/servers.ts`, `scripts/e2e-server.sh` only if needed, and the unit tests of every file listed.

**Do:**
- R4 view ids, legacy mapping, R5 Ops board (`pageView(ZENTRALE_PAGE_ID)` → `page:zentrale`; Pages list shows it as "Ops board"; `resolveView` accepts `page:zentrale`).
- Nav per spec B: Monitor (Zentrale, Fleet, Know-how, GitHub), Build (Pipeline, Schedules), Insights (Insights), Pages; footer History, Settings. Icons are names, no emoji (S7 draws them).
- Contract modules with full behaviour and tests (they are small): `kontorDock.ts`, `crossLinks.ts`, `primaryAction.ts`, `knowhow/noteRefs.ts` (fetch + poll; a 404 or `configured:false` yields an empty, unconfigured state).
- Stub views: each renders its page title and one line "Coming in this redesign" inside the pane, with `data-testid="<view>-view"`. Fleet's stub renders today's `DashboardView` so the app stays usable; History's stub renders today's `SessionList` content.
- App.vue: render each view lazily; mount `KontorDock` stub in `AppShell`'s `#dock` slot (visible when `useKontorDock().open`); ⌘J / Ctrl+J toggles the dock (not while typing, `isTypingTarget`); topbar Search opens Spotlight, Kontor session toggles the dock; per-view primary per `02-data.js` `ROUTES` (`zentrale`/`fleet`/Ops board: New agent → spawn dialog; `knowhow`: New note → `requestPrimary('knowhow')`; `pipeline`: New task (existing); `schedules`: New schedule → `requestPrimary('schedules')`; others none). Feed `navCounts` with today's data (fleet = attention count, pipeline = task count).
- `tests/e2e/servers.ts`: `APP_PORT = Number(process.env.E2E_APP_PORT ?? 13199)`, `LIMITER_PORT = APP_PORT - 1`; `playwright.config.ts` passes `E2E_PORT` for both servers.
- Update e2e specs that break only because of the view ids (`nav-item-dashboard` → `nav-item-fleet`, Zentrale grid specs → Ops board via `nav-page-zentrale`). Run them.

**Done when:** gates green; `pnpm test:e2e` for `shell`, `zentrale`, `dashboard`, `document-scroll`, `sidebar-hover` green on port 13203.

---

## Parallel streams (start together after F1 + F2 merge)

Each stream owns only the files listed. A needed change in a file outside the list goes into the report under "INT requests" with the exact change.

### Task 3: S2 — Fleet

**Files (own):** `src/features/fleet/**`, `src/utils/agentGroup.ts` (+ test), `src/features/cockpit/components/DashboardView.vue` and the components only it uses (`AgentTriageBand`, `AutoApprovingStrip`, `FleetFilterChips`, `DashboardToolbar`, `AgentCardGrid`, `AgentTable`, `AgentRow`, `AgentCard`, `EmptyAgentState`) + their tests, `src/features/cloud/CloudSessionsView.vue`, `CloudStartForm.vue` + `src/features/cloud/__tests__/**`, e2e `dashboard.spec.ts`, `agent-detail-modal.spec.ts`, `spawn-with-project.spec.ts`.

**Do:** per spec D and R6. One `FleetRow` model built from `useAgents` (local), `useCloudSessions` sessions and remote sessions (`environmentKind === 'bridge'` → Remote control). Chips All / Needs you / This Mac / Remote control / Cloud with counts (partition in `agentGroup.ts`, SSOT). Row: status dot + word, `project · title`, where-label, doing, cost (local only), action or status pill (Needs-you rows show their action, e.g. Allow/Deny for permission). Detail side panel in the pane (not a modal; `AgentModal` remains for other callers): facts, last lines (`AgentSessionPane` for local agents), **Know-how** from `useNoteRefs().bySession`, actions Ask Kontor session (`useKontorDock().attach({kind:'agent'…}, {open:true})`), Open in claude.ai for cloud rows, Stop where today's UI offers it. Honour `fleetFocusKey`. Export `useFleetCounts`. When `DashboardView` and `CloudSessionsView` have no remaining caller, delete them with their tests.

### Task 4: S3 — Know-how (client + server)

**Files (own):** `src/features/knowhow/**` (except the contract shape of `noteRefs.ts`, which may only grow), `src/features/hub/graphApi.ts` (additions only), `server/internal/api/obsidian/**`, `server/internal/api/router.go` + golden testdata + bypass smoke test (obsidian lines only), the server package that already holds parsed tool calls for tracked sessions (read it; add a small exported reader if missing, with tests).

**Do:** spec E and R11. Folder chips from the graph's top folders (All + each top folder), search, list with "N agents" from refs, note view with path, updated, title, body rendered through the existing safe markdown path (`useSafeHtml`/`.markdown-body`), linked notes from graph links/backlinks, Used by agents (read/wrote, `openFleetAgent`), actions Edit with Kontor session (attach note + open dock) and Open in Obsidian (`openNoteRequest`). Unconfigured vault: one notice with "Configure Obsidian" (`OPEN_SETTINGS('obsidian')`). Primary New note: `onPrimary('knowhow', …)` → `prefill('Write a new note in the vault about ')` + open dock. Honour `noteFocusPath`. Go: handler tests for both routes incl. refusals (Review Focus 4) and an unconfigured vault.

### Task 5: S4 — GitHub (client + server)

**Files (own):** `src/features/github/**`, `src/features/cockpit/composables/useGitHubSummary.ts`, `src/features/cockpit/components/GitHubPanel.vue` (+ test), `server/internal/api/github/**`, `server/internal/githubapp/**`, `server/internal/settings/registry.go` (`github.exclude` apply only) + its tests, e2e `cockpit.spec.ts` (github cases only).

**Do:** spec G and R12. Head line with counts, Manage (`OPEN_SETTINGS('github')`) and Refresh; five chips; rows with CI pill and review pill (word + colour; gold only for review requested from you); row menu Open on GitHub / Exclude `owner/repo` (writes `github.exclude` via `useSettings`, toast with Undo restoring the previous value). Export `useGitHubFresh`. Go tests: involvement tagging per search, review state mapping, exclude read per request.

### Task 6: S5 — Kontor dock, Zentrale, command palette

**Files (own):** `src/features/dock/**`, `src/features/zentrale/**`, `src/features/mission/**` (+ tests), `src/components/SpotlightSearch.vue` (+ test), e2e `kontor-session.spec.ts`, `attention.spec.ts`, `question-band.spec.ts`.

**Do:** spec C, F, J and R9. Dock per `05-dock.js`: header (title, state, close), message list from the Kontor agent's stream, suggestion chips while empty, context chips (current page + `context`, removable), textarea (Enter sends, Shift+Enter newline), Esc closes from inside and returns focus; sends via `useKontorSession().send` with attached refs prefixed as a short reference block; starts the session when not running. `takeQueued()`/`takePrefill()` consumed on open. Confirm cards: held questions and pending permissions of the Kontor session's pid, using the existing cards. Zentrale per `04-views.js` `zentrale`: hero, composer (queues into the dock), Needs you (existing `rankNextThings`/`NextThing` actions), Live work, Today, Know-how card (refs kind `wrote`, newest first), GitHub card (failing checks, review requests). Responsive per spec C. Palette: entries per spec J, grouped, arrow keys + Enter, existing task/agent/notes search kept. `KontorWidget` keeps working on pages (shares the singleton).

### Task 7: S6a — Settings and Setup

**Files (own):** `src/features/settings/**` (+ tests), `src/components/onboarding/**` (+ tests), e2e `settings.spec.ts`, `settings-gated-panels.spec.ts`, `onboarding-flow.spec.ts`.

**Do:** spec I, R10, R14 and the Settings mapping above, following `05-dialogs.js` (sections, sub-nav, sticky jump chips, Mode + Palette radio cards). Split `ApiKeySettings.vue` into a dialog shell plus one async component per section. Remove the workflow-patterns section (S6b shows it in Insights). Keep the `ApiKeySettings` export name or update its one import in `App.vue` via "INT requests". Old-id alias table for `OPEN_SETTINGS`. Setup: four-step stepper (`k-steps`).

### Task 8: S6b — Pipeline, Schedules, Insights, History

**Files (own):** `src/features/pipeline/**`, `src/utils/stageLabels.ts` (+ test), `src/components/SchedulesView.vue`, `ScheduleForm.vue`, `RoutineRuns.vue`, `RoutineGrants.vue` (+ tests), `src/features/insights/**`, `src/features/analytics/**` (patterns view only), `src/features/history/**`, `src/components/SessionList.vue` (delete when replaced), `src/components/SessionDetailModal.vue`, e2e `tasks-board.spec.ts`, `backlog-form.spec.ts`, `insights.spec.ts`, `workflows.spec.ts`.

**Do:** spec H, R8, R13. Pipeline five columns, gold only on plan waits. Schedules rows (cron in words: reuse an existing helper if one exists, else a small tested one), last result pill, next run, Run now; New schedule via `onPrimary('schedules', …)` opening `ScheduleForm` in a dialog; "Cloud routines" section rendering `CloudRoutinesSection` from the cloud barrel. Insights: KPI row, cost-per-day chart with labelled axis, Top tool sequences (from `usePatterns`). History page: search in place, table with where-label and outcome pill, resume via `SessionDetailModal`.

### Task 9: S7 — Shell chrome and UI kit

**Files (own):** `src/components/shell/**` (+ tests), `src/components/ui/**` (+ tests), `src/composables/useSidebar.ts` (+ test), e2e `shell.spec.ts`, `sidebar-hover.spec.ts`, `document-scroll.spec.ts`.

**Do:** spec B with the F2 contracts: sidebar groups, brick current-location marker, gold count for Fleet, neutral counts otherwise, icons (inline SVG set matching `01-core.js`), rail 56px with tooltips, forced rail below 800px, pin/collapse; topbar title, Search (⌘K), Kontor session (⌘J, pressed state), `#cta`; status bar restyle (keep segments and test ids); dock column styles (400px; overlay below 1180px; full width below 600px). Restyle `src/components/ui/*` onto `k-*` classes keeping their props and emits.

---

## Integration (after every stream merged)

### Task 10: INT — wire, verify, document

**Files:** anything, but only to integrate: `App.vue` counts (`useFleetCounts`, `useGitHubFresh`), "INT requests" from stream reports, dead code left by streams, every e2e spec, `README.md`, `CHANGELOG.md` (`### Changed` under `[Unreleased]`), `CONTRIBUTING.md` if a command changed, `.agent-context/layer2-project-core.md` SSOT rows for new shared modules (`themes.ts`, `kontorDock.ts`, `crossLinks.ts`, `primaryAction.ts`, `noteRefs.ts`, Fleet partition, `useGitHubFresh`, stage→column map).

**Do:** all gates incl. full `pnpm test:e2e`, `task changelog:check`, bundle check; screenshots at 1440×900 and 390×844 in `dark` and `light` for every sidebar page into `docs/superpowers/specs/2026-12-19-ui-redesign-shots/` (deviceScaleFactor 1, PNG); list every removed entry point with its replacement for the PR body.
