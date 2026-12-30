# Task Pipeline Architecture

The Task Pipeline subsystem (`server/internal/pipeline/`, `server/internal/api/tasks/`, `server/internal/db/repo/`, `server/internal/proc/`) follows a strict layered architecture with callback-based decoupling. See [ADR-0001](../docs/architecture/adr/0001-sqlite-for-task-pipeline.md) for why SQLite was added and [ADR-0002](../docs/architecture/adr/0002-runner-slot-priority-model.md) for the runner-slot priority model used by the driver loop.

## Key Pipeline Modules (`server/internal/pipeline/`)

- `orchestrator.go` — `PipelineOrchestrator` struct implementing the state machine, `Run()` driver loop, `ProgressTask()` per-task lock, completion finalization, and spawning of the next batch of tasks via the scheduler.
- `stage_handlers.go` — `agentStageHandler` struct and the `StageHandler` interface; produces real handlers spawning detached Claude processes via `Execute()`. Non-agent stages (backlog, approval) override the default behavior.
- `stage_prompts.go` — per-stage prompt builders. Each `PromptBundle` consists of `SystemPrompt` and `UserPrompt` strings. User prompts end with a `` ```json `` block defining the output schema contract.
- `spawner.go` — spawns the stage agent via `SpawnAgentOptions`, writes agent settings, injects dashboard-channel MCP. Supports both native Claude spawns and adapter-based spawns (Ollama, OpenAI, custom). See [ADR-0003](../docs/architecture/adr/0003-pluggable-spawners.md) for the spawner dispatch model.
- `completion_detector.go` — converts a dead PID + session JSONL into a next/retry/fail decision. Strict per-stage schema validators (`ValidateStageOutput`) with injectable dependencies for tests.
- `session_reader.go` — reads the last assistant turn from a session JSONL, extracts the `` ```json `` block, falls back to newest-by-mtime session discovery only for a run spawned before runs named their own session (see *Run Sessions*). Scans all known `CLAUDE_CONFIG_DIR` directories.
- `session_manager.go` — lightweight wrapper for stage_run mutations; the core `IsPidAlive` check has been extracted to `proc.IsPidAlive` (see [ADR-0009](../docs/architecture/adr/0009-proc-leaf.md)).
- `project_check.go` — runs the project's check command after an implementation, see *Project Check*.
- `try_out.go` — starts the project's app for a picture, see *Try-out*.
- `types.go` — `StageTransition` sealed interface (concrete types: `NextTransition`, `DoneTransition`, `FailTransition`, `WaitUserTransition`, `IterateTransition`, `OnHoldTransition`, `AsyncRunningTransition`, `RequeueTransition`, `RateLimitedTransition`), `StageContext` with injected side-effect callbacks.

## Orchestrator Collaborators (Dependencies Injected into PipelineOrchestrator)

Extracted as separate components to satisfy [ADR-0001](../docs/architecture/adr/0001-sqlite-for-task-pipeline.md) (single-writer bound) and improve testability:

- `configCache` — caches pipeline_config rows with a short TTL, avoids repeated DB queries per tick. Used by `scheduler`, `modelResolver`, and config-read routes.
- `modelResolver` — applies precedence (task/spawner override → project-scoped config → global config → coded default) to resolve the LLM model for each stage. See `model_resolver.go`.
- `stageRunService` — abstraction over `repo.StageRunRepo` for all stage_run persistence within the pipeline. Ensures a single point of mutation.
- `scheduler` — `Pick()` selects the next tasks to spawn based on `maxParallelOrchestrators` config, priority, rank, and dependency constraints. See [ADR-0002](../docs/architecture/adr/0002-runner-slot-priority-model.md) and `scheduler.go`.

## Stage Output Routing

`server/internal/api/tasks/handler.go` — REST route layer that drives `ProgressTask()` for manual advances, task creation, and resume-from-user flows.

`server/internal/api/tasks/permission_request_routes.go` — handles permission request resolution, granting, and bulk-grant flows. Calls `ProgressTask()` with `ProgressOpts` to restart runs after grants.

## Process Liveness (ADR-0009)

`server/internal/proc/` — leaf package holding `IsPidAlive(pid)`, extracted from the orchestration core because `db/rawrepo` and `api/tasks/{enrich,analyze}_routes.go` needed it without importing the full pipeline. The leaf depends only on stdlib and `platform/` constants. See [ADR-0009](../docs/architecture/adr/0009-proc-leaf.md).

## Stopping an Agent

`server/internal/pipeline/stop_agent.go` is the only place that signals an agent; the time limit, the budgets, the sweeps, the checkpoint revert, cancel, complete, delete and the dependent cascade all go through `stopAgent`/`stopRun`:

- Whatever the agent used since the last tick is booked on the run once it is gone (`bookStoppedRun`), but never on a run that had ended before: a later one may share its session.
- It signals the process group (SIGTERM, then SIGKILL for whatever is left once the agent has exited or after 3 s) and returns when the agent is gone. An HTTP/ACP adapter call has no recorded PID; it is stopped through its spawn context.
- `ownsProcess` guards every signal: a PID is reused by the system, so `stage_runs.pid_start` (`proc.StartToken`, written with the PID) must still match. A run without it (from before that column, or unreadable at the spawn) is matched by process group and start time, and only while it has not ended. Liveness for *status* still goes by PID alone (`proc.IsPidAlive`).
- `cancelOpenStageRuns` writes `cancelled` on the runs **before** it stops the agents, so a tick that sees the exit leaves the run alone. `applyTransitionWrites` refuses to overwrite a `cancelled` run and to record a started agent on a terminal or deleted task; `abandonSpawn` then stops that agent. Every other status promotion that works from a snapshot is conditional (`UpdateStageRunInput.IfStatus`).
- `recoverRunningStageRuns` stops an own agent that is still alive on a `cancelled` run: the server went down between the write and the stop.
- `applyTransition` reads before it writes, so `OrchestratorOptions.Client` is the write client (BEGIN IMMEDIATE). On the ordinary one any concurrent commit fails the transaction (SQLITE_BUSY_SNAPSHOT), and a failed "running" transition costs a healthy agent.
- Cancel and complete go through `NotifyTaskTerminated`; delete through `StopTask`, which cancels the task first but does not cascade to dependents.

## Run Sessions

A native Claude run names its session up front: `--session-id <stage_run id>`, recorded as `session_id` together with the PID. A respawn of the same row that finds no session to resume gets a new ID (`newSessionID`, UUID version 5), because claude refuses one already in use. Never look for "the newest session in the folder": a job runs in the project folder itself, so that file may be the user's own conversation. A later run of the same stage continues the newest session on disk with `--resume <id>` and records that ID, but only when Kontor named it: the ID of one of the task's runs, or a version 5 one (`resolveResumeSessionID`); several runs can therefore share one `session_id`, the newest one owns it (`GetBySessionID`), and `updateTokenUsage` charges each for what followed the run's creation (`parser.SessionUsage(path, run.CreatedAt)`), on every tick and at exit. HTTP/ACP/custom adapters get no such flag.

A resumed `self_review` or `finalization` would judge the work it already saw, so these two resume only a run that did not finish and has no run of another stage after it. A resumed implementation gets `PromptBundle.ResumeNote` (the review findings) besides the instruction to go on.

## Follow-up

`FollowUp` (`server/internal/pipeline/followup.go`) reopens a `done` task, or one whose latest run failed, cools down or waits for the user: back to `implementation` with a new pending run that carries the request.

- Stage, metadata, run and audit event are one transaction, which checks the preconditions again. Otherwise a tick in between starts a run without the request or cancels the run of a task that still reads as done.
- Unread text of the run before comes along (`withUnheard`, up to 64 KB). Self-review, finalization and an implementation without a session to resume get all requests of the implementation runs (`withLaterRequests`, 64 KB in all, the oldest go first).
- The cleanup of the finished run may come late. `cancelOpenStageRuns` and `cleanupTerminalWorktree` read the task again and leave a reopened one alone; `lockWorktree` keeps cleanup and follow-up apart. Lock order: task mutex, then worktree lock.
- With a pull request on record the branch is fast-forwarded from origin first, in a worktree only when it is clean. A failure is logged and stops nothing, except a checkout that failed halfway or was killed: an agent must not start in that worktree. The task's metadata records it (`half_checkout`), and until the worktree is clean, or gone or replaced, a follow-up or a retry is refused and a run the tick starts fails; Kontor doesn't clean it itself. A follow-up is also refused while the worktree has an `index.lock`.
- A task that had a branch of its own, which is gone now, is refused: its next worktree would start a new branch without the earlier work. After a local merge that is what should happen.
- A run without a session ID or without any usage never got to its request; the next run takes it over (`unheardPrompt`).
- `pr_checks.go` asks GitHub through `gh` for the pull request in `metadata.pr_url` and for the logs of failed checks. A client can write that URL, so `pullRequestURLRE` decides what reaches `gh`, and only github.com or the host of `origin` is asked: `gh` sends `GH_ENTERPRISE_TOKEN` to any other host it is given. Check output goes to the agent between markers with a random value, with known secret patterns masked (`parser.ScrubKnownSecrets`).

## Pluggable LLM Adapters (ADR-0005)

`server/internal/llmadapter/` — leaf package holding `LLMSpawner` and concrete adapters (Claude/Ollama/OpenAI/custom command). Extracted from `pipeline/` to break upward edges (`refine/ → pipeline`, `api/adapters → pipeline`). `stage_handlers.go::Execute` dispatches via `llmadapter.NewLLMSpawnerFromSpawner()` when `spawner.AdapterType` is non-empty. See [ADR-0005](../docs/architecture/adr/0005-llmadapter-leaf.md).

## Runner Slots

`maxParallelOrchestrators` (pipeline_config key, default 3) is the **global** cap on concurrently-driven tasks — it applies to every agent-driven stage, not just `implementation`. Agent-less stages (`backlog`, `ready`) bypass the cap. See ADR-0002 for the pickup priority order (silver-bullet → furthest stage → priority → rank → createdAt) and the sticky-run invariant. `rank` is the manual drag-and-drop order set via the Kanban board (`POST /api/tasks/{id}/rank`), a gap-based float seeded from createdAt; it breaks ties within the same priority tier.

## Stage Timeout

`stageTimeoutSeconds` (pipeline_config key, default 1800) is enforced by the orchestrator's tick loop in `progress_guards.go`. If a stage agent's PID is still alive after this many seconds, the orchestrator stops the agent (see *Stopping an Agent*) and applies a `fail` transition, freeing its runner slot. Set to `0` to disable. Written via `UPDATE pipeline_config SET value='3600' WHERE key='stageTimeoutSeconds'` (or INSERT if absent).

## Project Check

`project_check.go`: when an implementation run ends with a `next` transition and its project has a `check_command`, Kontor runs it off the tick loop and `afterProjectCheck` decides: passed → the original transition; failed → `next` to `implementation` (the new run's prompt carries the output, `withProjectCheck`), at `maxReviewCycles` failures in a row `wait_user`; could not run → `wait_user`. The result is `stage_runs.check_result` (`projectcheck.Result`).

- The run stays `running` with a dead PID meanwhile. `afterRunInFlight` (shared with the final push) keeps the tick, `ProgressTask`, follow-ups and landing away from it; `stopAfterRunWork` ends it before a worktree cleanup or a checkpoint revert.
- After a restart nothing is in flight, but `check_result` or `try_result` is set (`agentFinished`): `DecideRecovery` leaves such a run alone and the next tick runs both again.

## Try-out

`try_out.go`: with a `start_command` on the project, `startProjectCheck` goes on after a passed (or absent) check: it starts the app with a free port in `PORT`, polls the page until it answers below 500, takes a picture with an installed browser (`server/internal/appshot`), and stops the app. The page is `previewPath` from the implementation's result (`withTryOut` asks for it), else `/`. The result is `stage_runs.try_result`; it never changes the transition. The picture is the one `task_screenshots` row of the task.

## Auto-Requeue (Self-Healing)

Infra-class stage-run failures are automatically requeued instead of parking on `needsUser`.

**Failure classification:**

| Class | Examples | Action |
|---|---|---|
| `Infra` | process killed, no session JSONL, unparseable output, quota/session-limit error | auto-requeue |
| Schema | stage output fails schema validation | iterate → wait_user (existing path, unchanged) |
| Hard (budget exhausted) | `retry_count >= maxAutoRetries`, or `rate_limit_retry_count >= maxRateLimitRetries` | hard `failed` → needsUser |

**Stage-run statuses `requeued` / `rate_limited`:** the run is updated in place (same row, no new iteration) with a `next_retry_at` cooldown timestamp. A rate-limit error (429/529/503) parks the run as `rate_limited`, increments `rate_limit_retry_count` and uses the `rateLimitBackoffSeconds` backoff and the `maxRateLimitRetries` budget; any other infra failure parks it as `requeued` and increments `retry_count` against `maxAutoRetries`. The two counters are independent, so rate-limit pauses never spend the infra budget. Both are non-blocking — `needsUser` excludes them — and both are listed once in `cooldownStageRunStatuses` (`stage_run_service.go`).

**Lifecycle:**

```
running
  │ infra fail, retry_count < maxAutoRetries
  ▼
requeued  ──(cooldown elapsed, sweep promotes)──►  pending  ──(picker)──►  running
  │
  │ retry_count >= maxAutoRetries
  ▼
failed  →  needsUser
```

**Tick order (required):** finalize completed runs → awaiting-user sweep → orphan sweep → requeue sweep (`sweepRequeueableRuns`) → picker. The requeue sweep promotes cooldown-elapsed `requeued` / `rate_limited` runs back to `pending`, clearing `started_at`/`pid`/`next_retry_at`/`output` (keeping `retry_count`). Clearing `output` matters: `DetectCompletion` treats a non-empty output as a tool-written stage result, so leftover requeue bookkeeping would otherwise complete the respawned run and advance the task. The picker skips both statuses during cooldown.

**Config keys:**

| Key | Default | Description |
|---|---|---|
| `maxAutoRetries` | `3` | Max infra-retries before hard fail |
| `retryBackoffSeconds` | `60` | Linear backoff; `next_retry_at = now + retryBackoffSeconds × attempt` |
| `rateLimitBackoffSeconds` | `600` | Backoff for rate-limit errors (API quota, usage limit) |
| `maxRateLimitRetries` | `36` | Max rate-limit retries before hard fail |

All keys are readable via `GET /api/pipeline/config` and writable via `PUT /api/pipeline/config`. Validation enforces sensible bounds.

**UI:** a distinct "Retrying N/max · next retry in Xs" chip is shown while a run is in `requeued` or `rate_limited` status.

## Spawner Resolution

`server/internal/services/spawner_resolver.go` resolves the effective spawner for a stage agent using the following precedence:

```
task.spawner_id ?? task.project.default_spawner_id ?? spawner WHERE is_default ?? slug claude-default
```

Resolution happens once, immediately before `exec`, inside `server/internal/pipeline/spawner.go::spawnStageAgent()`. The deployment-wide default is the row flagged `is_default` (exactly one at a time, enforced by `SpawnerRepo.SetDefault` in a clear-all-then-set-one transaction; the `claude-default` slug is the ultimate backstop if no row is flagged). The same `is_default`-then-slug fallback is mirrored in `server/internal/cmdscope/request_scope.go` for the config-enumeration scope.

`claude-default` is seeded as the initial default and stays an un-deletable backstop. **Built-in spawners are editable** (name/command/args/env/model/description) but their **slug is immutable** and they **cannot be deleted**; the current default also cannot be deleted (`ErrSpawnerIsDefault`) — pick another default first. Mark a different spawner default via `POST /api/spawners/{id}/default`.

**Env-merge order:** custom-spawner `env` is applied first; dashboard vars (`DASHBOARD_*`, `CLAUDE_*`) are overlaid afterward and always win. `DASHBOARD_JWT_SECRET` and `DASHBOARD_HOOKS_SECRET` are never forwarded to spawned agents.

**Command allow-list:** the `spawners.command` field is validated by `services.ValidateSpawnerCommand` in `server/internal/services/spawn_policy.go` at create/update time and again on the agent spawn path — one authority, no cross-package cycles. Bare names (`claude`, `claude-code`, `npx`) are allow-listed; absolute paths must `EvalSymlinks`-resolve and sit under a trusted bin dir (`/usr/bin`, `/bin`, `/usr/local/bin`, `/opt/homebrew/bin`, `~/.local/bin`, the resolved `claude` dir). Resolving symlinks before the trust check closes the symlink-into-`/tmp` bypass. Extend both sets via `DASHBOARD_SPAWNER_ALLOWED_COMMANDS` (comma-separated — bare names extend the name list, absolute paths add trusted dirs). CRUD requires the `keys:manage` MCP scope.

**Adapter dispatch:** the resolved Spawner row also carries an `adapter_type` field. `server/internal/pipeline/stage_handlers.go::agentStageHandler.Execute()` reads it and dispatches accordingly: `claude` (or empty) → native subprocess via `SpawnStageAgent`; any other value → adapter built via `llmadapter.NewLLMSpawnerFromSpawner(row)` followed by `LLMSpawner.Spawn(...)`. Custom rows require a non-empty `command` column.

See [ADR-0003](../docs/architecture/adr/0003-pluggable-spawners.md) for full rationale, security model, and alternatives considered.

## Awaiting-User Sweep

`sweepAwaitingUserRuns()` in `server/internal/pipeline/sweeps.go` reaps `awaiting_user` stage_runs whose agent process has died or whose wallclock time has exceeded the configured limit.

`awaitingUserTimeoutSeconds` (pipeline_config key, default 14400 = 4h) governs the sweep. Two zombie modes are reaped: (1) any `awaiting_user` stage_run whose PID is gone is immediately marked `failed` (stage timeout itself only inspects status='running' runs, so without this sweep dead-PID awaits would stay zombie forever); (2) any `awaiting_user` run whose PID is still alive but whose `started_at` is older than this limit is stopped and failed — defends against agents that busy-wait via shell polling loops (`until [ -e /tmp/x ]; do sleep N; done`) instead of yielding to the `request_permission` MCP gate. Set to `0` to disable the wallclock branch (the dead-PID branch always runs).

`mailApprovalTimeoutSeconds` (default 259200 = 72h) governs a run that waits for the approval of a mail (`request_send`, `server/internal/mailapproval`): undecided mails expire unsent and the task is resumed, not failed. Such a run stays in `awaiting_user` even when its agent reports the stage done (`HasMailFn`), and carries `mailapproval.WaitReason`.

## Orphan Sweep

`sweepOrphanRuns()` in `server/internal/pipeline/sweeps.go` runs every tick after the awaiting-user sweep and reaps four zombie modes that the status-specific sweepers leave behind: (1) any non-terminal stage_run (any of `pending`/`running`/`awaiting_user`/`on_hold`) whose parent task is parked at `done`/`cancelled`/`on_hold` — covers cancel-cascade and on_hold-cascade leaks where the dependency cascade flips `task.currentStage` without touching the in-flight stage_run; stops any live agent and marks the run `cancelled` (`failed` for `on_hold`); (2) any `on_hold` stage_run with a dead PID; (3) any `pending` stage_run that has not been promoted to `running` within 5 minutes (orchestrator-crash escape hatch — healthy pendings transition within milliseconds); (4) any `running` stage_run whose `started_at` predates this orchestrator process — recovers a run left behind by a crashed orchestrator. The verdict comes from `DecideRecovery`, the same authority `recoverRunningStageRuns` uses at startup: a live PID is left alone, a run with a `session_id` is re-queued to `pending` so it can be respawned with `--resume`, and only a run without one (an HTTP/ACP adapter) is failed; if the session file was never written, the respawn starts fresh. The sweep covers what the startup pass structurally cannot — a run whose process was still alive during recovery and died afterwards. The process-lifetime guard is load-bearing: an HTTP-adapter stage legitimately runs with no local PID (`AsyncRunningTransition{PID: 0}`), so a nil PID alone must never be treated as evidence of a zombie. Combined with the awaiting-user sweep, every non-terminal stage_run status across every agent-driven stage now has a watchdog branch — the sweep is stage-agnostic by construction (filters on stage_run.status, not stage value).

## Multi-Spawn Re-entry Guard

`runProgressTaskLocked()` in `server/internal/pipeline/progress_guards.go` checks after `ensureStageRun` whether the returned stage_run is already `status='running'` with a live PID, and if so returns it without invoking `handler.Execute()` again. This blocks the user-grants-many-permissions cascade where the resolve route's conditional (shouldRestartRun=false because the resolved run is already failed from a prior grant's kill+restart) calls `progressTask()` and would otherwise spawn another claude process on top of the running one. The guard also leaves `started_at` untouched on re-entry so the awaiting-user / stage timeout windows continue to count from the original spawn.

## Lingering-Pending Gate

`runProgressTaskLocked()` checks **BEFORE** `ensureStageRun` whether the most recent stage_run on the current stage either (a) is terminal (`done`/`failed`) OR (b) is `awaiting_user` with a dead PID (zombie awaiting that `sweepAwaitingUserRuns` will reap on its next tick), AND still has unresolved `permission_request` rows attached. If so it returns null without spawning. Defense-in-depth against the same cascade as the re-entry guard, but from the opposite direction: re-entry guard catches a 2nd-spawn-on-top-of-running run; this gate prevents a 2nd spawn after the first run was killed-and-failed while sibling pendings were still waiting on the dead run, AND closes the synchronous-resolve-vs-tick-driven-sweep race for zombie awaiting_user runs. Surfaced to the UI as `task.blockedByPendingPermissions` (computed in `api/tasks/enrich.go`) so the kanban card and task modal show why the task is parked instead of looking generically "stuck".

## DB-Level Invariant: One Running Stage_run per Task (V7)

`migrateV7OneRunningRunPerTask` adds a partial unique index `idx_stage_runs_one_running ON stage_runs(task_id) WHERE status = 'running'`. Defense-in-depth catching multi-spawn cascades at the DB level if a future code path bypasses the runtime re-entry guard or the per-task lock. SQLite throws `SQLITE_CONSTRAINT_UNIQUE` instead of letting two parallel agents burn tokens on the same task. Pre-flight check in the migration aborts loudly (with the offending task IDs in the message) if a legacy DB already contains duplicate running rows. Iterate-flow is safe by construction: OLD → done is committed BEFORE NEW → pending is created, and NEW only flips to running on the next `ProgressTask()` call when OLD is no longer running.

## Schema Validation + Retry

Every agent-driven stage's output is validated against a strict per-stage schema in `completion_detector.go::ValidateStageOutput()`. A schema mismatch on the first iteration → `IterateTransition` with the validation error and the rejected payload fed back into the next prompt; a second failure → `WaitUserTransition`. Hard failures (no session, no parseable JSON) → `FailTransition` immediately without retry.

## Layer Direction (No Upward Imports)

```
cmd/serve/main.go + di.go   ← composition root only
        │
        ├── api/tasks/                may import: db/repo, pipeline (ProgressOpts + allowlist), services
        ├── mcp/tools/                may import: db/repo, pipeline (ProgressOpts + allowlist), services
        ├── pipeline/                 may import: db/repo, db/ent, services, llmadapter
        ├── services/                 may import: db/repo, db/ent, auth, paths, platform
        ├── llmadapter/               may import: db/ent only (leaf)
        ├── proc/                     may import: stdlib + platform only (leaf)
        ├── db/repo/                  may import: db/ent only
        └── plugin/                   may import: auth only
```

`proc/` holds `IsPidAlive()` (process-liveness probe), extracted from `pipeline/` (see [ADR-0009](../docs/architecture/adr/0009-proc-leaf.md)). It depends only on stdlib and `platform/`.

`llmadapter/` is a leaf package holding pluggable-spawner transports (`LLMSpawner`, `StreamingLLMSpawner`, `LLMSpawnArgs`, `NewLLMSpawnerFromSpawner`, `AvailableAdapters`). It was extracted from `pipeline/` (see [ADR-0005](../docs/architecture/adr/0005-llmadapter-leaf.md)) to delete upward edges (`refine/ → pipeline`, `api/adapters → pipeline`). `pipeline/stage_handlers.go` uses the factory as a normal high-to-low import.

`services/` hosts stateless helpers (worktree manager, spawner resolver, resource recommender, approval utils) that may be composed by routes and the pipeline, but must never reach back into those layers at runtime. Type-only imports from `pipeline/` are permitted so a service can express its inputs/outputs in pipeline terms.

### Runtime import whitelist for routes (api/*) and mcp/*

The following `pipeline/` symbols may be imported at runtime from `api/*` and `mcp/*`. All other `pipeline/` imports must be type-only:

| Symbol | File in pipeline/ | Consumers |
|---|---|---|
| `ProgressOpts` | `types.go` | `api/tasks/handler.go`, `mcp/tools/control.go` |
| `ResolvedProjectDir` | `session_reader.go` | `api/tasks/analyze_routes.go` |
| `ReadLastStageJsonOutput` | `session_reader.go` | `api/tasks/cost_stage_routes.go` |
| `SessionFileExists` | `session_reader.go` | `api/tasks/handler.go` |
| `ValidateStageOutput` | `completion_detector.go` | `api/agents/channel_stage_output.go` |
| `StageOutputSubmittedKey` | `completion_detector.go` | `api/agents/channel_stage_output.go` (writes the marker), `api/plan/service.go` (strips it from the live plan) |

These are session-reader and process-monitor helpers — they do not touch the state machine (orchestrator, stage handlers, completion detector). New `pipeline/` imports from `api/*` or `mcp/*` require an explicit justification in this table before being added.

`ValidateStageOutput` is a pure schema validator with no state-machine touch — used by the channel-stage-output ingress handler (`set_stage_output` MCP tool) to validate agent-submitted output synchronously, so a live agent gets a 422 and can correct without a kill-restart.

Never import from `pipeline/` in `db/`, `plugin/`, or `proc/` packages.

## Stage-Run Credential Lifecycle

Every stage run gets its own short-lived MCP key (`mcp.StageKeyIssuer.Issue`, wired at
`serverapp/di_pipeline.go`) so an MCP call can be attributed to the task and routine that made it.
The key must be handed back the moment its agent is gone.

`stageRunService.releaseStageRun(ctx, stageRunID)` is the single seam that does it, and it does two
things: revoke the run's keys, and run the cleanup closure `SpawnStageAgent` returned (which deletes
the temp `--mcp-config` file holding the token).

A run's permission lists travel as `--allowedTools` and `--disallowedTools` only. Kontor writes nothing into the
folder the agent works in, because an agent can commit it. Versions up to 0.4.0-rc.4 wrote
`.claude/settings.json` (or merged into `settings.local.json`); `removeOldSettings` in `pipeline/old_settings.go`
clears an uncommitted leftover at the start of the server (not while an agent works there), before a spawn, before a
follow-up updates the branch from origin and before a landing. A committed one stays and the changes view lists it.

It is reached two ways:

- **Automatically** on any `stageRunService.Update` whose status is in `terminalStageRunStatuses`
  (`done`, `failed`, `cancelled`). `awaiting_user` is deliberately absent — such a run is resumable
  and its agent may still be alive; `expires_at` caps it instead.
- **Explicitly**, as a post-commit hook in `applyTransitionWrites` for arms that end a run inside the
  transaction, and for `requeued`, which is not terminal but always follows a completion result.

Two rules follow, and both have been violated before:

1. **Writing a stage-run status through `repo.StageRunRepo` directly bypasses revocation.** Only
   `stageRunService` is wired to `RevokeTaskAPIKeys`. `sweeps.go` and `MarkPending` write via the
   repo on purpose (they set non-terminal statuses); anything ending a run must not.
2. **Ending an agent without ending its run leaks a live key until `expires_at`.** Task cancellation
   used to write the terminal stage only on the task row; `NotifyTaskTerminated` now calls
   `cancelOpenStageRuns` so both cancel routes (HTTP handler and the `cancel_task` MCP tool) end the
   run and its agent too.

`OnHoldTransition` has no producer anywhere in the tree — its `applyTransitionWrites` arm and the
`on_hold` stage-run status are unreachable. Do not add credential handling there expecting it to run.

## When Modifying the Pipeline

- **New stage transition?** Add it to `StageTransition` in `server/internal/pipeline/types.go`, then handle it in `PipelineOrchestrator.applyTransition()`. Wrap DB writes in a transaction via `o.opts.Client.Tx()`.
- **New side effect (metrics, tracing, a new callback)?** Add an optional callback to `OrchestratorOptions`, wire it in `cmd/serve/di.go`. Do **not** import the side-effect module from inside `pipeline/`.
- **New agent-driven stage handler?** Create a stage-specific prompt builder in `stage_prompts.go`, then call `newAgentStageHandler(stage, buildPromptFunc)` in `NewStageHandlers()`. The factory handles spawn, feedback-prefix injection (from `priorIterationOutput`), and `AsyncRunningTransition` return. Then add a per-stage schema validator in `completion_detector.go::ValidateStageOutput()` so the orchestrator's retry-then-escalate loop recognizes malformed output.
- **Custom completion routing** (e.g. a stage that loops back to an earlier stage on a specific output flag)? Edit `PipelineOrchestrator.decideCompletedTransition()` and return a `NextTransition`. If you need to mutate `task.metadata` as part of the transition, pass it via `MetadataPatch` on the `NextTransition` variant so the write lands inside `applyTransitionWrites()`'s transaction — never perform bare `UpdateTask()` calls in the completion path.
- **New path that ends an agent?** Route the stage-run status write through `stageRunService`, not
  `repo.StageRunRepo` — that is what releases the run's MCP credentials and its spawn artifacts. See
  *Stage-Run Credential Lifecycle* above.
- **New runner-picker priority tier?** Update the sorting logic in `scheduler.go` and the priority documentation. The memory captures user intent; code changes must stay consistent with it.
- **SSE event coverage for new transitions / mutation paths:** the kanban relies on `onTaskChanged` (fires after every successful `applyTransition()`) plus the route-level `broadcastEnrichedUpdate(taskId)` helper in `api/tasks/handler.go`. Both must produce **enriched** payloads (via `enrich.go::enrichTask()`), otherwise the cards lose `latestStageRunStatus` / `needsUser` and the run-status chip vanishes. When you add a new mutation endpoint, call `broadcastEnrichedUpdate(taskId)` — never raw `BroadcastTaskEvent()`. When you add a new transition kind to `applyTransition()`, the existing `onTaskChanged` call covers it automatically.

## Worktree Lifecycle

`server/internal/pipeline/worktree.go` manages git worktrees for tasks:

- `ensureTaskWorktree()` creates a worktree at `<worktreeRoot>/<slug>`, idempotent. When `task.SourceBranch` is nil, falls back to `feat/<slug>` as the branch name. Returns the worktree path and the branch name used.
- A new branch records the branch it was forked from in git's own `branch.<name>.gh-merge-base` config (`worktree.Runner.AddWithNewBranch`, also used by the manual create in `services/worktree_manager.go`), and the ID of the task it was made for in `branch.<name>.kontor-created`. Only that task may delete the branch (`Runner.CreatedBranch`): `gh` and the user set the first one too.
- `removeTaskWorktree()` runs `git worktree remove --force` and prunes stale metadata. Non-fatal by design — called after terminal transitions.
- `cleanupTerminalWorktree()` runs when a task reaches `done` (last run or by hand), is cancelled or is deleted. It removes the worktree only when every commit is on origin and `taskwork.Unsaved` finds nothing that is in no commit: changed or untracked files whatever the user's git settings hide, a nested repository, a change under `assume-unchanged`. If git can't tell, it stays. It never uses `--force`. A checked-out submodule counts as a nested repository and keeps the worktree too, because it can hold commits of its own; the worktree panel then offers the forced removal. Ignored files go with the folder. It also keeps the worktree of a task that a follow-up reopened. After a delete no task points at it any more; the user removes it with `git worktree remove`.

After its push, finalization fails when `WorktreeManager.UnpushedWork` still names something: uncommitted files, commits that are on no origin ref, or the git error that kept it from finding out. The text is part of the run's error.

Finalization opens the pull request (a draft unless the latest self-review passed and no implementation run came after it, `passedReview`) against `task.TargetBranch`, else origin's default branch, else that recorded fork branch, never the task's own branch (`resolveBase` in `push_pr.go`; empty lets `gh` choose). A failed creation does not block `done`: the reason lands in `metadata.pr_error` and reaches the client as `prError` (card chip and task dialog).

`pr_follow.go` reads the pull requests of done tasks every five minutes and calls `followUp` for failed checks and feedback. What it handled is in `metadata.pr_follow` (`since`, `checksSha`, `rounds`); `stopped` makes a done task need the user (`PullRequestStopped`, read by `enrichOne`).

`pr_merge.go` runs in the same goroutine once a minute over done tasks with `task.merge_approval` (ADR-0044). `mergeStep` decides, `mergeNow` merges; a stopped approval makes the task need the user through `PullRequestStopped`. `followUp` stops an approval.

`server/internal/ticketreport/` is not part of the orchestrator: once a minute it compares the stage, landing and pull request of linked tasks with `task.ticket_report` and writes what is missing into the ticket (ADR-0042).

Merge, pull request and discard of a finished task (`landing.go`) run under one lock over all tasks plus the task's mutex and read the task, `taskwork.Resolve` and `taskwork.Check` again there; what the request says is only compared. The landing record (`metadata.landing`) is written before the worktree and branch go, and what could not be removed is returned as `Kept`. A discard first writes the full state to `refs/kontor/discarded/<slug>-<unix time>`. These paths never remove a worktree by force without that copy.

Worktree paths are stored on `task.WorktreePath`. When set, the path overrides `task.Cwd` as the working directory for agent spawns, ensuring stages run within the isolated worktree context.
