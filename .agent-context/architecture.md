# Architecture

## What This Is

A real-time monitoring dashboard for locally running Claude Code agents. Reads Claude Code's internal JSONL session logs and process metadata to display token usage, costs, tool activity, tasks, and subagents across all running agent processes.

**Stack:** Go 1.27 backend (chi, ent ORM, modernc/sqlite, manual DI in `server/serverapp/di.go`) + Vue 3 TypeScript SPA (Vite, pnpm). Go workspace with `./sdk` and `./server` modules. Build via `task` (Taskfile.yml), hot-reload via `air`.

## Backend (`server/`)

Go modules. Entrypoint: `server/cmd/serve/main.go` (cobra CLI, delegates composition-root DI to `server/serverapp/di.go`).

### Core packages (`server/internal/`)

| Package | Responsibility |
|---|---|
| `api/` | chi router (`router.go`), HTTP handlers by domain sub-package |
| `api/agents/` | Agent SSE broadcast, spawn, message forwarding, channel reply |
| `api/tasks/` | Task CRUD, pipeline progression, permissions, dependencies |
| `api/auth/` | GitHub OAuth flow, JWT session cookies |
| `api/apikeys/` | API key CRUD endpoints |
| `api/hooks/` | Debounced rescan hook endpoint |
| `api/memory/` | System memory store API (spaces, entries, injections, search) with capability-gated HTTP endpoints |
| `api/presets/` | Permission preset CRUD |
| `api/refine/` | Refinement chat SSE stream |
| `api/remotes/` | Remote dashboard registration + SSRF-guarded proxy |
| `api/search/` | FTS5 spotlight search (tasks + in-memory agents) |
| `api/sessions/` | Resumable session listing |
| `api/system/` | Health check, CPU/memory metrics |
| `api/wphandler/` | Web Push subscription + send |
| `api/history/` | Historical session cost import SSE |
| `api/insights/` | Per-session analytics over `agent_cost_trends`, plus the History page's list (`GET /api/history/sessions`: imported rows merged with transcripts the importer has not read; with `content=1` it also searches the conversations) |
| `api/config/` | Config explorer — scope-resolved enumeration of skills/commands/memory + single-file read/write (`GET`/`PUT /api/config/file`). Writes are authorized only against the scope's enumerated editable (user/project) allow-list; path canonicalized via `Abs`+`EvalSymlinks` |
| `cmdscope/` | Resolves a Claude config scope (spawner/session/default) and enumerates its skills + slash commands; each entry carries `Path`+`Editable` (`IsEditableSource`) feeding the config-explorer allow-list |
| `pipeline/` | State machine, orchestrator, stage handlers, completion detector, agent spawner |
| `llmadapter/` | Leaf: pluggable-spawner transport (`LLMSpawner`/`StreamingLLMSpawner`, `NewLLMSpawnerFromSpawner`, `AvailableAdapters`, Ollama/OpenAI/custom adapters). Deps: `db/ent` only. Extracted from `pipeline/` per ADR-0005 |
| `worktree/` | Leaf: git-worktree primitives (`Runner` with `Output`/`Combined` + 15s timeout, `DefaultRoot`, `PathFor`, `CreateBranch`, `DefaultRootDirName`/`BranchPrefix`). Deps: stdlib only. Consumed by `pipeline/` (lifecycle), `services/` (inspection), `config/` (default root) per ADR-0006 |
| `taskwork/` | Git facts about one task's work (branch, base, uncommitted files, how it landed) and the only rules for which actions on it are possible. Deps: `worktree/`, `checkpoint/`, `db/ent`; never `pipeline/`, which imports it |
| `db/` | ent ORM schemas + repos (tasks, stage_runs, users, api_keys, presets, remotes, refine, cost_history, web_push subscriptions) |
| `mcp/` | Stateless StreamableHTTP MCP server — 47 tools, 9 scopes (tasks:read, tasks:write, agent:coord, pipeline:control, memory:read, memory:write, obsidian:read, obsidian:write, keys:manage) |
| `auth/` | JWT helpers, GitHub OAuth client |
| `scanner/` | ps/lsof process scanner |
| `parser/` | JSONL session parser (tail-reads 32KB) |
| `merger/` | Agent data merger + cost estimation (`MODEL_PRICING`) |
| `sse/` | SSE broadcaster (agents + tasks) |
| `channel/` | Channel discovery + proxy to per-agent MCP stdio server |
| `capability/` | Permission/grant resolution, decision engine for grantable capabilities across spawn/server/hook enforcement points |
| `memory/` | System memory store (spaces, entries, retrieval engine) with capability gates and ranked FTS5 search |
| `askgate/` | Permission-prompt hold-and-answer store, shared by the `PermissionRequest` hook and the server asker |
| `pairing/` | Which browser may answer a permission prompt when no login is configured (`kontor open`) |
| `serverask/` | Server-enforcer asker implementation; surfaces unanswered capability asks to dashboard for human decision |
| `channelconfig/` | Builds dashboard-channel MCP config for spawned agents |
| `refine/` | Refinement chat repo + spawner |
| `history/` | Cost history importer service |
| `notify/` | Notification sender (`Sender`), item rules, desktop and webhook delivery; wired in `serverapp/di_notify.go` |
| `webpush/` | VAPID service + subscription management |
| `platform/` | `IS_LINUX` constant |
| `config/` | koanf-based config (env + JSON, validation) |

### SDK (`sdk/`)

Shared-types Go module (`github.com/lx-wnk/agent-dashboard/sdk`). Defines `Agent`, `AgentStatus`, `TokenUsage`, `SessionMeta`, `SubAgent`, `TaskInfo` — the canonical data model consumed by both the server (`merger/`, `api/agents/`, `agentbroadcast/`) and the dashboard-channel MCP stdio server injected into spawned stage agents. The channel bridge binary is compiled separately but shares these types with the server.

## Frontend (`src/`)

Vue 3 + TypeScript SPA (unchanged structure from TypeScript-server era).

- `src/composables/useAgents.ts` — SSE-first real-time updates via the `agents` topic of `/api/stream` with polling fallback; view mode + search state
- `src/composables/useAgentPrompt.ts` — send prompts to agents (via channel or spawn/resume)
- `src/composables/useTheme.ts` — dark/light theme with OS preference + localStorage
- `src/features/settings/composables/useNotifications.ts` — channel state and *Send a test* via `/api/notifications`; the switches are `notify.*` settings
- `src/composables/useMemory.ts` — list, read, and write Claude memory files via `/api/memory`
- `src/composables/useSessions.ts` — fetch resumable session list via `/api/sessions`
- `src/composables/useSystemResources.ts` — poll CPU/memory/disk metrics via `/api/system` with visibility-aware interval
- `src/features/plugins/composables/usePlugins.ts` — fetch installed plugin list via `/api/plugins`
- `src/features/plugins/composables/usePluginSlots.ts` — app-wide multi-slot addon loader: filters plugins on the `ui_extension` (or legacy `route_extension`) capability, reads each plugin's `ui-manifest.json`, and imports only the module mapped to the requested slot (memoized: plugin list + manifest + module fetched once per page load via `resetSlotCaches()`-clearable caches). Legacy fallback: `route_extension` plugins without a manifest still load via `addon.js` + `mod.default.slot`
- `src/composables/useCostHeatmap.ts` — fetch 7×24 cost heatmap grid via `/api/analytics/heatmap`
- `src/composables/useCostForecast.ts` — fetch cost trend, forecast points, and budget alerts via `/api/analytics/cost-forecast`
- `src/composables/useRemotes.ts` — CRUD for remote dashboard registrations via `/api/remotes`
- `src/App.vue` — root: header stats + view toggle + search + agent list/cards/kanban + modal
- `src/components/AgentRow.vue` / `SubAgentRow.vue` — list view rows
- `src/components/AgentCard.vue` — card view tile
- `src/components/AgentModal.vue` — full session modal (transcript with folded subagents and tasks, prompt)
- `src/components/KanbanBoard.vue` — task kanban across agents
- `src/features/plugins/components/PluginSlot.vue` — generic mount host (`<script setup generic="S extends SlotName">`) that renders plugin addons into a named slot; typed `name: SlotName` + `ctx: SlotContracts[name]`. Mounted in RefinementChat (`refinement-input-addon`), TaskModal (`task-modal-footer`), AgentModal (`agent-modal-footer`), TaskCard (`kanban-card-badge`), PluginSettings (`settings-panel`)
- `src/types.ts` — shared TypeScript interfaces (`Agent`, `TokenUsage`, `SessionMeta`, etc.)
- `src/utils/format.ts` — token, cost, uptime, model name formatting
- `src/utils/plugins.ts` — `fetchPluginList`, single source for the `/api/plugins` fetch shared by `usePlugins` and `usePluginSlots`
- `src/utils/pluginSlot.ts` — SSOT for the slot framework: `SlotContracts` map (slot name → ctx shape), `SLOT_NAMES`, `SlotName`, author-facing `SlotAddon<S>` (precise ctx) + type-erased `LoadedAddon` (loader/host boundary), `PLUGIN_UI_CAPABILITY`. Per-slot ctx contract table lives in `docs/plugin-guide.md` under the `ui_extension` capability. Adding a slot = one `SlotContracts` entry + one `<PluginSlot>` mount

## Pipeline UI (`src/components/` + `src/composables/`)

- `src/components/PipelineBoard.vue` — kanban-style task pipeline board
- `src/components/TaskCard.vue` — task card with status chip and run-status badge
- `src/components/TaskModal.vue` — full task detail: stage output, chat stream, feedback, permissions
- `src/components/StageOutputView.vue` — per-stage LLM output with expand/collapse
- `src/components/AgentChatStream.vue` — live SSE-streamed agent message view
- `src/components/BacklogForm.vue` — task creation / backlog entry form
- `src/components/CrossLinkBanner.vue` — session↔task cross-link banner
- `src/composables/useTasks.ts` — SSE-first task list with 60s polling fallback
- `src/composables/useRole.ts` — role-based access control

## Data Flow

Browser connects to `/api/stream` (SSE, one connection per visible tab for all topics) with polling fallback → Go backend scans processes (`ps`/`lsof`) → matches PIDs to `~/.claude/projects/{encoded_path}/{sessionId}.jsonl` → tail-reads JSONL + reads `~/.claude/usage-data/session-meta/{sessionId}.json` → merges, calculates cost/status → broadcasts `Agent[]` to SSE clients.

**Agent status:** Claude Code's own report in `<config dir>/sessions/<pid>.json` (`ReportedStatus` in `server/internal/parser/pid_session.go`) comes first. **Thresholds without a report:** `activeThreshold` (30s) and `waitingThreshold` (5min) in `server/internal/merger/merger.go`; idle is the default case (no const) for activity older than `waitingThreshold`.
