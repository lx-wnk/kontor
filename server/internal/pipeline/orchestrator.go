// Package pipeline implements the task pipeline state machine.
//
// File layout (all in package pipeline):
//
//	orchestrator.go     — PipelineOrchestrator struct, Run/tick entry, helpers
//	scheduler.go        — capacity + candidate selection, sort helpers (F-PERF-007, F-PERF-010)
//	sweeps.go           — sweepAwaitingUserRuns, sweepOrphanRuns
//	progress_guards.go  — runProgressTaskLocked (Re-entry Guard + Lingering-Pending Gate)
//	transitions.go      — applyTransition, applyTransitionWrites, decideCompletedTransition
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/claudeconfig"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

const (
	defaultPollInterval        = 2 * time.Second
	stageTimeoutKey            = "stageTimeoutSeconds"
	defaultStageTimeoutSeconds = db.DefaultStageTimeoutSeconds
	awaitingUserTimeoutKey     = "awaitingUserTimeoutSeconds"
	defaultAwaitingUserTimeout = 14400 // 4h
	mailApprovalTimeoutKey     = "mailApprovalTimeoutSeconds"
	defaultMailApprovalTimeout = 259200 // 72h
	pendingStaleDuration       = 5 * time.Minute
	maxReviewCyclesKey         = "maxReviewCycles"
	defaultMaxReviewCycles     = 3
	maxAutoRetriesKey          = "maxAutoRetries"
	defaultMaxAutoRetries      = db.DefaultMaxAutoRetries
	retryBackoffKey            = "retryBackoffSeconds"
	defaultRetryBackoff        = 60
	rateLimitBackoffKey        = "rateLimitBackoffSeconds"
	defaultRateLimitBackoff    = 600
	maxRateLimitRetriesKey     = "maxRateLimitRetries"
	defaultMaxRateLimitRetries = db.DefaultMaxRateLimitRetries
)

// httpSpawnResult carries the outcome of an asynchronous HTTP-adapter spawn.
// Written by the goroutine pool worker and drained by tick() on the next cycle.
type httpSpawnResult struct {
	stageRunID  string
	taskID      string
	sessionFile string // path to synthetic session file written by the adapter
	err         error
}

// httpPool bounds concurrent HTTP-adapter dispatches by maxParallelOrchestrators —
// the same live setting the scheduler picks tasks by. The limit is re-read on
// every acquire attempt, including from a parked waiter, so raising the setting
// takes effect without a restart. A fixed-capacity channel semaphore sized at
// construction could not: a long-running adapter (an ACP turn runs up to 30
// minutes) would hold a stale slot for the whole turn.
type httpPool struct {
	cache  *configCache
	poll   time.Duration
	mu     sync.Mutex
	active int
}

func newHTTPPool(cache *configCache) *httpPool {
	return &httpPool{cache: cache, poll: defaultPollInterval}
}

func (p *httpPool) limit() int {
	n := p.cache.Number(context.Background(), maxParallelKey, defaultMaxParallel)
	if n < 1 {
		return 1
	}
	return n
}

// acquire blocks until a slot is free or ctx is done, whichever comes first.
// ctx is the orchestrator's base (shutdown) context, not the caller's request
// context on purpose: the request context that triggered the dispatch is
// often already cancelled by the time the spawn goroutine runs, but the base
// context is what must still stop a parked waiter from launching a process
// after shutdown. Returns false when ctx ends the wait first — the caller
// must not treat that as a slot held and must not call spawn.
func (p *httpPool) acquire(ctx context.Context) bool {
	for !p.tryAcquire() {
		timer := time.NewTimer(p.poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	return true
}

func (p *httpPool) tryAcquire() bool {
	limit := p.limit()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active >= limit {
		return false
	}
	p.active++
	return true
}

func (p *httpPool) release() {
	p.mu.Lock()
	if p.active > 0 {
		p.active--
	}
	p.mu.Unlock()
}

// PipelineOrchestrator drives the task pipeline state machine.
type PipelineOrchestrator struct {
	opts             OrchestratorOptions
	handlers         map[string]StageHandler // per-orchestrator stage registry
	taskLocks        sync.Map                // map[taskID string]*sync.Mutex
	handlerOverrides sync.Map                // map[stage string]StageHandler — test seam
	detectCompletion func(*ent.StageRun, string, CompletionDeps) (CompletionResult, error)
	configCache      *configCache
	modelResolver    *modelResolver
	stageRuns        *stageRunService
	scheduler        *scheduler
	spawnCleanups    *spawnCleanupRegistry

	httpResultCh chan httpSpawnResult // buffered channel for goroutine pool results
	httpPool     *httpPool            // limits concurrent HTTP spawns

	// F-PERF-008: dedupe inflight tryAttachSessionID goroutines.
	// Key: stageRunID string; Value: struct{} (presence = goroutine in flight).
	attachInFlight sync.Map
	httpSpawns     sync.Map // stage run id → *backgroundWork

	// afterRunInFlight maps taskID to the *backgroundWork that follows its ended
	// agent: the project check or the final push. The run is still "running" then.
	afterRunInFlight sync.Map

	worktreeLocks sync.Map // map[taskID string]*sync.Mutex, see lockWorktree
	// prReadFailures counts per task ID; only the pull request follower touches it.
	prReadFailures map[string]int
	// mergeFailures likewise, for the merges; mergePasses counts their passes.
	mergeFailures map[string]int
	mergePasses   int

	// startedAt is when this orchestrator was constructed. Used by sweepOrphanRuns
	// to distinguish a "running" run left behind by a crashed/killed prior process
	// (started before us) from one legitimately in flight in this process.
	// Assumes a single orchestrator per database: with two instances sharing one
	// SQLite file, the newer instance's startedAt is later than every in-flight
	// run of the older one, so it would reap the older instance's live,
	// PID-less HTTP-adapter runs on every tick.
	startedAt time.Time

	// baseCtx is the long-lived context passed to Run, used by the HTTP-spawn
	// dispatch seam so a spawned adapter process is cancelled on orchestrator
	// shutdown rather than when the triggering HTTP request ends.
	baseCtxMu sync.Mutex
	baseCtx   context.Context
}

// ProgressOpts carries optional parameters for ProgressTask.
type ProgressOpts struct {
	ResumeSessionID      string
	UserAdditionalPrompt string
}

// NewOrchestrator constructs a PipelineOrchestrator with the given options.
// All repo fields in opts are required (validated at construction).
func NewOrchestrator(opts OrchestratorOptions) (*PipelineOrchestrator, error) {
	if opts.TaskRepo == nil || opts.StageRunRepo == nil || opts.PermissionRepo == nil || opts.AuditRepo == nil || opts.ConfigRepo == nil {
		return nil, fmt.Errorf("NewOrchestrator: all repo fields are required")
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = defaultPollInterval
	}
	sf := opts.SpawnFn
	if sf == nil {
		sf = syntheticSpawn
	}
	if opts.EnsureWorktreeFn == nil {
		opts.EnsureWorktreeFn = ensureTaskWorktree
	}
	if opts.RemoveWorktreeFn == nil {
		taskRepo := opts.TaskRepo
		opts.RemoveWorktreeFn = func(ctx context.Context, task *ent.Task, _ bool) error {
			if task == nil || task.WorktreePath == nil || *task.WorktreePath == "" {
				return nil
			}
			if err := removeTaskWorktree(ctx, task.Cwd, *task.WorktreePath); err != nil {
				return err
			}
			_, err := taskRepo.Update(ctx, task.ID, repo.UpdateTaskInput{ClearWorktreePath: true})
			return err
		}
	}
	cc := newConfigCache(opts.ConfigRepo)
	cleanups := newSpawnCleanupRegistry()
	o := &PipelineOrchestrator{
		prReadFailures:   map[string]int{},
		mergeFailures:    map[string]int{},
		opts:             opts,
		handlers:         NewStageHandlers(sf),
		detectCompletion: DetectCompletion,
		configCache:      cc,
		modelResolver:    newModelResolver(cc, opts.ConfigRepo),
		spawnCleanups:    cleanups,
		stageRuns:        newStageRunService(opts.StageRunRepo, opts.RevokeTaskAPIKeys, cleanups.release),
		scheduler:        newScheduler(cc, opts.TaskRepo, opts.StageRunRepo, opts.DepRepo),
		httpPool:         newHTTPPool(cc),
		httpResultCh:     make(chan httpSpawnResult, defaultMaxParallel*2),
		startedAt:        time.Now(),
	}
	return o, nil
}

// SetMailApprovalSweepFn configures the mail-approval sweep callback after
// construction. Called from DI where the mailapproval.Service is built
// separately from the orchestrator options.
func (o *PipelineOrchestrator) SetMailApprovalSweepFn(fn func(ctx context.Context, stageRunID string, timeout time.Duration) (bool, string, error)) {
	o.opts.MailApprovalSweepFn = fn
}

// SetHasMailFn configures the mail check used by
// decideCompletedTransition. Called from DI alongside SetMailApprovalSweepFn.
func (o *PipelineOrchestrator) SetHasMailFn(fn func(ctx context.Context, stageRunID string) (bool, error)) {
	o.opts.HasMailFn = fn
}

// SetHandlerOverride replaces a stage handler — test seam only.
func (o *PipelineOrchestrator) SetHandlerOverride(stage string, h StageHandler) {
	o.handlerOverrides.Store(stage, h)
}

// RegisterStageKind makes a module's stage kind resolvable. It shares the
// override map with the test seam above but carries a different rule: a module
// adds kinds of stage, it never redefines one of the core's. The core stages
// carry the lifecycle every task depends on, so a module taking one over would
// change what that stage means for every task at once — which is why this
// refuses rather than wins.
func (o *PipelineOrchestrator) RegisterStageKind(kind string, h StageHandler) error {
	for _, core := range StageOrder {
		if kind == core {
			return fmt.Errorf("stage kind %q is a core stage and cannot be redefined", kind)
		}
	}
	if _, isCore := o.handlers[kind]; isCore {
		return fmt.Errorf("stage kind %q is a core stage and cannot be redefined", kind)
	}
	o.handlerOverrides.Store(kind, h)
	return nil
}

// baseContext returns the context passed to Run, or context.Background() when
// Run has never been called (sync tests, DI without a live tick loop).
func (o *PipelineOrchestrator) baseContext() context.Context {
	o.baseCtxMu.Lock()
	defer o.baseCtxMu.Unlock()
	if o.baseCtx == nil {
		return context.Background()
	}
	return o.baseCtx
}

// SetBaseContext overrides the context returned by baseContext without
// starting the tick loop. Callers that start the orchestrator via serverapp
// must call this before any goroutine can reach DispatchHTTPSpawn — otherwise
// baseContext falls back to context.Background(), against which
// context.AfterFunc registers nothing (propagateCancel returns early when
// parent.Done() == nil), so a spawn dispatched in that window is never
// cancelled at shutdown.
func (o *PipelineOrchestrator) SetBaseContext(ctx context.Context) {
	o.baseCtxMu.Lock()
	o.baseCtx = ctx
	o.baseCtxMu.Unlock()
}

// BaseContext returns the context most recently supplied via SetBaseContext
// or Run, or context.Background() if neither has been called yet. Exported
// so a caller (e.g. serverapp's wiring test) can confirm shutdown
// cancellation is attached before the HTTP-spawn seam can be reached.
func (o *PipelineOrchestrator) BaseContext() context.Context {
	return o.baseContext()
}

// Start sets the base context synchronously — before returning, not from
// inside a goroutine — and returns a closure that runs the tick loop via Run.
// A caller that dispatches the returned closure with go/errgroup instead of
// calling Run directly gets a hard guarantee, not a race: by the Go memory
// model, every statement in Start happens-before any goroutine the caller
// starts afterward, so DispatchHTTPSpawn can never observe baseContext()
// fall back to context.Background() no matter how those goroutines are
// scheduled. Run is kept for existing tests and for callers that only run
// the orchestrator on its own.
func (o *PipelineOrchestrator) Start(ctx context.Context) func() error {
	o.SetBaseContext(ctx)
	return func() error {
		return o.run(ctx)
	}
}

// ClearHandlerOverrides removes all test handler overrides.
func (o *PipelineOrchestrator) ClearHandlerOverrides() {
	o.handlerOverrides.Range(func(k, _ any) bool { o.handlerOverrides.Delete(k); return true })
}

// SetCompletionDetector replaces the completion detection function — test seam.
func (o *PipelineOrchestrator) SetCompletionDetector(fn func(*ent.StageRun, string, CompletionDeps) (CompletionResult, error)) {
	o.detectCompletion = fn
}

// InvalidateConfigCache clears the TTL config cache — call after REST writes to pipeline_config.
func (o *PipelineOrchestrator) InvalidateConfigCache() {
	o.configCache.Invalidate()
}

func (o *PipelineOrchestrator) resolveHandler(stage string) StageHandler {
	if h, ok := o.handlerOverrides.Load(stage); ok {
		return h.(StageHandler)
	}
	return o.handlers[stage]
}

// EffectiveStageModel returns the effective global model for the given stage,
// applying coded default → global DB config row precedence.
// Exported for use by api/* handlers (global reads, no project context).
func (o *PipelineOrchestrator) EffectiveStageModel(ctx context.Context, stage string) string {
	return o.modelResolver.StageDefault(ctx, stage, nil)
}

// EffectiveStageModelForProject returns the effective model for the given stage
// and project, applying coded default → global DB row → project DB row.
// Exported for use by api/* handlers that serve per-project config reads.
func (o *PipelineOrchestrator) EffectiveStageModelForProject(ctx context.Context, projectID *string, stage string) string {
	return o.modelResolver.StageDefault(ctx, stage, projectID)
}

// run drives the orchestrator tick loop until ctx is cancelled. Unexported so
// the loop cannot be started without Start having supplied the base context
// first: a caller that reached it directly would reintroduce the window in
// which DispatchHTTPSpawn observes context.Background().
func (o *PipelineOrchestrator) run(ctx context.Context) error {
	o.SetBaseContext(ctx)
	o.recoverRunningStageRuns(ctx)
	o.removeOldSettingsOfTasks(ctx)
	ticker := time.NewTicker(o.opts.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			// The check's processes would outlive the server otherwise.
			o.afterRunInFlight.Range(func(_, work any) bool { work.(*backgroundWork).stop(); return true })
			return nil
		case <-ticker.C:
			if err := o.tick(ctx); err != nil {
				slog.Error("orchestrator tick error", "err", err)
			}
		}
	}
}

// drainHTTPResults processes all pending goroutine-pool results without blocking.
// Successful results write the synthetic session file path into stage_run.output
// so finalizeCompletedAsyncRuns can pick them up on the next tick.
// Failed results mark the stage_run directly as failed.
func (o *PipelineOrchestrator) drainHTTPResults(ctx context.Context) {
	for {
		select {
		case res := <-o.httpResultCh:
			if res.err != nil {
				slog.Error("orchestrator: HTTP spawn goroutine failed", "stageRunID", res.stageRunID, "err", res.err)
				run, getErr := o.stageRuns.GetByID(ctx, res.stageRunID)
				if getErr != nil || run == nil || run.Status != "running" {
					continue
				}
				task, taskErr := o.opts.TaskRepo.GetByID(ctx, res.taskID)
				if taskErr != nil {
					continue
				}
				if _, err := o.applyTransition(ctx, task, run, FailTransition{
					Reason: fmt.Sprintf("HTTP adapter error: %s", res.err),
				}); err != nil {
					slog.Error("drainHTTPResults.applyFail", "err", err)
				}
			} else {
				// Write the synthetic session file path into stage_run.output so
				// finalizeCompletedAsyncRuns detects it on the next tick.
				run, getErr := o.stageRuns.GetByID(ctx, res.stageRunID)
				if getErr != nil || run == nil {
					continue
				}
				output := map[string]any{"synthetic_session_file": res.sessionFile}
				if run.Output != nil {
					// Merge: preserve any prior output keys (e.g. spawner name logged at spawn time).
					merged := make(map[string]any, len(run.Output)+1)
					for k, v := range run.Output {
						merged[k] = v
					}
					merged["synthetic_session_file"] = res.sessionFile
					output = merged
				}
				if _, err := o.stageRuns.Update(ctx, res.stageRunID, repo.UpdateStageRunInput{
					Output: output,
				}); err != nil {
					slog.Error("drainHTTPResults.writeSessionFile", "stageRunID", res.stageRunID, "err", err)
				} else {
					slog.Info("orchestrator: HTTP spawn completed — session file recorded",
						"stageRunID", res.stageRunID, "sessionFile", res.sessionFile)
					if o.opts.OnTaskChanged != nil {
						o.opts.OnTaskChanged(res.taskID, "async_running")
					}
				}
			}
		default:
			return // channel empty — nothing more to drain
		}
	}
}

func (o *PipelineOrchestrator) tick(ctx context.Context) error {
	o.drainHTTPResults(ctx)
	allRunning, err := o.stageRuns.ListByStatus(ctx, "running", "awaiting_user", "on_hold")
	if err != nil {
		return fmt.Errorf("orchestrator.tick.listRunning: %w", err)
	}
	if err := o.finalizeCompletedAsyncRuns(ctx, allRunning); err != nil {
		slog.Error("finalizeCompletedAsyncRuns error", "err", err)
	}
	if err := o.sweepAwaitingUserRuns(ctx, allRunning); err != nil {
		slog.Error("sweepAwaitingUserRuns error", "err", err)
	}
	if err := o.sweepOrphanRuns(ctx, allRunning); err != nil {
		slog.Error("sweepOrphanRuns error", "err", err)
	}
	if err := o.sweepRequeueableRuns(ctx); err != nil {
		slog.Error("sweepRequeueableRuns error", "err", err)
	}
	if err := o.sweepMailApprovals(ctx, allRunning); err != nil {
		slog.Error("sweepMailApprovals error", "err", err)
	}
	o.pickNextTasksForFreeSlots(ctx, allRunning)
	return nil
}

// ProgressTask advances a task from its current stage.
// Calls are serialized per task via a per-task mutex — concurrent callers
// for the same task queue up rather than racing.
func (o *PipelineOrchestrator) ProgressTask(ctx context.Context, taskID string, opts *ProgressOpts) (*ent.StageRun, error) {
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()
	return o.runProgressTaskLocked(ctx, taskID, opts)
}

// pickNextTasksForFreeSlots selects tasks for available runner slots via the
// scheduler and calls ProgressTask for each.
func (o *PipelineOrchestrator) pickNextTasksForFreeSlots(ctx context.Context, allRunning []*ent.StageRun) {
	for _, task := range o.scheduler.Pick(ctx, allRunning) {
		if _, err := o.ProgressTask(ctx, task.ID, nil); err != nil {
			slog.Error("orchestrator: pickup failed", "taskID", task.ID, "err", err)
		}
	}
}

func (o *PipelineOrchestrator) ensureStageRun(ctx context.Context, task *ent.Task, prefetched *ent.StageRun) (*ent.StageRun, error) {
	existing := prefetched
	if existing == nil {
		existing, _ = o.stageRuns.GetLatestByTaskAndStage(ctx, task.ID, task.CurrentStage)
	}
	if existing != nil {
		if existing.Status == "pending" || existing.Status == "running" {
			return existing, nil
		}
		// awaiting_user with live PID — don't create a new iteration
		if existing.Status == "awaiting_user" && existing.Pid != nil && proc.IsPidAlive(*existing.Pid) {
			return existing, nil
		}
	}
	iteration := 0
	if existing != nil {
		iteration = existing.Iteration + 1
	}
	return o.createNextPendingRun(ctx, task, iteration, unheardPrompt(existing))
}

// createNextPendingRun creates a new pending stage_run at the given iteration.
// userPrompt is persisted as pending_user_prompt when non-empty, so the picker-driven
// spawn can read it without opts being passed explicitly.
func (o *PipelineOrchestrator) createNextPendingRun(ctx context.Context, task *ent.Task, iteration int, userPrompt string) (*ent.StageRun, error) {
	return o.stageRuns.Create(ctx, repo.CreateStageRunInput{
		TaskID:            task.ID,
		Stage:             task.CurrentStage,
		Iteration:         iteration,
		SessionName:       BuildSessionName(task.Slug, task.CurrentStage, iteration),
		PendingUserPrompt: userPrompt,
	})
}

// workDir returns the folder task's agents run in.
func workDir(task *ent.Task) string {
	if task.WorktreePath != nil && *task.WorktreePath != "" {
		return *task.WorktreePath
	}
	return task.Cwd
}

// resolveResumeSessionID returns the newest session JSONL still on disk for the
// task's current stage, walking stage_runs newest-first. Returns "" when none is found.
// Only sessions Kontor named itself count (see newSessionID): an older row may hold
// a guess, which can be the user's own session.
//
// self_review and finalization judge what the stages before them produced, so
// they go on only in a run that did not finish and has seen the latest work.
func (o *PipelineOrchestrator) resolveResumeSessionID(ctx context.Context, task *ent.Task) string {
	cwd := workDir(task)
	runs, err := o.stageRuns.ListForTask(ctx, task.ID)
	if err != nil {
		return ""
	}
	own := make(map[string]bool, len(runs))
	for _, run := range runs {
		own[run.ID] = true
	}
	slices.SortStableFunc(runs, func(a, b *ent.StageRun) int { return a.CreatedAt.Compare(b.CreatedAt) })
	judges := task.CurrentStage == "self_review" || task.CurrentStage == "finalization"
	for _, run := range slices.Backward(runs) {
		if judges && (run.Stage != task.CurrentStage || run.Status == "done") {
			return ""
		}
		if run.Stage != task.CurrentStage || run.SessionID == nil || (!own[*run.SessionID] && !isRespawnSessionID(*run.SessionID)) {
			continue
		}
		if SessionFileExists(cwd, *run.SessionID) {
			return *run.SessionID
		}
	}
	return ""
}

func (o *PipelineOrchestrator) getPreviousStageOutput(ctx context.Context, task *ent.Task) map[string]any {
	for i := len(StageOrder) - 1; i >= 0; i-- {
		if StageOrder[i] == task.CurrentStage {
			for j := i - 1; j >= 0; j-- {
				prev, _ := o.stageRuns.GetLatestByTaskAndStage(ctx, task.ID, StageOrder[j])
				if prev != nil && prev.Output != nil {
					return prev.Output
				}
			}
			return nil
		}
	}
	return nil
}

func (o *PipelineOrchestrator) getPriorIterationOutput(ctx context.Context, task *ent.Task, sr *ent.StageRun) map[string]any {
	if sr.Iteration == 0 {
		return nil
	}
	prev, _ := o.stageRuns.GetByTaskStageIteration(ctx, task.ID, sr.Stage, sr.Iteration-1)
	if prev != nil {
		return prev.Output
	}
	return nil
}

// hasSyntheticSessionFile returns true when the stage_run's output already
// contains the synthetic_session_file key written by drainHTTPResults.
func hasSyntheticSessionFile(run *ent.StageRun) bool {
	if run.Output == nil {
		return false
	}
	sf, ok := run.Output["synthetic_session_file"].(string)
	return ok && sf != ""
}

// enforceBudget kills run's live agent and fails its stage_run when the
// amount spent (via sumFn) exceeds limit. A sum-fetch error is logged and
// enforcement is skipped for this tick — it does not kill the agent. Returns
// true when it killed the run, so the caller must `continue` its loop.
// CQ-05: collapses the near-identical cost/token budget blocks that used to
// live inline in finalizeCompletedAsyncRuns.
func (o *PipelineOrchestrator) enforceBudget(
	ctx context.Context,
	task *ent.Task,
	run *ent.StageRun,
	limit *int,
	sumFn func(ctx context.Context, taskID string) (int64, error),
	kind string, // "cost" or "token" — used in log lines and the failure reason
	spentPhrase string, // e.g. "cents spent" or "tokens used"
	unit string, // e.g. "cents" or "tokens"
	unpriced string, // a model run used whose usage spent cannot include, or ""
) bool {
	if limit == nil || *limit <= 0 {
		return false
	}
	spent, err := sumFn(ctx, task.ID)
	if err != nil {
		slog.Warn(fmt.Sprintf("orchestrator: %s budget sum failed — skipping enforcement this tick", kind),
			"taskID", task.ID, "err", err)
	}
	reason := fmt.Sprintf("%s budget exceeded: %d %s, limit %d %s. Raise the budget over the API or MCP before you retry, or the next run is stopped too.",
		kind, spent, spentPhrase, *limit, unit)
	if spent <= int64(*limit) {
		if unpriced == "" {
			return false
		}
		reason = fmt.Sprintf("%s budget cannot be checked: no known price for %s. Remove the budget over the API or MCP, or choose another model, before you retry.", kind, unpriced)
	}
	slog.Warn("orchestrator: killing agent", "taskID", task.ID, "reason", reason)
	o.stopRun(ctx, run)
	fresh, _ := o.stageRuns.GetByID(ctx, run.ID)
	if fresh != nil && (fresh.Status == "running" || fresh.Status == "awaiting_user") {
		// Any answer to a request left open would start the agent again, past the budget.
		if _, err := o.opts.PermissionRepo.ExpirePendingForStageRun(ctx, run.ID); err != nil {
			slog.Error("enforceBudget: closing open permission requests failed", "runID", run.ID, "err", err)
		}
		if _, err := o.applyTransition(ctx, task, fresh, FailTransition{
			Reason: reason,
		}); err != nil {
			slog.Error("enforceBudget."+kind, "err", err)
		}
	}
	return true
}

// enforceBudgets records what run has used so far and stops it when a budget of
// its task is spent; it returns true then. Subprocess runs only: HTTP runs
// finalize atomically.
func (o *PipelineOrchestrator) enforceBudgets(ctx context.Context, task *ent.Task, run *ent.StageRun) bool {
	if run.Pid == nil {
		return false
	}
	unpriced := o.updateTokenUsage(ctx, run, workDir(task))
	return o.enforceBudget(ctx, task, run, task.CostBudgetCents, o.stageRuns.SumCostCents, "cost", "cents spent", "cents", unpriced) ||
		o.enforceBudget(ctx, task, run, task.TokenBudget, o.stageRuns.SumTokens, "token", "tokens used", "tokens", "")
}

// enforceBudgetsAndTimeout handles a "still_running" completion result:
// attaching the session ID for the live cross-link banner, enforcing the
// cost/token budgets, and enforcing the stage timeout. Any of these may kill
// the agent and fail the run; the caller (finalizeCompletedAsyncRuns) always
// continues its loop afterward regardless of outcome, matching the original
// inline still_running branch.
// CQ-04: extracted from finalizeCompletedAsyncRuns.
func (o *PipelineOrchestrator) enforceBudgetsAndTimeout(ctx context.Context, task *ent.Task, run *ent.StageRun, cwd string) {
	// Try to attach session_id for live cross-link banner (subprocess runs only).
	// Only a run spawned before runs named their own session still needs this guess.
	// F-PERF-008: dedupe inflight goroutines via attachInFlight sync.Map.
	if run.Pid != nil && run.SessionID == nil && run.StartedAt != nil {
		if _, loaded := o.attachInFlight.LoadOrStore(run.ID, struct{}{}); !loaded {
			go func(runID, taskID, cwd string, startedAt time.Time) {
				defer o.attachInFlight.Delete(runID)
				o.tryAttachSessionID(ctx, runID, taskID, cwd, startedAt)
			}(run.ID, task.ID, cwd, *run.StartedAt)
		}
	}
	if o.enforceBudgets(ctx, task, run) {
		return
	}
	// Stage timeout enforcement (subprocess runs only).
	// StartedAt is read from the passed-in run, not a re-fetch: a requeue reuses the
	// row and changes StartedAt only while it is not running (cleared by the requeue
	// sweep, set again at spawn), so for a running row the copy equals the DB value.
	if run.Pid != nil {
		timeoutSec := o.configCache.Number(ctx, stageTimeoutKey, defaultStageTimeoutSeconds)
		if timeoutSec > 0 && run.StartedAt != nil && time.Since(*run.StartedAt) > time.Duration(timeoutSec)*time.Second {
			elapsed := time.Since(*run.StartedAt).Seconds()
			slog.Warn("orchestrator: stage timed out — killing agent",
				"runID", run.ID, "stage", run.Stage, "elapsedSec", elapsed)
			o.stopRun(ctx, run)
			fresh, _ := o.stageRuns.GetByID(ctx, run.ID)
			if fresh != nil && fresh.Status == "running" {
				if _, err := o.applyTransition(ctx, task, fresh, FailTransition{
					Reason: fmt.Sprintf("stage timeout: ran %.0fs (limit %ds)", elapsed, timeoutSec),
				}); err != nil {
					slog.Error("finalizeCompletedAsyncRuns.timeout", "err", err)
				}
			}
		}
	}
}

// handleFailedResult classifies a failed completion result into one of four
// outcomes, checked in priority order: rate-limited requeue/exhaust, infra
// requeue/exhaust, schema-validation retry (iterate) or wait-user, or a plain
// hard fail.
// CQ-04: extracted from finalizeCompletedAsyncRuns's failure ladder.
func (o *PipelineOrchestrator) handleFailedResult(ctx context.Context, task *ent.Task, fresh *ent.StageRun, result CompletionResult) {
	// RateLimited implies Infra; check it first so it uses the dedicated budget and fixed backoff.
	if result.RateLimited {
		maxRL := o.configCache.Number(ctx, maxRateLimitRetriesKey, defaultMaxRateLimitRetries)
		if fresh.RateLimitRetryCount < maxRL {
			attempt := fresh.RateLimitRetryCount + 1
			backoffSec := o.configCache.Number(ctx, rateLimitBackoffKey, defaultRateLimitBackoff)
			nextRetryAt := time.Now().Add(time.Duration(backoffSec) * time.Second)
			// Backstop: when the plan-usage store knows this account's
			// resets_at, push nextRetryAt out to at least that time so the
			// retry does not fire before the window resets.
			if o.opts.PlanUsageResets != nil {
				configDir := o.resolveConfigDirFromRun(ctx, task, fresh)
				if resetsAt := o.opts.PlanUsageResets(configDir); resetsAt != nil && resetsAt.After(nextRetryAt) {
					nextRetryAt = *resetsAt
					slog.Info("orchestrator: 429 backstop extended nextRetryAt to resets_at",
						"runID", fresh.ID, "configDir", configDir, "resetsAt", resetsAt)
				}
			}
			slog.Info("orchestrator: requeuing rate-limited run",
				"runID", fresh.ID, "stage", fresh.Stage, "attempt", attempt,
				"maxRateLimitRetries", maxRL, "backoffSec", backoffSec)
			if _, err := o.applyTransition(ctx, task, fresh, RateLimitedTransition{
				Reason:      result.Error,
				Output:      result.Output,
				Attempt:     attempt,
				NextRetryAt: nextRetryAt,
			}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.rateLimitRequeue", "err", err)
			}
		} else {
			slog.Warn("orchestrator: rate-limit retry budget exhausted — hard failing",
				"runID", fresh.ID, "stage", fresh.Stage, "maxRateLimitRetries", maxRL)
			output := make(map[string]any, len(result.Output)+1)
			for k, v := range result.Output {
				output[k] = v
			}
			output["rate_limit_retries_exhausted"] = maxRL
			if _, err := o.applyTransition(ctx, task, fresh, FailTransition{Reason: result.Error, Output: output}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.rateLimitHardFail", "err", err)
			}
		}
		return
	}

	if result.Infra {
		maxRetries := o.configCache.Number(ctx, maxAutoRetriesKey, defaultMaxAutoRetries)
		if fresh.RetryCount < maxRetries {
			attempt := fresh.RetryCount + 1
			backoffSec := o.configCache.Number(ctx, retryBackoffKey, defaultRetryBackoff) * attempt // linear backoff
			nextRetryAt := time.Now().Add(time.Duration(backoffSec) * time.Second)
			slog.Info("orchestrator: requeuing infra-failed run",
				"runID", fresh.ID, "stage", fresh.Stage, "attempt", attempt,
				"maxAutoRetries", maxRetries, "backoffSec", backoffSec)
			if _, err := o.applyTransition(ctx, task, fresh, RequeueTransition{
				Reason:      result.Error,
				Output:      result.Output,
				Attempt:     attempt,
				NextRetryAt: nextRetryAt,
			}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.requeue", "err", err)
			}
		} else {
			slog.Warn("orchestrator: auto-retry budget exhausted — hard failing",
				"runID", fresh.ID, "stage", fresh.Stage, "maxAutoRetries", maxRetries)
			output := make(map[string]any, len(result.Output)+1)
			for k, v := range result.Output {
				output[k] = v
			}
			output["auto_retries_exhausted"] = maxRetries
			if _, err := o.applyTransition(ctx, task, fresh, FailTransition{Reason: result.Error, Output: output}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.hardFail", "err", err)
			}
		}
		return
	}

	if result.Retryable {
		// One automatic second try, then the user. It is the second one when the run
		// before ended "done" with a validation_error; a run the user started after
		// two of them follows a "failed" one and counts anew.
		prior, _ := o.stageRuns.GetByTaskStageIteration(ctx, task.ID, fresh.Stage, fresh.Iteration-1)
		if prior == nil || prior.Status != "done" || prior.Output["validation_error"] == nil {
			if _, err := o.applyTransition(ctx, task, fresh, IterateTransition{Output: map[string]any{
				"validation_error": result.Error,
				"rejected_output":  result.Output,
			}}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.iterate", "err", err)
			}
		} else {
			if _, err := o.applyTransition(ctx, task, fresh, WaitUserTransition{
				Reason:    fmt.Sprintf("schema validation failed twice at stage %s: %s", fresh.Stage, result.Error),
				Output:    map[string]any{"validation_error": result.Error, "rejected_output": result.Output},
				AgentDone: true,
			}); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.waitUser", "err", err)
			}
		}
		return
	}

	if _, err := o.applyTransition(ctx, task, fresh, FailTransition{Reason: result.Error, Output: result.Output}); err != nil {
		slog.Error("finalizeCompletedAsyncRuns.applyTransition.hardFail", "err", err)
	}
}

func (o *PipelineOrchestrator) finalizeCompletedAsyncRuns(ctx context.Context, allRunning []*ent.StageRun) error {
	for _, run := range allRunning {
		if run.Status != "running" {
			continue
		}

		// Determine whether this run belongs to a subprocess-based agent (pid != nil)
		// or an HTTP adapter (pid == nil).
		//
		// HTTP adapter runs (pid IS NULL):
		//   - Still in flight: no synthetic_session_file in output yet → skip.
		//   - Completed:       synthetic_session_file present → fall through to detectCompletion.
		//
		// Subprocess runs (pid != nil):
		//   - Still alive → skip.
		//   - Exited      → fall through to detectCompletion.
		if run.Pid == nil {
			if !hasSyntheticSessionFile(run) {
				// HTTP goroutine has not finished yet — skip until drainHTTPResults writes the file.
				continue
			}
			// Synthetic session file written — run is ready to finalize.
		}
		// Subprocess runs (pid != nil): fall through whether alive or exited.
		// detectCompletion returns "still_running" for live PIDs; cost-budget and
		// stage-timeout enforcement in that branch applies unconditionally.

		task, err := o.opts.TaskRepo.GetByID(ctx, run.TaskID)
		if err != nil {
			continue
		}
		if IsTerminalStage(task.CurrentStage) {
			o.reapTerminatedTask(ctx, task.ID)
			continue
		}
		if _, busy := o.afterRunInFlight.Load(task.ID); busy {
			continue
		}
		cwd := workDir(task)

		result, err := o.detectCompletion(run, cwd, CompletionDeps{})
		if err != nil {
			slog.Error("orchestrator: completion detection failed", "runID", run.ID, "err", err)
			continue
		}
		if result.Kind == "still_running" {
			o.enforceBudgetsAndTimeout(ctx, task, run, cwd)
			continue
		}

		// Process exited (or HTTP adapter finished) — persist token usage for subprocess runs.
		if run.Pid != nil {
			o.updateTokenUsage(ctx, run, cwd)
		}

		fresh, _ := o.stageRuns.GetByID(ctx, run.ID)
		if fresh == nil || fresh.Status != "running" {
			continue
		}

		if result.Kind == "completed" {
			if fresh.Stage == "finalization" {
				pushes, err := o.finalizationPushes(ctx, task)
				if err != nil {
					slog.Error("orchestrator: reading whether the project may push failed, trying again", "taskID", task.ID, "err", err)
					continue
				}
				if pushes {
					o.startFinalizationPush(ctx, task, fresh, result.Output)
					continue
				}
			}
			transition := o.decideCompletedTransition(ctx, task, fresh, result.Output)
			if checksWork(fresh, transition) {
				check, start, err := o.projectCommands(ctx, task)
				if err != nil {
					slog.Error("orchestrator: reading the project's commands failed, trying again", "taskID", task.ID, "err", err)
					continue
				}
				if check != "" || start != "" {
					o.startProjectCheck(ctx, task, fresh, check, start, transition, result.Output)
					continue
				}
			}
			if _, err := o.applyTransition(ctx, task, fresh, transition); err != nil {
				slog.Error("finalizeCompletedAsyncRuns.applyTransition.completed", "err", err)
			}
			continue
		}

		o.handleFailedResult(ctx, task, fresh, result)
	}
	return nil
}

func (o *PipelineOrchestrator) recoverRunningStageRuns(ctx context.Context) {
	running, _ := o.stageRuns.ListByStatus(ctx, "running")
	for _, run := range running {
		decision := DecideRecovery(run)
		_ = o.opts.AuditRepo.RecordTaskAudit(ctx, run.TaskID, nil, "recovery_decision", "task:"+run.TaskID,
			map[string]any{"stage": run.Stage, "iteration": run.Iteration, "decision": decision.Kind, "reason": decision.Reason})
		if decision.Kind == "alive" {
			continue
		}
		if decision.Kind == "resume" {
			_, _ = o.stageRuns.MarkPending(ctx, run.ID)
		} else {
			_, _ = o.stageRuns.MarkFailed(ctx, run.ID, map[string]any{"error": "orchestrator crashed before completion; no session to resume"})
		}
	}
	// A cancel writes the status before it stops the agent; the server may have gone down in between.
	cancelled, _ := o.stageRuns.ListByStatus(ctx, "cancelled")
	for _, run := range cancelled {
		o.stopRun(ctx, run)
	}
}

// cascadeCancelDownstream cancels a downstream task under its per-task mutex so the
// write cannot race a concurrent ProgressTask transition. Re-reads state under the
// lock; returns true only if it actually moved the task to cancelled.
func (o *PipelineOrchestrator) cascadeCancelDownstream(ctx context.Context, downstreamID string) bool {
	mu := o.getTaskMutex(downstreamID)
	mu.Lock()
	defer mu.Unlock()
	fresh, err := o.opts.TaskRepo.GetByID(ctx, downstreamID)
	if err != nil {
		slog.Warn("handleDependentTasks: cascade re-fetch failed", "downstreamID", downstreamID, "err", err)
		return false
	}
	if IsTerminalStage(fresh.CurrentStage) {
		return false
	}
	cancelled := "cancelled"
	if _, err := o.opts.TaskRepo.Update(ctx, downstreamID, repo.UpdateTaskInput{CurrentStage: &cancelled}); err != nil {
		slog.Warn("handleDependentTasks: cascade cancel failed", "downstreamID", downstreamID, "err", err)
		return false
	}
	// A cascade reaches this task through handleDependentTasks, never through
	// NotifyTaskTerminated, so its open stage runs need ending here too — a
	// downstream agent cancelled by its upstream holds the same live credential
	// as one cancelled directly.
	o.cancelOpenStageRuns(ctx, downstreamID)
	return true
}

func (o *PipelineOrchestrator) handleDependentTasks(ctx context.Context, taskID, newStage string) {
	if o.opts.OnTaskChanged != nil {
		o.opts.OnTaskChanged(taskID, "dependent_check")
	}
	if o.opts.DepRepo == nil {
		return
	}
	downstreams, err := o.opts.DepRepo.ListDownstream(ctx, taskID)
	if err != nil {
		slog.Warn("handleDependentTasks: ListDownstream failed", "taskID", taskID, "err", err)
		return
	}
	for _, dep := range downstreams {
		downstreamID := dep.TaskID
		downstream, err := o.opts.TaskRepo.GetByID(ctx, downstreamID)
		if err != nil {
			slog.Warn("handleDependentTasks: GetByID failed", "downstreamID", downstreamID, "err", err)
			continue
		}
		if IsTerminalStage(downstream.CurrentStage) {
			continue
		}
		if newStage == "cancelled" {
			switch dep.OnCancelAction {
			case "cancel":
				if !o.cascadeCancelDownstream(ctx, downstreamID) {
					continue
				}
				if o.opts.OnTaskChanged != nil {
					o.opts.OnTaskChanged(downstreamID, "cancelled")
				}
				// recurse so multi-level chains cascade
				o.handleDependentTasks(ctx, downstreamID, "cancelled")
			case "start":
				// upstream cancelled + start = treated as satisfied by the lazy gate; just refresh UI
				if o.opts.OnTaskChanged != nil {
					o.opts.OnTaskChanged(downstreamID, "dependent_check")
				}
			default: // "on_hold" or anything else — leave state, refresh UI
				if o.opts.OnTaskChanged != nil {
					o.opts.OnTaskChanged(downstreamID, "dependent_check")
				}
			}
		} else {
			// upstream reached its required stage (e.g. "done") — lazy picker will pick
			// up the downstream on the next poll tick
			if o.opts.OnTaskChanged != nil {
				o.opts.OnTaskChanged(downstreamID, "dependent_check")
			}
		}
	}
}

// tryAttachSessionID finds and records the session ID for a live subprocess run.
// Called from a goroutine; deduplication is handled by attachInFlight in the caller.
func (o *PipelineOrchestrator) tryAttachSessionID(ctx context.Context, stageRunID, taskID, cwd string, startedAt time.Time) {
	sid, err := FindNewestSessionID(cwd, startedAt.UTC().Format(time.RFC3339))
	if err != nil || sid == "" {
		return
	}
	if err := AttachSessionID(ctx, stageRunID, sid, o.opts.StageRunRepo); err != nil {
		slog.Warn("orchestrator.tryAttachSessionID", "err", err)
		return
	}
	if o.opts.OnTaskChanged != nil {
		o.opts.OnTaskChanged(taskID, "async_running")
	}
}

// updateTokenUsage records what run has used so far, its subagents included. It
// returns a model run used that has no known price, or "".
func (o *PipelineOrchestrator) updateTokenUsage(ctx context.Context, run *ent.StageRun, cwd string) string {
	if run.SessionID == nil {
		return ""
	}
	path := findSessionFilePath(cwd, *run.SessionID)
	if path == "" {
		return ""
	}
	// Several runs can share one session through --resume. A run is created after
	// the one before it ended, so its own part is what followed its creation.
	usage, cost, err := parser.SessionUsage(path, run.CreatedAt)
	if err != nil {
		slog.Warn("orchestrator: reading a run's usage failed", "runID", run.ID, "err", err)
		return ""
	}
	tokens := usage.InputTokens + usage.OutputTokens + usage.CacheCreationTokens + usage.CacheReadTokens
	cents := int(math.Round(cost.Total * 100))
	if cost.Total > 0 {
		cents = max(cents, 1) // the UI reads tokens at 0 cents as an unknown cost
	}
	if tokens == 0 || (tokens == run.TokensUsed && cents == run.CostCents) {
		return cost.UnknownModel
	}
	if _, err := o.stageRuns.Update(ctx, run.ID, repo.UpdateStageRunInput{TokensUsed: &tokens, CostCents: &cents}); err != nil {
		slog.Warn("orchestrator: recording a run's usage failed", "runID", run.ID, "err", err)
	}
	return cost.UnknownModel
}

// NotifyTaskTerminated is called by the cancel and complete routes once the task's
// terminal stage is written. It stops the task's agent, cleans up the worktree and
// cascades the terminal state to dependents.
// It also removes the per-task mutex so taskLocks does not grow unbounded.
func (o *PipelineOrchestrator) NotifyTaskTerminated(ctx context.Context, taskID, stage string) {
	// A client that hangs up must not leave the agent running or the cascade half done.
	ctx = context.WithoutCancel(ctx)
	o.taskLocks.Delete(taskID)
	o.cancelAfterRunWork(taskID)
	o.cancelOpenStageRuns(ctx, taskID)
	if task, err := o.opts.TaskRepo.GetByID(ctx, taskID); err == nil {
		o.cleanupTerminalWorktree(ctx, task)
	}
	o.handleDependentTasks(ctx, taskID, stage)
}

// StopTask ends all work on a task that is about to be deleted: it moves the task
// to cancelled, so no tick starts it again, and stops its agent. Unlike a cancel
// it does not cascade to dependents. The worktree goes only when nothing in it
// would be lost.
func (o *PipelineOrchestrator) StopTask(ctx context.Context, taskID string) error {
	ctx = context.WithoutCancel(ctx)
	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("orchestrator.StopTask: %w", err)
	}
	if !IsTerminalStage(task.CurrentStage) {
		// The returned row carries a worktree path recorded since the read above.
		if task, err = o.opts.TaskRepo.Update(ctx, taskID, repo.UpdateTaskInput{CurrentStage: strPtr("cancelled")}); err != nil {
			return fmt.Errorf("orchestrator.StopTask: %w", err)
		}
	}
	o.taskLocks.Delete(taskID)
	o.cancelAfterRunWork(taskID)
	o.cancelOpenStageRuns(ctx, taskID)
	o.cleanupTerminalWorktree(ctx, task)
	return nil
}

// cancelOpenStageRuns ends the runs of a task that is already on a terminal
// stage: it writes "cancelled" on every run that is not terminal yet and stops
// the agents. Routing the write through stageRunService.Update is what releases
// the runs' MCP credentials.
//
// The write comes first. A tick that sees the agent exit then finds the run
// cancelled and leaves it alone; the other way round it would record a failed
// stage or queue a retry. It returns false when a follow-up has reopened the task.
func (o *PipelineOrchestrator) cancelOpenStageRuns(ctx context.Context, taskID string) (ended bool) {
	runs, err := o.stageRuns.ListForTask(ctx, taskID)
	if err != nil {
		slog.Warn("orchestrator: listing stage runs of a cancelled task failed — its agent keeps running and credentials stay valid until expiry",
			"taskID", taskID, "err", err)
		return true
	}
	// Read after the runs: a follow-up may have reopened the task, and its run stays.
	if task, err := o.opts.TaskRepo.GetByID(ctx, taskID); err == nil && !IsTerminalStage(task.CurrentStage) {
		return false
	}
	now := time.Now()
	for _, run := range runs {
		if terminalStageRunStatuses[run.Status] {
			continue
		}
		if _, err := o.stageRuns.Update(ctx, run.ID, repo.UpdateStageRunInput{
			Status:  strPtr("cancelled"),
			EndedAt: &now,
		}); err != nil {
			slog.Warn("orchestrator: cancelling a terminated task's stage run failed",
				"taskID", taskID, "stageRun", run.ID, "err", err)
		}
	}
	// Ended runs too: the worktree cleanup that follows must not run under a live writer.
	for _, run := range runs {
		o.stopRun(ctx, run)
	}
	o.stopAfterRunWork(taskID)
	return true
}

// reapTerminatedTask is the tick's side of the same step, for a task whose
// terminal stage is written but whose run is still open: the route is about to
// call NotifyTaskTerminated, or the server stopped before it could.
func (o *PipelineOrchestrator) reapTerminatedTask(ctx context.Context, taskID string) {
	if o.cancelOpenStageRuns(ctx, taskID) && o.opts.OnTaskChanged != nil {
		o.opts.OnTaskChanged(taskID, "cancelled")
	}
}

// afterCommitTerminalCleanup removes the task's worktree once a DoneTransition
// has been committed. Cancellation is handled separately via NotifyTaskTerminated.
func (o *PipelineOrchestrator) afterCommitTerminalCleanup(ctx context.Context, task *ent.Task, t StageTransition) {
	if _, ok := t.(DoneTransition); ok {
		o.cleanupTerminalWorktree(ctx, task)
	}
}

// cleanupTerminalWorktree removes a terminal task's git worktree via the
// RemoveWorktreeFn seam, freeing its source branch and reclaiming disk. It is
// best-effort: a missing worktree is a no-op and any removal error is logged and
// swallowed so terminal-state handling never fails on git. On success it records
// a "worktree_removed" audit event.
// A worktree with unpushed commits, or with files that are in no commit, is kept
// with a "worktree_retained_unpushed" audit event: nobody has reviewed it yet.
// A task reopened by a follow-up in the meantime keeps its worktree as well.
func (o *PipelineOrchestrator) cleanupTerminalWorktree(ctx context.Context, task *ent.Task) {
	if task == nil || task.WorktreePath == nil || *task.WorktreePath == "" || o.opts.RemoveWorktreeFn == nil {
		return
	}
	defer o.lockWorktree(task.ID)()
	task, err := o.opts.TaskRepo.GetByID(ctx, task.ID)
	if err != nil {
		slog.Warn("orchestrator: terminal worktree cleanup skipped", "err", err)
		return
	}
	if !IsTerminalStage(task.CurrentStage) || task.WorktreePath == nil || *task.WorktreePath == "" {
		return // a follow-up goes on in it, or it is gone already
	}
	path := *task.WorktreePath
	// Retain (do not remove) a terminal task's worktree when it still holds
	// unpushed commits or uncommitted changes, so the work is not orphaned.
	// Keep the checkpoint refs too — they are part of the retained work.
	// taskwork.Unsaved is separate because finalization asks UnpushedWorkFn too,
	// and a project with submodules checked out has to get through there.
	unsaved, err := taskwork.Unsaved(ctx, path)
	if err != nil || len(unsaved) > 0 || (o.opts.UnpushedWorkFn != nil && o.opts.UnpushedWorkFn(ctx, task) != "") {
		slog.Warn("orchestrator: retaining terminal worktree with unpushed work", "taskID", task.ID, "path", path, "err", err)
		_ = o.opts.AuditRepo.RecordTaskAudit(ctx, task.ID, nil, "worktree_retained_unpushed", "task:"+task.ID,
			map[string]any{"path": path})
		return
	}
	// Stop the checkpoint watcher and prune its refs/rows before the worktree is
	// removed (the refs live in the worktree's git dir).
	if o.opts.CheckpointerStopFn != nil {
		o.opts.CheckpointerStopFn(task.ID)
	}
	if err := o.opts.RemoveWorktreeFn(ctx, task, false); err != nil {
		slog.Warn("orchestrator: terminal worktree cleanup failed", "taskID", task.ID, "path", path, "err", err)
		return
	}
	_ = o.opts.AuditRepo.RecordTaskAudit(ctx, task.ID, nil, "worktree_removed", "task:"+task.ID,
		map[string]any{"path": path})
	slog.Info("orchestrator: removed terminal worktree", "taskID", task.ID, "path", path)
}

// ClearStalePendingPermissions expires unresolved permission_requests left on the
// task's current-stage run once that run can no longer act on them (terminal, or
// awaiting_user with a dead PID). Called on user-initiated retry/resume so the
// lingering-pending gate does not block the respawn; the fresh run re-requests if needed.
func (o *PipelineOrchestrator) ClearStalePendingPermissions(ctx context.Context, taskID string) {
	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil || task == nil {
		return
	}
	run, err := o.stageRuns.GetLatestByTaskAndStage(ctx, taskID, task.CurrentStage)
	if err != nil || run == nil {
		return
	}
	pid := 0
	if run.Pid != nil {
		pid = *run.Pid
	}
	terminalOrZombie := run.Status == "failed" || run.Status == "done" ||
		(run.Status == "awaiting_user" && !proc.IsPidAlive(pid))
	if !terminalOrZombie {
		return
	}
	n, err := o.opts.PermissionRepo.ExpirePendingForStageRun(ctx, run.ID)
	if err != nil {
		slog.Error("ClearStalePendingPermissions", "taskID", taskID, "err", err)
		return
	}
	if n > 0 {
		slog.Info("orchestrator: expired stale pending permission_requests on user retry/resume",
			"taskID", taskID, "runID", run.ID, "count", n)
	}
}

// ResumeFromUser re-queues a task after a user action (permission grant) so the
// tick-loop picker picks it up when a slot is free.
func (o *PipelineOrchestrator) ResumeFromUser(ctx context.Context, taskID, userPrompt string) (*ent.StageRun, error) {
	return o.RequeueForUser(ctx, taskID, userPrompt)
}

// RequeueForUser creates a new pending stage_run for taskID so the tick-loop
// picker can spawn it when a slot is free. userPrompt is stored on the run and
// consumed at spawn time. Never spawns immediately — even if a slot is free.
//
// Lock discipline mirrors ResumeFromUser: reapAwaitingUserAgent takes the
// per-task mutex internally, so it must be called BEFORE we acquire it here.
func (o *PipelineOrchestrator) RequeueForUser(ctx context.Context, taskID, userPrompt string) (*ent.StageRun, error) {
	// Kill the awaiting_user agent (if any) and mark its run failed before
	// creating the new pending run. reapAwaitingUserAgent acquires the mutex.
	o.reapAwaitingUserAgent(ctx, taskID)
	// Expire stale pending permission_requests so the lingering-pending gate
	// does not block the new run when the picker processes it.
	o.ClearStalePendingPermissions(ctx, taskID)

	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()

	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil || IsTerminalStage(task.CurrentStage) {
		return nil, nil
	}

	latest, _ := o.stageRuns.GetLatestByTaskAndStage(ctx, taskID, task.CurrentStage)
	// After reap, a formerly awaiting_user run is now failed.
	inCooldown := latest != nil && slices.Contains(cooldownStageRunStatuses, latest.Status)
	if latest == nil || (latest.Status != "failed" && !inCooldown) {
		return nil, nil
	}

	if err := o.refuseHalfCheckout(ctx, task); err != nil {
		if refusal := (*taskwork.Refusal)(nil); errors.As(err, &refusal) {
			return nil, apierr.NewAppError(http.StatusConflict, refusal.Message)
		}
		return nil, err
	}
	prompt, err := withUnheard(latest, userPrompt)
	if err != nil {
		return nil, apierr.NewAppError(http.StatusConflict, err.Error())
	}
	iteration := latest.Iteration + 1
	// A cooling-down latest still has its promotion pending. Mark it failed
	// before creating the new run, else sweepRequeueableRuns later promotes it
	// in place to pending — leaving two pending runs on the same task+stage, the
	// older of which never spawns and is never reaped (StartedAt stays nil).
	if inCooldown {
		if _, err := o.stageRuns.Update(ctx, latest.ID, repo.UpdateStageRunInput{Status: strPtr("failed")}); err != nil {
			return nil, err
		}
	}
	return o.createNextPendingRun(ctx, task, iteration, prompt)
}

// unheardPrompt returns the user's prompt of a run that no agent has read; run may
// be nil. The next run has to bring it again. The session ID says nothing about
// that: it is recorded when the agent is started, not when it answers.
func unheardPrompt(run *ent.StageRun) string {
	if run == nil || run.PendingUserPrompt == nil || run.Status == "done" || (run.SessionID != nil && run.TokensUsed > 0) {
		return ""
	}
	return *run.PendingUserPrompt
}

// withUnheard puts what no agent has read of the run before in front of text.
func withUnheard(last *ent.StageRun, text string) (string, error) {
	prompt := strings.TrimSpace(unheardPrompt(last) + "\n\n" + text)
	if text != "" && len(prompt) > maxPendingPromptBytes {
		return "", &taskwork.Refusal{Code: taskwork.CodeUnavailable, Message: fmt.Sprintf(
			"This is too much for one request (%d KB, at most %d KB), counting what no agent has read yet. Send a shorter text.",
			(len(prompt)+1023)/1024, maxPendingPromptBytes/1024)}
	}
	return prompt, nil
}

// reapAwaitingUserAgent kills the task's current awaiting_user stage-run agent
// and marks the run failed, so a subsequent ProgressTask spawns a fresh
// iteration instead of short-circuiting on the still-alive PID.
func (o *PipelineOrchestrator) reapAwaitingUserAgent(ctx context.Context, taskID string) {
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()
	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil || task == nil {
		return
	}
	run, err := o.stageRuns.GetLatestByTaskAndStage(ctx, taskID, task.CurrentStage)
	if err != nil || run == nil || run.Status != "awaiting_user" {
		return
	}
	o.stopRun(ctx, run)
	if _, err := o.applyTransition(ctx, task, run, FailTransition{
		Reason: "user resolved permissions — restarting stage with grants applied",
	}); err != nil {
		slog.Error("reapAwaitingUserAgent.applyTransition", "taskID", taskID, "err", err)
	}
}

// KillRunningStage kills the live agent for taskID (if any) on its current stage
// and marks the run failed, so the checkpoint-revert path never restores the
// worktree under a live writer. A missing/dead run is a no-op. Returns an error
// only when the kill itself fails, so callers can abort the revert.
func (o *PipelineOrchestrator) KillRunningStage(ctx context.Context, taskID string) error {
	mu := o.getTaskMutex(taskID)
	mu.Lock()
	defer mu.Unlock()

	task, err := o.opts.TaskRepo.GetByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("KillRunningStage: task lookup: %w", err)
	}
	run, err := o.stageRuns.GetLatestByTaskAndStage(ctx, taskID, task.CurrentStage)
	if err != nil || run == nil {
		return nil
	}
	if run.Status != "running" && run.Status != "awaiting_user" {
		return nil
	}
	if o.stopAfterRunWork(taskID) {
		// It may have ended by itself before it could be stopped.
		if run, err = o.stageRuns.GetByID(ctx, run.ID); err != nil || run.Status != "running" {
			return err
		}
	} else if !ownsProcess(run) {
		return nil
	}
	if err := stopAgent(run); err != nil {
		return fmt.Errorf("KillRunningStage: kill pid %d: %w", stageRunPid(run), err)
	}
	o.bookStoppedRun(ctx, run)
	_, err = o.applyTransition(ctx, task, run, FailTransition{Reason: "killed for checkpoint revert"})
	return err
}

func strPtr(s string) *string { return &s }

// resolveConfigDirFromRun resolves the Claude config dir for a completed run
// by looking up its spawner (if available) and extracting CLAUDE_CONFIG_DIR
// from the spawner env. Falls back to the server's own claudeconfig.ConfigDir().
func (o *PipelineOrchestrator) resolveConfigDirFromRun(ctx context.Context, task *ent.Task, run *ent.StageRun) string {
	if o.opts.ResolveSpawner != nil {
		sp, err := o.opts.ResolveSpawner(ctx, task.ID, run.Stage)
		if err == nil {
			return resolveConfigDir(sp)
		}
		slog.Warn("orchestrator: resolveConfigDirFromRun failed, using default", "err", err)
	}
	return claudeconfig.ConfigDir()
}
