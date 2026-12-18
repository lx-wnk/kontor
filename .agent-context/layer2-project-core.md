# Layer 2 — Project Core

> Development principles and critical project rules.

## Development Principles

@.agent-context/base-principles.md

## Critical Rules

- Server MUST bind to `127.0.0.1` — never `0.0.0.0` (reads sensitive Claude session data)
- Subagents discovered from `~/.claude/projects/{encoded_path}/{sessionId}/subagents/*.jsonl`
- Agent status thresholds: `activeThreshold` (30s) and `waitingThreshold` (5min) in `server/internal/merger/merger.go` (`CalculateStatus`); idle is the default case beyond `waitingThreshold` (no const)
- **Keep project docs current with code.** Whenever a change adds, removes, or alters a user-facing feature, dependency, command, config, or workflow, update the affected docs in the SAME change — at minimum `README.md`, `CHANGELOG.md` (Keep a Changelog headings), and `CONTRIBUTING.md`, plus any other touched file (`docs/`, `PRIVACY.md`, `SECURITY.md`); third-party notices are generated at release time by `scripts/gen-licenses.sh`, never committed. Stale docs are a defect, not a follow-up. Verify every doc claim against actual code before writing it. Append to the existing `### Added` / `### Changed` / `### Fixed` subsections under `[Unreleased]` — never create a second `### Heading` in the same release section; `task changelog:check` (`scripts/check-changelog-headings.sh`) enforces this as a local gate and in CI.

## Single Source of Truth (SSOT)

**Rule:** Every constant, regex, validation rule, or type that is used in more than one place MUST live in exactly one canonical location. Duplication between implementation branches is forbidden.

**Canonical locations by category:**

| Category | Location | Example |
|---|---|---|
| Shared validation (client + server) | `src/utils/validation.ts` | `SLUG_RE`, `SLUG_PATTERN_MESSAGE`, `slugify()` |
| Shared type constants | `src/types.ts` | `AGENT_STATUSES`, `AgentStatus` |
| Shared UI utilities | `src/utils/format.ts`, `src/utils/agentSort.ts`, `src/utils/sse.ts` | `formatCost`, `STATUS_ORDER`, `SSE_RETRY_DELAY_MS` |
| Shared form helper text (client) | `src/utils/slugHint.ts` | `SLUG_FORMAT_HINT`, `derivedSlugHint` |
| Shared model/config lists | `src/utils/models.ts` | `AVAILABLE_MODELS`, `latestModel` |
| Claude model catalog + default models (Go) | `server/internal/claudemodel/catalog.go` | `IDs`, `IsKnown`, `Latest` — never pin a default model ID |
| Server defaults (Go) | `server/internal/db/defaults.go` | `DefaultStage`, `DefaultStageTimeoutSeconds` |
| Server validation (Go) | `server/internal/validation/slug.go` | `SlugPattern`, `SlugPatternMessage` |
| Isolated application home (Go) | `server/internal/mcpapps/home.go` | `HomeRootUnder`, `IsolatedHomeEnv`, `WithIsolatedHome`, `RemoveIsolatedHome` |
| Server status thresholds (Go) | `server/internal/merger/merger.go` | `activeThreshold`, `waitingThreshold` |
| Pipeline stage labels (client) | `src/utils/stageLabels.ts` | `STAGE_LABELS`, `STAGE_DESCRIPTIONS` |
| Shared task option lists (client) | `src/utils/taskOptions.ts` | `TASK_PRIORITY_OPTIONS`, `TASK_AUTONOMY_OPTIONS`, `TaskPriority`, `TaskAutonomy` |
| Shared UI component types (client) | `src/components/ui/selectOption.ts` | `SelectOption<T>` |
| Spawner label for an ID with no loaded spawner (client) | `src/utils/spawnerLabel.ts` | `staleSpawnerLabel` |
| Workspace layout rules (client) | `src/features/workspace/layout.ts` | `GRID_COLUMNS`, `ZENTRALE_PAGE_ID`, `PAGE_ID_PATTERN`, `WIDGET_ID_PATTERN`, `DEFAULT_LAYOUT` |
| Workspace layout rules (server, hand-kept parity with the client) | `server/internal/settings/workspace_layout.go` | `workspaceColumns`, `workspacePageID`, `workspaceWidgetID`, caps |
| Widget catalogue (titles, spans, minimums) | `src/features/workspace/widgetSpecs.ts` | `WIDGET_SPECS`, `HUB_WIDGET` |
| Widget components | `src/features/workspace/widgetRegistry.ts` | `WIDGETS`, `widgetIds()` |
| Needs-you placement rule + triage list/gate | `src/composables/needsYouPlacement.ts` | `needsYouPlacement`, `triageListFor`, `triageKeysActive` |
| Hub geometry constants | `src/features/hub/hubGeometry.ts` | `R0`, `R_MAX`, `RINGS`, `agentRingPx`, `planSectors`, `DAY_MS`, `SECTOR_PALETTE_SIZE`, `sectorColour` |
| Hub note layout by containment (category › project circles) | `src/features/hub/hubPack.ts` | `packHub`, `Circle`, `AGENT_WEIGHT`, `CATEGORY_GAP`, `MAP_RADIUS` — category circles never exceed `MAP_RADIUS`, derived from the camera's `FIT_RADIUS` |
| Hub camera fit radius | `src/features/hub/hubCamera.ts` | `FIT_RADIUS` |
| Hub note fade by age | `src/features/hub/hubCanvas.ts` | `ageAlpha`, `AGE_ALPHA_FLOOR` |
| Hub world extent, incl. the minimap's own frame | `src/features/hub/hubGeometry.ts` | `WORLD_RADIUS`, `MINIMAP_RIM`, `MINIMAP_HALF` — the minimap derives its viewBox, never a second radius |
| Hub camera thresholds | `src/features/hub/hubCamera.ts` | `LEVEL_TOPICS`, `LEVEL_NOTES`, `MIN_REL`, `MAX_REL`, `levelOf`, `launchersDocked` |
| Hub graph notices | `src/features/hub/hubGraphNotices.ts` | `GRAPH_NOTICES`, `LIST_GRAPH_NOTICES` |
| Hub launcher cap | `src/features/hub/hubLaunchers.ts` | `MAX_LAUNCHERS` |
| Hub overlay boxes the launcher ring avoids | `src/features/hub/hubLaunchers.ts` | `QUEUE_*`, `queueWorstCaseBox`, `CONTROLS_*`, `controlsBox`, `cornerBoxes` and its corner constants |
| Hub sector hierarchy + note kind | `src/features/hub/hubGeometry.ts` | `planSectors`, `Leaf`, `noteKind`, `NOTE_KIND`, `SESSIONS_KIND`, `leafShade`, `shadeMix` |
| Hub link bundling | `src/features/hub/hubLinks.ts` | `bundlePoints`, `aggregateLinks`, `LINK_BUNDLE_BETA` |
| Obsidian graph response type (client, hand-kept parity with `server/internal/api/obsidian/handler.go`) | `src/features/hub/graphApi.ts` | `GraphResponse` — tuples `[path, mtimeMs]` or `[path, mtimeMs, type]` when type present |
| Cloud account identity + login hint (Go) | `server/internal/cloud/account.go` | `AccountDir` (the exact `CLAUDE_CONFIG_DIR` the CLI child gets, never resolved), `LoginHint`, `TrustHint` |
| Cloud session ID / URL rule (Go) | `server/internal/cloud/sessionref.go` | `sessionIDPattern`, `ParseSessionRef`, `SessionURL` |
| Cloud account readiness (Go; the client reads the server's `ready`) | `server/internal/cloud/runner.go` | `AuthStatus.CloudReady` |
| Env variable name rule (Go) | `server/internal/envsec/envsec.go` | `IsValidName` — every spawner env key is checked with it on save and at spawn |
| Cloud CLI child env allow-list + timeouts (Go) | `server/internal/cloud/runner.go` | `childEnvKeys`, `childEnvLocalePrefix`, `DefaultSendTimeout`, `DefaultAuthTimeout`, `DefaultStartTimeout` |
| Cloud session start rules (Go) | `server/internal/api/cloudsessions/handler.go` | `validateDescription`, `startTitle`, `maxDescriptionBytes`, `maxStartTitleRunes` |
| Typed SSE broadcaster + cloud event types (Go) | `server/internal/sse/typed_broadcaster.go` | `TypedBroadcaster[E]`, `CloudSessionEvent`, `CloudSessionCreated/Updated/Deleted` |
| Cloud session API types (client; hand-kept parity with `server/internal/api/cloudsessions/handler.go` `SessionView`, `accounts.go` `accountView` and `remoteAccountView`, and `server/internal/cloud/list.go` `RemoteSession`) | `src/features/cloud/composables/useCloudSessions.ts` | `CloudSessionView`, `CloudAccount`, `CloudSessionEvent`, `StartCloudSessionInput`, `StartUnconfirmedError` (Go side: `createBody`), `RemoteCloudSession`, `RemoteCloudAccount` |
| Cloud routine API types (client; hand-kept parity with `server/internal/api/cloudroutines/handler.go` `routineView`) | `src/features/cloud/composables/useCloudRoutines.ts` | `CloudRoutineView`, `FireFailedError`, `FireUnconfirmedError` |
| Insights API types (client; hand-kept parity with `server/internal/api/insights/handler.go` `totals`, `summaryResponse`, `sessionRow`, `sessionsResponse`, `projectRow`) | `src/features/insights/insightsApi.ts` | `InsightsSummary`, `InsightsSessionRow`, `InsightsSessionsPage`, `InsightsProject`, `presetRange` |
| GitHub summary API types (client; hand-kept parity with `server/internal/api/github/handler.go` `pullRequestView`, `issueView`, `checksView`, `repoSummary`) | `src/features/cockpit/composables/useGitHubSummary.ts` | `GitHubPullRequest`, `GitHubIssue`, `GitHubChecks`, `GitHubRepoSummary` |
| Routine fire URL rule + request headers (Go) | `server/internal/cloud/routine.go` | `ValidateFireURL`, `RoutineBetaHeader`, `AnthropicVersion` |
| Claude-spawner test + title rule for cloud sessions and routines (Go) | `server/internal/api/cloudsessions/handler.go` | `RunsClaude`, `ValidateTitle` |
| Claude-spawner picker (client; mirrors `RunsClaude`) | `src/features/cloud/claudeSpawners.ts` | `isClaudeSpawner`, `claudeSpawnerOptions`, `useClaudeSpawnerPicker` |
| Setting labels + preview switch key | `src/features/settings/settingLabels.ts` | `SETTING_LABELS`, `PREVIEW_FEATURES_KEY` |
| Setting string to bool (mirrors Go `strconv.ParseBool`) | `src/utils/parseBool.ts` | `parseBool` |
| Claude.ai session URL test (client) | `src/features/cloud/cloudUrl.ts` | `isCloudUrl` |
| Shared 429 retry | `src/utils/fetchWithRateLimitRetry.ts` | `fetchWithRateLimitRetry` |
| "Is the user typing" guard | `src/utils/isTypingTarget.ts` | `isTypingTarget` |
| Nav item test id | `src/utils/navConfig.ts` | `navItemTestId`, `navItemSelector` |
| View to page id mapping | `src/composables/useViewState.ts` | `pageIdOf`, `pageView` |
| Needs-you item identity + failed/finished rule | `src/features/mission/composables/useNextThing.ts` | `NextThing.key`, `outcomeKey`, `agentOutcome`, `DOCKED_KINDS` (exported via the mission barrel) |
| Attention marks (client) | `src/features/mission/composables/useAttentionMarks.ts` | `markSeen`, `markOutcomeSeen`, `isPutAway`, `visibleNextThings` |
| Needs-you keyboard triage | `src/features/mission/composables/useNeedsYouTriage.ts` | `useNeedsYouTriage` (`focusedKey`, `decide`, `approveAll`) |
| Attention mark key rule + list shape (Go) | `server/internal/api/attention/handler.go` | `keyPattern` — key builders in `useNextThing.ts` (`outcomeKey`) must stay inside it |
| Fleet filter partition | `src/utils/agentGroup.ts` | `FLEET_FILTERS`, `fleetBucket`, `fleetCounts` |
| Needs-you injection keys | `src/composables/openTask.ts` | `NEEDS_YOU_FOCUS`, `NEEDS_YOU_QUEUES` |
| Held AskUserQuestion calls (ACP + hook), outcome validation (Go) | `server/internal/heldquestion/broker.go` | `Broker`, `Outcome`, `Answer`, `ActionAnswer`, `ActionSkip` |
| Held question reply (client; hand-kept parity with Go `heldquestion.Outcome`) | `src/utils/answerQuestion.ts` | `HeldQuestionOutcome`, `sendHeldQuestionAnswer`, `QuestionGoneError` |
| Default ACP agent version, archives + sha256 (Go) | `server/internal/acpagent/install.go` | `Version`, `NpxPackage`, `archives`, `EnsureDefault` |
| Claude Code hook install/check, shared by CLI and API (Go) | `server/internal/hookinstall/hookinstall.go` | `NewCommand`, `Install`, `Check`, `State` |
| Hooks bridge view (client; hand-kept parity with Go `hooks.bridgeView`) | `src/features/settings/composables/useHooksBridge.ts` | `HooksBridge`, `useHooksBridge` |
| Release check, install method, self-update (Go) | `server/internal/update/update.go` | `Checker`, `Status`, `Method*`, `LatestURL` |
| Update status (client; hand-kept parity with Go `update.Status`) | `src/features/settings/composables/useUpdate.ts` | `UpdateStatus`, `useUpdate` |
| Release notes = the version's CHANGELOG.md section | `scripts/release-notes.sh`, `scripts/release-prepare.sh` | `task release:notes`, `task release:prepare` |

**Client and server are different languages — no cross-import.** The Vue client (TypeScript) and the Go server each keep their own copy of a shared rule; Go cannot import TS. Where a rule must agree on both sides (e.g. the task-slug pattern), keep `server/internal/validation/slug.go` and `src/utils/validation.ts` in parity by hand — there is no shared module. The workspace layout rules are the second hand-kept TS↔Go pair, between `src/features/workspace/layout.ts` and `server/internal/settings/workspace_layout.go`. The cloud session view, account and event types are the third and fourth, between `src/features/cloud/composables/useCloudSessions.ts` and `server/internal/api/cloudsessions/` (`SessionView`, `accountView`, and `createBody` against `StartCloudSessionInput`) plus `server/internal/sse/typed_broadcaster.go` (`CloudSessionEvent`). The cloud routine view is the fifth, between `src/features/cloud/composables/useCloudRoutines.ts` (`CloudRoutineView`) and `server/internal/api/cloudroutines/handler.go` (`routineView`). The attention marks view (`{baseline, marks:[{key, seenThrough}]}`) is the sixth, between `src/features/mission/composables/useAttentionMarks.ts` and `server/internal/api/attention/handler.go`. The attention event is the seventh, between `AttentionEvent` (client, `useAttentionMarks.ts`) and `sse.AttentionEvent` (Go, `server/internal/sse/typed_broadcaster.go`). The held question reply is the eighth, between `HeldQuestionOutcome` (client, `src/utils/answerQuestion.ts`) and `heldquestion.Outcome` (Go, `server/internal/heldquestion/broker.go`). The hooks bridge view is the ninth, between `HooksBridge` (client, `useHooksBridge.ts`) and `bridgeView` (Go, `server/internal/api/hooks/install.go`). The update status is the tenth, between `UpdateStatus` (client, `useUpdate.ts`) and `update.Status` (Go, `server/internal/update/update.go`). The Insights API types are the eleventh, between `src/features/insights/insightsApi.ts` and `server/internal/api/insights/handler.go`. The GitHub summary view is the twelfth, between `src/features/cockpit/composables/useGitHubSummary.ts` and `server/internal/api/github/handler.go`.

**How to apply:** Before adding any constant or utility function, grep the codebase for existing implementations. If one already exists, import it — never copy it. If adding a new shared value, put it in the canonical location first, then import everywhere.

## Testing Strategy

- **Unit:** Vitest — `pnpm test` / `pnpm test:watch`
- **E2E:** Playwright — `pnpm test:e2e` (auto-starts its own server on port 13199; never reuses a running dashboard)

## Commit Convention

- Conventional Commits: `feat:`, `fix:`, `refactor:`, `init:`
- Feature branches: `feat/*`
- PRs merged to `main`
