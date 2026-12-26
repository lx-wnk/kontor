package repo

import (
	"context"
	"fmt"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/ent/agentcostday"
	"github.com/lx-wnk/kontor/server/internal/db/ent/agentcosttrend"
)

const (
	SourceCostState = "cost_state"
	SourceEstimate  = "estimate"
	SourceLegacy    = "legacy"
)

// AgentCostRow is the input type for Upsert.
type AgentCostRow struct {
	SessionID    string
	Model        string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	RecordedAt   time.Time
	// New v2 fields — project grouping, cwd, and skip-unchanged support.
	Cwd         string
	ProjectPath string
	ProjectName string
	SourceMtime int64
	// StartedAt zero means unset.
	StartedAt           time.Time
	Title               string
	Turns               int
	AgentMs             int64
	AgentTimeSource     string
	CostSource          string
	CostUnknownModel    bool
	CacheReadTokens     int
	CacheCreationTokens int
	LinesAdded          int
	LinesRemoved        int
	ModelCosts          map[string]float64
	// Days split the row by local day and add up to it.
	Days []AgentCostDay
}

// AgentCostDay is the part of a session that falls on one local day.
type AgentCostDay struct {
	Day                 string // YYYY-MM-DD
	InputTokens         int
	OutputTokens        int
	CacheReadTokens     int
	CacheCreationTokens int
	CostUSD             float64
	AgentMs             int64
	CostUnknownModel    bool
}

// AgentCostTrendRepo defines read/write operations for the agent_cost_trend table.
type AgentCostTrendRepo interface {
	Upsert(ctx context.Context, rows []AgentCostRow) error
	ListByTimeRange(ctx context.Context, from, to time.Time) ([]*ent.AgentCostTrend, error)
	// ListSourceMtimes returns a map of session_id → source_mtime for every row whose days add up to it.
	// It is used by the importer to decide which files can be skipped (mtime unchanged).
	ListSourceMtimes(ctx context.Context) (map[string]int64, error)
}

type entAgentCostTrendRepo struct{ client *ent.Client }

// NewAgentCostTrendRepo creates an AgentCostTrendRepo backed by the given ent client.
func NewAgentCostTrendRepo(client *ent.Client) AgentCostTrendRepo {
	return &entAgentCostTrendRepo{client: client}
}

// Upsert writes all rows, updating model, input_tokens, output_tokens, cost_usd,
// and recorded_at on conflict with an existing session_id, and replaces the days
// of each session. Empty slice is a no-op.
//
// ent's sql/upsert feature only generates OnConflict on the single-entity Create
// builder (not CreateBulk), so each row is upserted individually inside one
// transaction for atomicity. UpdateNewValues() refreshes every mutable column
// from the incoming row and leaves the existing id untouched.
func (r *entAgentCostTrendRepo) Upsert(ctx context.Context, rows []AgentCostRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("agentcosttrend.Upsert: begin tx: %w", err)
	}
	for _, row := range rows {
		create := tx.AgentCostTrend.Create().
			SetID(uuid.New().String()).
			SetSessionID(row.SessionID).
			SetModel(row.Model).
			SetInputTokens(row.InputTokens).
			SetOutputTokens(row.OutputTokens).
			SetCostUsd(row.CostUSD).
			SetRecordedAt(row.RecordedAt).
			SetCwd(row.Cwd).
			SetProjectPath(row.ProjectPath).
			SetProjectName(row.ProjectName).
			SetSourceMtime(row.SourceMtime).
			SetTitle(row.Title).
			SetTurns(row.Turns).
			SetAgentMs(row.AgentMs).
			SetAgentTimeSource(row.AgentTimeSource).
			SetCostSource(row.CostSource).
			SetCostUnknownModel(row.CostUnknownModel).
			SetCacheReadTokens(row.CacheReadTokens).
			SetCacheCreationTokens(row.CacheCreationTokens).
			SetLinesAdded(row.LinesAdded).
			SetLinesRemoved(row.LinesRemoved).
			SetModelCosts(row.ModelCosts)
		if !row.StartedAt.IsZero() {
			create.SetStartedAt(row.StartedAt)
		}
		if err := create.
			OnConflictColumns(agentcosttrend.FieldSessionID).
			UpdateNewValues().
			Exec(ctx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("agentcosttrend.Upsert: %w", err)
		}
		if err := replaceDays(ctx, tx, row); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("agentcosttrend.Upsert: days: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("agentcosttrend.Upsert: commit: %w", err)
	}
	return nil
}

func replaceDays(ctx context.Context, tx *ent.Tx, row AgentCostRow) error {
	if _, err := tx.AgentCostDay.Delete().Where(agentcostday.SessionID(row.SessionID)).Exec(ctx); err != nil {
		return err
	}
	for _, d := range row.Days {
		if err := tx.AgentCostDay.Create().
			SetID(uuid.New().String()).
			SetSessionID(row.SessionID).
			SetDay(d.Day).
			SetInputTokens(d.InputTokens).
			SetOutputTokens(d.OutputTokens).
			SetCacheReadTokens(d.CacheReadTokens).
			SetCacheCreationTokens(d.CacheCreationTokens).
			SetCostUsd(d.CostUSD).
			SetAgentMs(d.AgentMs).
			SetCostUnknownModel(d.CostUnknownModel).
			Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ListByTimeRange returns all rows whose recorded_at is in [from, to].
func (r *entAgentCostTrendRepo) ListByTimeRange(ctx context.Context, from, to time.Time) ([]*ent.AgentCostTrend, error) {
	rows, err := r.client.AgentCostTrend.Query().
		Where(
			agentcosttrend.RecordedAtGTE(from),
			agentcosttrend.RecordedAtLTE(to),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("agentcosttrend.ListByTimeRange: %w", err)
	}
	return rows, nil
}

// ListSourceMtimes returns a session_id → source_mtime map. The importer uses it to
// skip unchanged files, so rows whose days are missing or do not add up to them are
// left out: a version without agent_cost_days wrote them after a downgrade.
func (r *entAgentCostTrendRepo) ListSourceMtimes(ctx context.Context) (map[string]int64, error) {
	type sessionMtime struct {
		SessionID   string `json:"session_id"`
		SourceMtime int64  `json:"source_mtime"`
	}
	var results []sessionMtime
	if err := r.client.AgentCostTrend.Query().
		Where(func(s *entsql.Selector) {
			s.Where(entsql.ExprP(`input_tokens + output_tokens + cache_read_tokens + cache_creation_tokens = (
				SELECT SUM(d.input_tokens + d.output_tokens + d.cache_read_tokens + d.cache_creation_tokens)
				FROM agent_cost_days d WHERE d.session_id = agent_cost_trends.session_id)`))
		}).
		Select(agentcosttrend.FieldSessionID, agentcosttrend.FieldSourceMtime).
		Scan(ctx, &results); err != nil {
		return nil, fmt.Errorf("agentcosttrend.ListSourceMtimes: %w", err)
	}
	m := make(map[string]int64, len(results))
	for _, row := range results {
		m[row.SessionID] = row.SourceMtime
	}
	return m, nil
}
