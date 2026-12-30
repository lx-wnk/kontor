# Layer 2 — Project Core

> Development principles and critical project rules.

## Development Principles

@.agent-context/base-principles.md

## Critical Rules

- Server MUST bind to `127.0.0.1` — never `0.0.0.0` (reads sensitive Claude session data)
- Subagents discovered from `~/.claude/projects/{encoded_path}/{sessionId}/subagents/*.jsonl`
- Agent status: what the session reports (`ReportedStatus`) wins; the file is no documented interface, so anything unexpected in it must fall back to the thresholds `activeThreshold` (30s) and `waitingThreshold` (5min) in `server/internal/merger/merger.go` (`CalculateStatus`); idle is the default case beyond `waitingThreshold` (no const)
- **Keep project docs current with code.** Whenever a change adds, removes, or alters a user-facing feature, dependency, command, config, or workflow, update the affected docs in the SAME change — at minimum `README.md`, `CHANGELOG.md` (Keep a Changelog headings), and `CONTRIBUTING.md`, plus any other touched file (`docs/`, `PRIVACY.md`, `SECURITY.md`); third-party notices are generated at release time by `scripts/gen-licenses.sh`, never committed. Stale docs are a defect, not a follow-up. Verify every doc claim against actual code before writing it. Append to the existing `### Added` / `### Changed` / `### Fixed` subsections under `[Unreleased]` — never create a second `### Heading` in the same release section; `task changelog:check` (`scripts/check-changelog-headings.sh`) enforces this as a local gate and in CI.

## Single Source of Truth (SSOT)

**Rule:** Every constant, regex, validation rule, or type that is used in more than one place MUST live in exactly one canonical location. Duplication between implementation branches is forbidden.

**Canonical locations by category:**

| Category | Location | Example |
|---|---|---|
| Shared validation (client + server) | `src/utils/validation.ts` | `SLUG_RE`, `SLUG_PATTERN_MESSAGE`, `slugify()` |
| Shared type constants | `src/types.ts` | `AGENT_STATUSES`, `AgentStatus` |
| Shared UI utilities | `src/utils/format.ts`, `src/utils/sse.ts` | `formatCost` (also marks an incomplete cost), `COST_UNKNOWN_TITLE`; a pipeline run: `runCostUnknown` in `src/utils/taskFormat.ts`; `homeRelative` (home dir as `~`), `SSE_RETRY_DELAY_MS` |
| Shared form helper text (client) | `src/utils/slugHint.ts` | `SLUG_FORMAT_HINT`, `derivedSlugHint` |
| Adding projects: folders of past sessions (client; hand-kept parity with Go `suggestionView` in `server/internal/api/projects/suggestions.go`), a project with its folders | `src/composables/projectSuggestions.ts` | `ProjectSuggestion`, `projectForFolder` (name and slug), `freeSlug`, `chooseFolders`, `createProjectWithFolders`; the dialog: `src/components/AddProjectsDialog.vue` |
| The system's folder dialog (Go; client `src/components/ChooseFolders.vue`) | `server/internal/folderdialog/folderdialog.go` | `Choose`, `Available` (`folderDialog` in `GET /api/config`), `UseNative` (the macOS app: `desktop/folders_darwin.go`, through `serverapp.UseNativeFolderDialog`); the route answers only without a login |
| Shared model/config lists | `src/utils/models.ts` | `AVAILABLE_MODELS`, `latestModel`, `newerModel` |
| Claude model catalog + default models (Go) | `server/internal/claudemodel/catalog.go` | `IDs`, `IsKnown`, `Latest` — never pin a default model ID |
| Counting responses and their usage from a JSONL log (Go) | `server/internal/parser/responses.go` | `Responses` (one count per `message.id`; `Merge` adds a subagent file), `MessageUsage`; a session with its subagents: `SessionUsage` in `parser.go` |
| Which session a response counts for, when a fork copied it (Go) | `server/internal/db/rawrepo/response_owner_repo.go` | `ResponseOwnerRepo.Claim` — the first session read keeps it; the importer reads originals first (`originalsFirst`) |
| Model prices (Go) | `server/internal/pricing/pricing.go` | `ResponseCost` (one response), `EstimateCost` (a total), `HasPricing` — no price means unknown cost, never another model's |
| Usage per session and local day (Go) | `server/internal/history/days.go`, `server/internal/api/cost/handler.go` | `costDays` (split), `FromDays` + `RangeWhere` (every query over a date range) |
| Local day, "last n days", days without usage (client) | `src/utils/localDay.ts` | `localDay`, `lastDays`, `summaryDays`, `ALL_TIME_FROM` |
| Server defaults (Go) | `server/internal/db/defaults.go` | `DefaultStage`, `DefaultStageTimeoutSeconds` |
| Stored time form, always UTC (Go) | `server/internal/db/utctime.go` | `timeParams`, `migrateTimesToUTC` — bind `time.Time` in raw SQL, never a formatted string |
| Server validation (Go) | `server/internal/validation/slug.go` | `SlugRE`, `SlugPatternMessage`, `IsValidSlug` |
| Who may use a connection to an outside service, by spawner and project (Go) | `server/internal/connection/limits.go` | `Limits` (an empty list does not limit; no project never matches a list); of an MCP application: `LimitsOf` in `server/internal/mcpapps/resolve.go` |
| Jira connections and which one reads a ticket (Go; client `src/features/settings/composables/useJiraConnections.ts`) | `server/internal/tracker/connections.go` | `JiraConnections` (resource + one `application_secret` row), `PickJira` (site of a link, project limit, else the user chooses: 409 → `JiraChoiceError` in `src/composables/useTrackerImport.ts`) |
| Which MCP applications (mailboxes) a task may use: set by its routine or a paired browser, never by an agent | `server/internal/api/tasks/application_routes.go` | `MountApplications`; client: `setTaskApplications` in `src/features/pipeline/composables/useTasks.ts`; the list to tick, also for routines: `src/components/ApplicationPicker.vue` |
| Mails that wait for approval (client; hand-kept parity with Go `mailViewDTO` in `server/internal/api/outboundmail/handler.go`) | `src/composables/usePendingMails.ts` | `PendingMail`, `usePendingMails`, `decideMail`, `mailTitle`, `mailboxOf` (what the needs-you list folds by); shown by `src/components/MailApproval.vue`, HTML through `readableMailHtml` in `src/utils/mailHtml.ts` (nothing a mail hides may stay hidden) |
| MCP application reached over HTTP, `${NAME}` in its headers, masked header values (Go; the form: `src/features/settings/serverEntry.ts`, `ServerEntryFields.vue`) | `server/internal/mcpapps/remote.go` | `IsRemote`, `CheckRemote`, `HeaderSecrets`, `MaskHeaders`, `UnmaskHeaders`; how Kontor reaches any server: `Transport` in `catalogue.go` |
| How a draft becomes the mail that is shown, hashed and sent (Go) | `server/internal/mailapproval/draft.go`, `reply.go`, `attachments.go` | `fetchDraft` (all of `content` is under the hash), `reply` (stays in its thread only when `imap_reply_to_email` sends exactly what is shown), `Attachment` |
| Isolated application home (Go) | `server/internal/mcpapps/home.go` | `HomeRootUnder`, `IsolatedHomeEnv`, `WithIsolatedHome`, `RemoveIsolatedHome` |
| Which process holds which session: recorded, named on the command line, else guessed (Go) | `server/internal/parser/own_session.go`, `server/internal/merger/merger.go` | `ownRecord` (the only rule for trusting a record; behind `RecordedSession` for the scan and `OwnSession` for an action), `showsBefore` (a session open in two terminals has one row) |
| Session status as Claude Code reports it: busy/waiting/idle/shell and what it waits for (Go) | `server/internal/parser/pid_session.go` | `ReportedStatus`, `SessionStatus` — the only reader of `status` and `waitingFor` |
| Agent status words, incl. what a session waits for (client) | `src/utils/statusColors.ts` | `agentDisplayStatus`, `statusLabel` (`waits_permission`, `waits_question`, `waits_terminal`) |
| What stops an agent on the user (client) | `src/utils/attention.ts` | `attentionFor`, `blocksOnOperator`, `answerableQuestion` (answered here or only in its terminal) |
| Server status thresholds without a report (Go) | `server/internal/merger/merger.go` | `activeThreshold`, `waitingThreshold` |
| Stopping an agent process (Go) | `server/internal/pipeline/stop_agent.go` | `stopAgent`, `ownsProcess` — nothing else signals a pipeline agent |
| Which pipeline task an agent works for (Go) | `server/internal/pipeline/stop_agent.go` | `AgentTaskID` (before a signal), `RunHoldsAgent` (also sets `sdk.Agent.ManagedBy`) |
| Merge, pull request, discard of a finished task (Go) | `server/internal/pipeline/landing.go`, `push_pr.go` | `MergeTask`, `OpenPullRequest`, `DiscardTask`, `LandingResult`, `RemoteError` (502) — nothing else deletes a task's branch |
| A task's work: branch, base, changed files, what may be done with it (Go) | `server/internal/taskwork/` | `Resolve`, `Check`, `Availability`, `LandingOf`; what a worktree holds that is in no commit: `Unsaved`, `HiddenFiles`; `ShellWord` for a command the user pastes |
| Removing a git worktree (Go) | `server/internal/worktree/worktree.go` | `Runner.Remove` |
| Follow-up request, limits and prompt (Go; client `FollowUpRequest` in `src/features/pipeline/taskWork.ts`) | `server/internal/pipeline/followup.go` | `FollowUpRequest`, `LineComment`, `Validate`, `Prompt`, `withLaterRequests` (what the user asked for since, for the later stages) |
| Following the pull request of a finished task: whose feedback counts, rounds, when it stops (Go) | `server/internal/pipeline/pr_follow.go` | `RunPullRequestFollower`, `PullRequestStopped`, `prAuthor.trusted` |
| Pull request and check output of a task (Go; client `TaskPullRequest`) | `server/internal/pipeline/pr_checks.go` | `LoadPullRequest`, `FailingChecks`, `pullRequestURLRE`; the state of a check run: `CheckSummary.Add` in `server/internal/apps/github/client.go` |
| Masking secrets (Go) | `server/internal/parser/scrub.go` | `ScrubSecrets`; `ScrubKnownSecrets` leaves commit SHAs and paths alone |
| A task's changes, line comments and pull request state (client) | `src/features/pipeline/composables/` | `useTaskChanges` (`parseDiffLines`, `fetchFilePatch`, `commitCount`, `runningActions`), `useLineComments` (`textOf`, `localStorage` `task-comments:<task id>`), `useTaskPullRequest`; provided through `TaskWorkKey` |
| Interrupting and stopping any other local session (Go) | `server/internal/api/agents/control.go` | `ControlHandler` — resolves pid + session ID in a fresh scan and acts only when `parser.OwnSession` (`own_session.go`) and `proc.StartToken` confirm the pair |
| Interrupt and stop controls (client) | `src/features/agents/components/AgentControls.vue` | `AgentControls` — the only place that decides which one an agent gets |
| How a transcript is grouped and summed up, changed files, task count (client) | `src/features/agents/chatEntries.ts` | `groupMessages`, `summarizeCalls` (*Read 6 files, ran 2 commands*), `changedFiles`, `tasksLabel`; one folded line: `ChatFold.vue` |
| Transcript entry, also what a call works on (client; hand-kept parity with Go `parser.OutputMessage` in `server/internal/parser/sessions.go`) | `src/types.ts` | `OutputMessage` (`detail`, `elided`, `toolUseId`) |
| Pipeline stage labels + board columns (client) | `src/utils/stageLabels.ts` | `AGENT_STAGES` (stages with their own spawner and model; hand-kept parity with Go `validStageModelKeys` in `server/internal/api/tasks/pipeline_config_routes.go`), `STAGE_LABELS`, `STAGE_DESCRIPTIONS`, `BOARD_COLUMNS`, `boardColumnOf` (stage → column, R13), `openTaskCount` (Pipeline nav count) |
| Schedule last-run result (client) | `src/utils/scheduleResult.ts` | `scheduleLastResult` |
| Chart axis ticks and day labels (client) | `src/features/insights/chartAxis.ts` | `axisTicks`, `dayLabels` |
| Shared task option lists (client) | `src/utils/taskOptions.ts` | `TASK_PRIORITY_OPTIONS`, `TASK_AUTONOMY_OPTIONS`, `shownAutonomy` (mirrors Go `taskcontrol.IsAllowAll`), `TaskPriority`, `TaskAutonomy` |
| Shared UI component types (client) | `src/components/ui/selectOption.ts` | `SelectOption<T>` |
| Spawner label for an ID with no loaded spawner (client) | `src/utils/spawnerLabel.ts` | `staleSpawnerLabel` |
| Workspace layout rules (client) | `src/features/workspace/layout.ts` | `GRID_COLUMNS`, `ZENTRALE_PAGE_ID`, `PAGE_ID_PATTERN`, `WIDGET_ID_PATTERN`, `DEFAULT_LAYOUT` |
| Workspace layout rules (server, hand-kept parity with the client) | `server/internal/settings/workspace_layout.go` | `workspaceColumns`, `workspacePageID`, `workspaceWidgetID`, caps |
| Widget catalogue (titles, spans, minimums) | `src/features/workspace/widgetSpecs.ts` | `WIDGET_SPECS`, `HUB_WIDGET` |
| Widget components | `src/features/workspace/widgetRegistry.ts` | `WIDGETS`, `widgetIds()` |
| Needs-you placement rule + triage list/gate | `src/composables/needsYouPlacement.ts` | `needsYouPlacement`, `triageListFor`, `triageKeysActive`, `fleetSessionOpen` (an open session hides Fleet's band, so no key acts on it), `FLEET_KINDS`, `bandAgents` (Fleet band without agents whose task is listed) |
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
| Hub link bundling | `src/features/hub/hubLinks.ts` | `bundlePoints`, `traceBundle`, `linksOf`, `isKnowHowLink`, `LINK_BUNDLE_BETA` |
| Obsidian graph response type (client, hand-kept parity with `server/internal/api/obsidian/handler.go`) | `src/features/hub/graphApi.ts` | `GraphResponse` — tuples `[path, mtimeMs]` or `[path, mtimeMs, type]` when type present |
| Cloud account identity + login hint (Go) | `server/internal/cloud/account.go` | `AccountDir` (the exact `CLAUDE_CONFIG_DIR` the CLI child gets, never resolved), `LoginHint`, `TrustHint` |
| Cloud session ID / URL rule (Go) | `server/internal/cloud/sessionref.go` | `sessionIDPattern`, `ParseSessionRef`, `SessionURL` |
| Cloud account readiness (Go; the client reads the server's `ready`) | `server/internal/cloud/runner.go` | `AuthStatus.CloudReady` |
| Bootstrap config, database path, `KONTOR_`/`DASHBOARD_` env lookup (Go) | `server/internal/config/config.go` | `Read` (server and CLI resolve the same paths), `Load`, `LookupEnv` — never `os.Getenv("DASHBOARD_…")` |
| Who is an admin, and the gate for admin routes (Go) | `server/internal/auth/admin.go`, `server/internal/db/repo/user_repo.go` | `NewAdminCheck` (the only rule, also without a login), `RequireAdmin`, `RequireAdminForWrites`, mounted in `router.go`; `EnsureAdmin`, `SetAdmin`; a setting every user may change: `AnyUser` in `settings/registry.go` |
| Env variable name rule (Go) | `server/internal/envsec/envsec.go` | `IsValidName` — every spawner env key is checked with it on save and at spawn |
| Cloud CLI child env allow-list + timeouts (Go) | `server/internal/cloud/runner.go` | `childEnvKeys`, `childEnvLocalePrefix`, `DefaultSendTimeout`, `DefaultAuthTimeout`, `DefaultStartTimeout` |
| Cloud session start rules (Go) | `server/internal/api/cloudsessions/handler.go` | `validateDescription`, `startTitle`, `maxDescriptionBytes`, `maxStartTitleRunes` |
| Topics of the combined stream `GET /api/stream` (client; hand-kept parity with Go `Topic*` in `server/internal/sse/fanin.go`) | `src/composables/sseConnection.ts` | `SSE_TOPICS`, `subscribeSse` — the only `new EventSource` for a permanent stream; a topic joins with `createSseResource` or `subscribeSse` |
| Typed SSE broadcaster + cloud event types (Go) | `server/internal/sse/typed_broadcaster.go` | `TypedBroadcaster[E]`, `CloudSessionEvent`, `CloudSessionCreated/Updated/Deleted` |
| Cloud session API types (client; hand-kept parity with `server/internal/api/cloudsessions/handler.go` `SessionView`, `accounts.go` `accountView` and `remoteAccountView`, `projects.go` `remoteSessionView`, and `server/internal/cloud/list.go` `RemoteSession`) | `src/features/cloud/composables/useCloudSessions.ts` | `CloudSessionView`, `CloudAccount`, `CloudAccountErrorCode` (Go `errorCodeClaudeNotFound` in `accounts.go`), `CloudSessionEvent`, `StartCloudSessionInput`, `StartUnconfirmedError` (Go side: `createBody`), `RemoteCloudSession`, `RemoteCloudAccount` |
| Cloud routine API types (client; hand-kept parity with `server/internal/api/cloudroutines/handler.go` `routineView`) | `src/features/cloud/composables/useCloudRoutines.ts` | `CloudRoutineView`, `FireFailedError`, `FireUnconfirmedError` |
| Insights API types (client; hand-kept parity with `server/internal/api/insights/handler.go` `totals`, `summaryResponse`, `sessionRow`, `sessionsResponse`, `projectRow`) | `src/features/insights/insightsApi.ts` | `InsightsSummary`, `InsightsSessionRow`, `InsightsSessionsPage`, `InsightsProject`, `presetRange` |
| History list API types (client; hand-kept parity with `server/internal/api/insights/history.go` `historyRow`, `historyResponse`) | `src/features/history/historyApi.ts` | `HistorySessionRow` (an Insights row plus `cwd`, `hasTranscript`, `snippet`), `HistorySessionsPage` |
| Search in what was said in a session (Go; the dialog's marks follow it by hand) | `server/internal/parser/search.go` (client: `src/utils/textMatch.ts`) | `TextSearch`, `Snippet`; `splitMatches` — both ignore case and take the text literally |
| Main-session transcripts on disk, running session IDs (Go) | `server/internal/parser/sessions.go`, `server/internal/merger/merger.go` | `SessionFiles`, `SessionCWD`, `IsSessionID`, `Merger.RunningSessionIDs` |
| Table pager (client) | `src/components/ui/TablePager.vue` | `TablePager` |
| GitHub summary API types (client; hand-kept parity with `server/internal/api/github/handler.go` `pullRequestView`, `issueView`, `checksView`, `repoSummary`) | `src/features/cockpit/composables/useGitHubSummary.ts` | `GitHubPullRequest`, `GitHubIssue`, `GitHubChecks`, `GitHubRepoSummary` |
| Routine fire URL rule + request headers (Go) | `server/internal/cloud/routine.go` | `ValidateFireURL`, `RoutineBetaHeader`, `AnthropicVersion` |
| Claude-spawner test + title rule for cloud sessions and routines (Go) | `server/internal/api/cloudsessions/handler.go` | `RunsClaude`, `ValidateTitle` |
| Claude-spawner picker (client; mirrors `RunsClaude`) | `src/features/cloud/claudeSpawners.ts` | `isClaudeSpawner`, `claudeSpawnerOptions`, `useClaudeSpawnerPicker` |
| What the Kontor session may change, and undoing it (Go) | `server/internal/settings/registry.go`, `changes.go` | `Definition.Adjustable` (the only list), `Changes` (`Set`, `Undo`; records the old value before it changes anything) |
| Widgets, minimum sizes and the built-in layout for the Kontor session (Go; hand-kept parity with `widgetSpecs.ts`, `layout.ts`, `themes.ts`, compared by `widgets_test.go`) | `server/internal/settings/widgets.go` | `Widgets`, `DefaultLayout` |
| Changes by the Kontor session (client; hand-kept parity with Go `changeView`, `sse.SettingsEvent`) | `src/features/settings/composables/useSettingChanges.ts` | `useSettingChanges`, `describeChange` |
| Own tiles: versions, approval, the data a tile may read, how one is written (Go) | `server/internal/owntiles/owntiles.go`, `guide.md` | `Store`, `Sources` (hand-kept parity with `TILE_SOURCES`, compared by `owntiles_test.go`), `Guide` |
| How the code of an own tile is closed off: worker, listed elements, policy (Go) | `server/internal/owntiles/frame.html`, `server/internal/api/owntiles/handler.go` | `Page`, `PageScript`, `framePolicy` — tile code never gets a DOM, because a page can send data out past its CSP |
| Own tiles (client; hand-kept parity with Go `owntiles.Tile`, `Version`) | `src/features/workspace/ownTiles.ts`, `ownTileData.ts` | `useOwnTiles`, `shownVersion`, `waitingVersion`, `TILE_SOURCES`, `readSources`; ids and sizes: `OWN_WIDGET_PREFIX`, `OWN_TILE_MIN`, `specOf` in `widgetSpecs.ts` |
| Start without own tiles and plugin add-ons (client) | `src/composables/safeStart.ts` | `safeStart`, `ownCodeStarts` (call it right before code Kontor did not ship runs) |
| Theme in force: the shared one, else this browser's own (client; `public/theme-init.js` follows it) | `src/composables/useTheme.ts` | `useTheme`, `applySharedTheme` |
| Setting labels + preview, beta-channel and skipped-version keys | `src/features/settings/settingLabels.ts` | `SETTING_LABELS`, `PREVIEW_FEATURES_KEY`, `PRERELEASE_KEY`, `SKIPPED_KEY` |
| Setting string to bool (mirrors Go `strconv.ParseBool`) | `src/utils/parseBool.ts` | `parseBool` |
| Claude.ai session URL test (client) | `src/features/cloud/cloudUrl.ts` | `isCloudUrl` |
| Account limits (5h, week) with their forecast (client; the samples come from Go `server/internal/planusage/store.go`) | `src/composables/usePlanUsage.ts` | `usePlanUsage`, `forecastLimit` |
| Shared 429 retry | `src/utils/fetchWithRateLimitRetry.ts` | `fetchWithRateLimitRetry` |
| "Is the user typing" guard | `src/utils/isTypingTarget.ts` | `isTypingTarget` |
| Nav items, groups, counts, page titles | `src/utils/navConfig.ts` | `NAV_GROUPS`, `NAV_ITEMS`, `NavCount`, `viewTitle` (the zentrale page id reads *Ops board*), `navItemTestId`, `navItemSelector` |
| Theme ids, palettes and modes (client) | `src/utils/themes.ts` | `MODES`, `PALETTES`, `THEME_IDS`, `themeId`, `isPaletteId` — each id has a `[data-theme]` block in `src/styles/tokens.css` |
| Icon set | `src/components/ui/icons.ts` (drawn by `AppIcon.vue`) | `ICONS`, `IconName` — every glyph (nav, hub launchers, settings sections, Know-how) is a name here |
| Settings sections, groups, old-id aliases | `src/features/settings/sections.ts` | `SECTIONS`, `groupId`, `resolveSection` (old ids → section + group), `groupVisible`, `groupMatches` (the search); one group shows at a time: `SettingsGroup.vue` |
| Unsaved changes of a project's settings (client) | `src/features/settings/projectDrafts.ts` | `projectDrafts` — kept until saved or discarded |
| Kontor session dock state | `src/composables/kontorDock.ts` | `useKontorDock` (open, pop-out, width), `DOCK_WIDTH`, `DockRef` |
| Kontor dock message rules | `src/features/dock/dockMessage.ts` | `composeMessage`, `kontorConfirms`, `KS_SUGGEST`, `KS_HELLO`, `dockDraft` |
| Cross-page links (Fleet agent, Know-how note) | `src/composables/crossLinks.ts` | `openFleetAgent`, `fleetFocusKey` (a plain sessionId or cloud row key), `openNote`, `noteFocusPath` |
| One primary action per page | `src/composables/primaryAction.ts` | `requestPrimary`, `onPrimary` |
| Note references + note body (client; hand-kept parity with `server/internal/api/obsidian/note.go` `noteRefView`, `noteView`, `noteHitView`) | `src/features/knowhow/noteRefs.ts` | `NoteRef`, `VaultNote`, `NoteHit`, `fetchNoteRefs`, `fetchNote`, `searchNotes`, `useNoteRefs` |
| Know-how list helpers | `src/features/knowhow/knowhow.ts` | `folderChips`, `filterNotes`, `usersOf`, `linkedNotes`, `stripFrontmatter` |
| Note title rule | `src/features/hub/composables/useObsidianGraph.ts` | `titleOf` (exported by the hub barrel) |
| Kontor session state labels | `src/features/mission/composables/useKontorSession.ts` | `KONTOR_STATE_LABELS` |
| Zentrale headline and card rules | `src/features/zentrale/zentrale.ts` | `heroHeadline`, `heroSummary`, `githubCounts`, `recentWrites`, `liveAgents`, `liveStatus`, `agentLabel` |
| Fleet rows and status labels | `src/features/fleet/fleetRows.ts` | `FleetRow`, `agentRow`, `cloudRows`, `rowName`, `FLEET_STATUS_LABEL`, `accountLabel` (an account dir as a notice reads it); its badges: `FleetBadges.vue` |
| Project of a session claude.ai lists (Go) | `server/internal/api/cloudsessions/projects.go` | `setProjects`; the folder of a Remote Control session: `RemoteControlFolders` in `server/internal/parser/remote_control.go`; a remote as `owner/name`: `RepoSlug`, `OriginRepo` in `server/internal/services/cost_project_resolver.go` |
| Fleet sidebar count | `src/features/fleet/useFleetCounts.ts` | `useFleetCounts` (`total`; `needsYou` is the chip count, not the nav badge — the badge is App's visible needs-you list) |
| GitHub fresh items + seen-at | `src/features/github/useGitHubInbox.ts` | `useGitHubFresh`, `SEEN_AT_KEY` (`github-seen-at`) |
| View to page id mapping | `src/composables/useViewState.ts` | `pageIdOf`, `pageView` (the zentrale page id maps to `page:zentrale`, the Ops board; the `zentrale` view is the fixed Zentrale page) |
| Needs-you items: which tasks and agents, identity, failed/finished rule | `src/features/mission/composables/useNextThing.ts` | `rankNextThings` (task rows from the server's `needsUser` + `taskAttentionCause`, `task:<id>` keys, one row per task; `blocked:<sessionId>` for a session at a known permission prompt), `NextThing.key`, `outcomeKey`, `agentOutcome` (exported via the mission barrel) |
| Attention marks (client) | `src/features/mission/composables/useAttentionMarks.ts` | `markSeen` (for good, or with `until` for "later"), `markOutcomeSeen`, `isPutAway`, `visibleNextThings`; the times "later" offers: `laterChoices` in `src/features/mission/laterChoices.ts` |
| Where a task or a notification opens (client; the key and `?open=` come from Go `notify.Message.Path`, the `kontor:open` event from `desktop/notifications_darwin.go`) | `src/utils/openTarget.ts` | `openPlaceOf`, `sessionOf`, `OPEN_LABELS`, `parseOpenKey`, `OPEN_PARAM`, `OPEN_EVENT` |
| What happens with a task next, and its one button (client) | `src/features/pipeline/nextStep.ts` | `nextStepOf`, `otherActions` (drawn by `TaskNextStep.vue`; finished tasks: `TaskOutcomeBar.vue`) |
| A refinement that is still working (client; Go `applyRefineStatus` in `server/internal/api/tasks/handler.go`) | `src/utils/taskAttentionCause.ts` | `isRefining` |
| Needs-you keyboard triage | `src/features/mission/composables/useNeedsYouTriage.ts` | `useNeedsYouTriage` (`focusedKey`, `decide`, `approveAll`) |
| Attention mark key rule + list shape (Go) | `server/internal/api/attention/handler.go` | `keyPattern` — key builders in `useNextThing.ts` (`outcomeKey`) must stay inside it |
| Fleet filter partition | `src/utils/agentGroup.ts` | `FLEET_FILTERS`, `FleetItem`, `fleetMatches`, `fleetCounts` |
| Needs-you injection keys, load state + its words | `src/composables/openTask.ts` | `NEEDS_YOU_FOCUS`, `NEEDS_YOU_QUEUES`, `FINISHED` (done, not waiting: never counted as needs-you), `NEEDS_YOU_LOAD` (an empty list is "all clear" only when `ready`), `NEEDS_YOU_UNKNOWN` |
| Who may answer a permission prompt without a login (Go) | `server/internal/pairing/pairing.go` | `NewCode`, `SignDecision`, `FragmentKey`, `ProofHeader`, `Paired` (what a proof covers); `Handler.Require` in `http.go` is the gate; where only some changes of a route need pairing, `Handler.Recognize` and `Confirmed` |
| How long a permission prompt is held, and when it is gone (Go) | `server/internal/api/hooks/hold.go` | `openHold`, `watch`, `shortHold`, `longHold` (stays under the script's curl limit, which stays under the hook timeout in `hookinstall.go`) |
| Pairing of this browser (client; hand-kept parity with Go `pairing.FragmentKey`, `pairing.ProofHeader`, `pairing.Paired`) | `src/composables/usePairing.ts` (key storage: `pairingStore.ts`) | `usePairing`, `postDecision`, `sendDecision` — every answer to a permission prompt or capability ask, and every change that needs pairing, goes through them |
| Hidden characters written out for a decision (Go) | `server/internal/sanitize/sanitize.go` | `Reveal` — never drop one from what a user approves; `ForStorage` and `ForDisplay` are for other text |
| Reading a listed or allow-listed file without following a symlink (Go) | `server/internal/cmdscope/enumerate.go` | `OpenRegular` |
| Held permission prompt with Allow and Deny (client) | `src/components/HeldPermission.vue` | `HeldPermission`, `PairingHint` |
| Question a session waits with, answered here (client) | `src/components/AgentQuestion.vue` | `AgentQuestion` — used by the triage band and the session's conversation |
| Held AskUserQuestion calls (ACP + hook), outcome validation (Go) | `server/internal/heldquestion/broker.go` | `Broker`, `Outcome`, `Answer`, `ActionAnswer`, `ActionSkip` |
| Held permission reply + permission label (client) | `src/composables/heldPermission.ts` | `answerHeldPermission`, `permissionLabel` |
| Held question reply (client; hand-kept parity with Go `heldquestion.Outcome`) | `src/utils/answerQuestion.ts` | `HeldQuestionOutcome`, `sendHeldQuestionAnswer`, `QuestionGoneError` |
| Default ACP agent version, archives + sha256 (Go) | `server/internal/acpagent/install.go` | `Version`, `NpxPackage`, `archives`, `EnsureDefault` |
| Claude Code hook install/check, shared by CLI and API (Go) | `server/internal/hookinstall/hookinstall.go` | `NewCommand`, `Install`, `Check`, `State` |
| Hooks bridge view (client; hand-kept parity with Go `hooks.bridgeView`) | `src/features/settings/composables/useHooksBridge.ts` | `HooksBridge`, `useHooksBridge`, `offerHooksUpdate` |
| Notification events, item rules (mirrors `useNextThing.ts`), waiting and summarising (Go) | `server/internal/notify/items.go`, `wait.go`, `sender.go` | `Events`, `taskItem`, `agentItem`, `wait` (when two prompts of a session are the same), `Sender`; event → setting: `eventSettings` in `serverapp/di_notify.go` |
| Desktop notifications of the macOS app, permission and its wording (Go) | `server/internal/notify/native.go` | `Native`, `UseNative` (called by `desktop/main.go` through `serverapp.UseNativeNotifications`), `DesktopReachable` |
| URL schemes a link may open from the macOS app (C; the editors follow `EDITOR_SCHEMES` in `src/utils/worktree.ts` by hand) | `desktop/window_darwin.go` | `opensOutside` |
| Public-address rule for a URL the user enters (Go) | `server/internal/httputil/public.go` | `PublicAddress`, `TransportTo` (checks the address dialled); the webhook: `CheckWebhookURL` in `server/internal/notify/webhook.go` |
| Calendar sources, iCal reading, meeting links (Go) | `server/internal/calendar/` | `Service` (`Agenda`, `Sources`), `KeyFeeds`, `icalEvents`, `joinURL`, `UseNative` (the macOS app: `desktop/calendar_darwin.go`, through `serverapp.UseNativeCalendars`); the routes exist only without a login |
| Calendar API types (client; hand-kept parity with Go `calendar.Event`, `Agenda`, `Sources`), what the card shows | `src/features/calendar/` | `CalendarEvent`, `Agenda`, `CalendarSources`, `agendaView` |
| Notification channel view (client; hand-kept parity with Go `notify.Status`, `notify.Result`) | `src/features/settings/composables/useNotifications.ts` | `NotificationChannelStatus`, `NotificationResult`, `useNotifications` |
| Release check, install method and why a copy cannot replace itself, SemVer pre-release order, beta channel (Go) | `server/internal/update/update.go` | `Checker`, `Status`, `Progress`, `State*`, `Release`, `Method*`, `blocked`, `LatestURL`, `ReleasesURL`, `parse`, `newer` |
| Running an update: download, checksum, cancel, replacing the binary (Go) | `server/internal/update/apply.go` | `Start`, `Cancel`, `beginInstall` (no cancel after it); replacing the macOS app: `installApp`, `appSigner`, `checkAppArchive` in `app.go` |
| Opening the macOS app again after this process ends (Go) | `server/internal/restart/restart.go` | `OpenAfterExit`, `Controller.TriggerExit` |
| Update status and progress, the open update dialog (client; hand-kept parity with Go `update.Status`, `update.Release`, `update.Progress`) | `src/features/settings/composables/useUpdate.ts` | `UpdateStatus`, `UpdateProgress`, `useUpdate` (`dialogOpen`, `follow`); the dialog: `src/features/settings/components/UpdateDialog.vue` |
| Release notes = the version's CHANGELOG.md section | `scripts/release-notes.sh`, `scripts/release-prepare.sh` | `task release:notes`, `task release:prepare` |
| Released version = `version` in `package.json` on `main`; a merge that changes it releases | `scripts/release-tag.sh` (run by `.github/workflows/tag.yml`) | `release-tag-test.sh` |

**Client and server are different languages — no cross-import.** The Vue client (TypeScript) and the Go server each keep their own copy of a shared rule; Go cannot import TS. Where a rule must agree on both sides (e.g. the task-slug pattern), keep `server/internal/validation/slug.go` and `src/utils/validation.ts` in parity by hand — there is no shared module. The workspace layout rules are the second hand-kept TS↔Go pair, between `src/features/workspace/layout.ts` and `server/internal/settings/workspace_layout.go`. The cloud session view, account and event types are the third and fourth, between `src/features/cloud/composables/useCloudSessions.ts` and `server/internal/api/cloudsessions/` (`SessionView`, `accountView`, and `createBody` against `StartCloudSessionInput`) plus `server/internal/sse/typed_broadcaster.go` (`CloudSessionEvent`). The cloud routine view is the fifth, between `src/features/cloud/composables/useCloudRoutines.ts` (`CloudRoutineView`) and `server/internal/api/cloudroutines/handler.go` (`routineView`). The attention marks view (`{baseline, marks:[{key, seenThrough, until?}]}`) is the sixth, between `src/features/mission/composables/useAttentionMarks.ts` and `server/internal/api/attention/handler.go`. The attention event is the seventh, between `AttentionEvent` (client, `useAttentionMarks.ts`) and `sse.AttentionEvent` (Go, `server/internal/sse/typed_broadcaster.go`). The held question reply is the eighth, between `HeldQuestionOutcome` (client, `src/utils/answerQuestion.ts`) and `heldquestion.Outcome` (Go, `server/internal/heldquestion/broker.go`). The hooks bridge view is the ninth, between `HooksBridge` (client, `useHooksBridge.ts`) and `bridgeView` (Go, `server/internal/api/hooks/install.go`). The update status is the tenth, between `UpdateStatus` and `UpdateProgress` (client, `useUpdate.ts`) and `update.Status` and `update.Progress` (Go, `server/internal/update/update.go`). The Insights API types are the eleventh, between `src/features/insights/insightsApi.ts` and `server/internal/api/insights/handler.go`. The GitHub summary view is the twelfth, between `src/features/cockpit/composables/useGitHubSummary.ts` and `server/internal/api/github/handler.go`. The note references and note body are the thirteenth, between `src/features/knowhow/noteRefs.ts` (`NoteRef`, `VaultNote`, `NoteHit`) and `server/internal/api/obsidian/note.go` (`noteRefView`, `noteView`, `noteHitView`). The History list is the fourteenth, between `src/features/history/historyApi.ts` and `server/internal/api/insights/history.go` (`historyRow`). The stream topic names are the fifteenth, between `src/composables/sseConnection.ts` (`SSE_TOPICS`) and `server/internal/sse/fanin.go` (`Topic*`). The notification channel view is the sixteenth, between `src/features/settings/composables/useNotifications.ts` and `server/internal/notify/sender.go` (`Status`, `Result`). The pairing names are the seventeenth, between `src/composables/usePairing.ts` and `server/internal/pairing/pairing.go` (`FragmentKey`, `ProofHeader`, the text a proof covers). The task work types are the eighteenth, between `src/features/pipeline/taskWork.ts` and `server/internal/api/tasks/changes_routes.go`, `server/internal/taskwork/` and `server/internal/pipeline/` (`followup.go`, `pr_checks.go`). The project suggestions are the nineteenth, between `src/composables/projectSuggestions.ts` (`ProjectSuggestion`) and `server/internal/api/projects/suggestions.go` (`suggestionView`). The pending mail is the twentieth, between `src/composables/usePendingMails.ts` (`PendingMail`) and `server/internal/api/outboundmail/handler.go` (`mailViewDTO`). The calendar types are the twenty-first, between `src/features/calendar/calendarApi.ts` and `server/internal/calendar/` (`Event`, `Agenda`, `Sources`). The Jira connection is the twenty-second, between `src/features/settings/composables/useJiraConnections.ts` (`JiraConnection`) and `server/internal/api/tracker/jira_connections.go` (`jiraView`). The setting changes are the twenty-third, between `src/features/settings/composables/useSettingChanges.ts` (`SettingChange`, `SettingsEvent`) and `server/internal/api/settings/handler.go` (`changeView`) plus `server/internal/sse/typed_broadcaster.go` (`SettingsEvent`). The own tiles are the twenty-fourth, between `src/features/workspace/ownTiles.ts` and `server/internal/owntiles/owntiles.go` (`Tile`, `Version`).

**How to apply:** Before adding any constant or utility function, grep the codebase for existing implementations. If one already exists, import it — never copy it. If adding a new shared value, put it in the canonical location first, then import everywhere.

## Testing Strategy

- **Unit:** Vitest — `pnpm test` / `pnpm test:watch`
- **E2E:** Playwright — `pnpm test:e2e` (auto-starts its own server on port 13199; never reuses a running dashboard)

## Commit Convention

- Conventional Commits: `feat:`, `fix:`, `refactor:`, `init:`
- Feature branches: `feat/*`
- PRs merged to `main`
