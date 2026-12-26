package db

// Canonical task-creation defaults. Single source of truth for the values
// applied when a create request omits them. The ent schema in
// db/ent/schema/task.go mirrors these literals as codegen-time field defaults
// (it cannot import this package — ent codegen would form an import cycle);
// keep the two in sync.
const (
	DefaultStage         = "backlog"
	DefaultPriority      = "medium"
	DefaultMaxIterations = 20
	// Global stageTimeoutSeconds pipeline-config fallback, not a task column default.
	DefaultStageTimeoutSeconds = 1800
	// Global maxRateLimitRetries pipeline-config fallback, not a task column default.
	DefaultMaxRateLimitRetries = 36
	// Global maxAutoRetries pipeline-config fallback, not a task column default.
	DefaultMaxAutoRetries   = 3
	DefaultAutonomy         = "spec_gated"
	DefaultPlanMode         = false
	DefaultPlanIterationCap = 3
	DefaultKind             = "pipeline"
)
