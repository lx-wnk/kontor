// Package cost implements the /api/cost/* analytics endpoints — aggregations
// over agent_cost_days and agent_cost_trends for the cost-analytics dashboard view.
package cost

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/apierr"
)

// defaultRangeDays is the number of days, today included, when the request omits `from`.
const defaultRangeDays = 30

// Handler serves the /api/cost/* endpoints.
//
// All routes are read-only SQL aggregations. Days are local days of this machine.
type Handler struct {
	db *sql.DB
}

// NewHandler returns a Handler backed by db. db may be nil; in that case
// every endpoint responds with an empty summary instead of a 500 so the
// dashboard remains operable on fresh installs.
func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db}
}

// Mount registers the cost-analytics routes. Must be called inside the
// JWT/auth-bypass protected group.
func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/cost/summary", h.getSummary)
}

// ─── response types ───────────────────────────────────────────────────────────

// modelBreakdown is the per-model spend + token totals over the requested range.
type modelBreakdown struct {
	Model        string  `json:"model"`
	CostUSD      float64 `json:"costUsd"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	Sessions     int     `json:"sessions"`
	CostUnknown  bool    `json:"costUnknown"` // costUsd leaves out usage of a model without a price
}

// projectBreakdown is the per-project spend + token totals over the requested
// range. ProjectPath is the stable grouping key; ProjectName is the display label.
type projectBreakdown struct {
	ProjectPath  string  `json:"projectPath"`
	ProjectName  string  `json:"projectName"`
	CostUSD      float64 `json:"costUsd"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	Sessions     int     `json:"sessions"`
	CostUnknown  bool    `json:"costUnknown"` // costUsd leaves out usage of a model without a price
}

// dayPoint is a per-day, per-model cost slice. Day is ISO-8601 (YYYY-MM-DD).
type dayPoint struct {
	Day     string  `json:"day"`
	Model   string  `json:"model"`
	CostUSD float64 `json:"costUsd"`
}

// weekPoint is a per-ISO-week total cost (all models combined).
type weekPoint struct {
	Week    string  `json:"week"` // YYYY-WW (ISO week)
	CostUSD float64 `json:"costUsd"`
}

// summaryResponse is the full /api/cost/summary payload.
type summaryResponse struct {
	ByModel           []modelBreakdown   `json:"byModel"`
	ByProject         []projectBreakdown `json:"byProject"`
	ByDay             []dayPoint         `json:"byDay"`
	ByWeek            []weekPoint        `json:"byWeek"`
	TotalUSD          float64            `json:"totalUsd"`
	CostUnknown       bool               `json:"costUnknown"` // totalUsd leaves out usage of a model without a price
	TotalInputTokens  int64              `json:"totalInputTokens"`
	TotalOutputTokens int64              `json:"totalOutputTokens"`
	From              string             `json:"from"` // YYYY-MM-DD echo of the applied range
	To                string             `json:"to"`   // YYYY-MM-DD echo of the applied range
	UpdatedAt         int64              `json:"updatedAt"`
}

// ─── GET /api/cost/summary?from=YYYY-MM-DD&to=YYYY-MM-DD ────────────────────────

func (h *Handler) getSummary(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	from, to := parseRange(r, now)
	project := r.URL.Query().Get("project")
	if len(project) > ProjectParamMaxLen {
		apierr.JSONError(w, http.StatusBadRequest, "project too long")
		return
	}

	if h.db == nil {
		apierr.WriteJSON(w, http.StatusOK, emptySummary(from, to))
		return
	}

	ctx := r.Context()
	fromStr, toStr := dateStr(from), dateStr(to)

	byModel, err := h.queryByModel(ctx, fromStr, toStr, project)
	if err != nil {
		apierr.JSONError(w, http.StatusInternalServerError, fmt.Sprintf("cost.byModel: %v", err))
		return
	}
	byProject, err := h.queryByProject(ctx, fromStr, toStr, project)
	if err != nil {
		apierr.JSONError(w, http.StatusInternalServerError, fmt.Sprintf("cost.byProject: %v", err))
		return
	}
	byDay, err := h.queryByDay(ctx, fromStr, toStr, project)
	if err != nil {
		apierr.JSONError(w, http.StatusInternalServerError, fmt.Sprintf("cost.byDay: %v", err))
		return
	}
	byWeek, err := h.queryByWeek(ctx, fromStr, toStr, project)
	if err != nil {
		apierr.JSONError(w, http.StatusInternalServerError, fmt.Sprintf("cost.byWeek: %v", err))
		return
	}

	var totalUSD float64
	var totalIn, totalOut int64
	var unknown bool
	for _, m := range byModel {
		totalUSD += m.CostUSD
		totalIn += m.InputTokens
		totalOut += m.OutputTokens
		unknown = unknown || m.CostUnknown
	}

	apierr.WriteJSON(w, http.StatusOK, summaryResponse{
		ByModel:           byModel,
		ByProject:         byProject,
		ByDay:             byDay,
		ByWeek:            byWeek,
		TotalUSD:          totalUSD,
		CostUnknown:       unknown,
		TotalInputTokens:  totalIn,
		TotalOutputTokens: totalOut,
		From:              fromStr,
		To:                toStr,
		UpdatedAt:         now.UnixMilli(),
	})
}

// parseRange reads the from/to query params (YYYY-MM-DD). Missing `from` defaults
// to the last defaultRangeDays days; missing `to` defaults to today. An unparseable value
// falls back to its default. `to` is inclusive of the whole day.
func parseRange(r *http.Request, now time.Time) (from, to time.Time) {
	from = now.AddDate(0, 0, 1-defaultRangeDays)
	to = now
	if v := r.URL.Query().Get("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			from = t
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			to = t
		}
	}
	return from, to
}

// ─── queries ──────────────────────────────────────────────────────────────────

// ProjectParamMaxLen caps the `project` query parameter.
const ProjectParamMaxLen = 4096

// FromDays is the FROM body of every query over a date range: what each session
// used per day (d) with the session it belongs to (t).
const FromDays = `agent_cost_days d JOIN agent_cost_trends t ON t.session_id = d.session_id`

// RangeWhere builds the WHERE body (no leading WHERE) for FromDays, bounding the
// day to [from, to] and optionally one project. Empty from means no lower bound;
// empty project means no project term.
func RangeWhere(from, to, project string) (clause string, args []any) {
	terms := make([]string, 0, 3)
	if from != "" {
		terms = append(terms, "d.day >= ?")
		args = append(args, from)
	}
	terms = append(terms, "d.day <= ?")
	args = append(args, to)
	if project != "" {
		terms = append(terms, "COALESCE(NULLIF(t.project_path, ''), 'unknown') = ?")
		args = append(args, project)
	}
	return strings.Join(terms, " AND "), args
}

func dateStr(t time.Time) string { return t.Format(time.DateOnly) }

func (h *Handler) queryByModel(ctx context.Context, from, to, project string) ([]modelBreakdown, error) {
	where, args := RangeWhere(from, to, project)
	//nolint:gosec // G202: where is a fixed clause from RangeWhere; values are bound
	q := `
SELECT
    COALESCE(NULLIF(t.model, ''), 'unknown') AS model,
    SUM(d.cost_usd)                          AS total_cost,
    SUM(d.input_tokens)                      AS in_tokens,
    SUM(d.output_tokens)                     AS out_tokens,
    COUNT(DISTINCT d.session_id)             AS sessions,
    MAX(d.cost_unknown_model)                AS cost_unknown
FROM ` + FromDays + `
WHERE ` + where + `
GROUP BY 1
ORDER BY total_cost DESC
`
	rows, err := h.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]modelBreakdown, 0)
	for rows.Next() {
		var m modelBreakdown
		if err := rows.Scan(&m.Model, &m.CostUSD, &m.InputTokens, &m.OutputTokens, &m.Sessions, &m.CostUnknown); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (h *Handler) queryByProject(ctx context.Context, from, to, project string) ([]projectBreakdown, error) {
	// Group by the stable project_path key; pick the most recent non-empty
	// project_name for display (MAX is a cheap deterministic choice).
	where, args := RangeWhere(from, to, project)
	//nolint:gosec // G202: where is a fixed clause from RangeWhere; values are bound
	q := `
SELECT
    COALESCE(NULLIF(t.project_path, ''), 'unknown') AS project_path,
    COALESCE(MAX(t.project_name), '')               AS project_name,
    SUM(d.cost_usd)                                 AS total_cost,
    SUM(d.input_tokens)                             AS in_tokens,
    SUM(d.output_tokens)                            AS out_tokens,
    COUNT(DISTINCT d.session_id)                    AS sessions,
    MAX(d.cost_unknown_model)                       AS cost_unknown
FROM ` + FromDays + `
WHERE ` + where + `
GROUP BY 1
ORDER BY total_cost DESC
`
	rows, err := h.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]projectBreakdown, 0)
	for rows.Next() {
		var p projectBreakdown
		if err := rows.Scan(&p.ProjectPath, &p.ProjectName, &p.CostUSD, &p.InputTokens, &p.OutputTokens, &p.Sessions, &p.CostUnknown); err != nil {
			return nil, err
		}
		if p.ProjectName == "" {
			p.ProjectName = p.ProjectPath
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (h *Handler) queryByDay(ctx context.Context, from, to, project string) ([]dayPoint, error) {
	where, args := RangeWhere(from, to, project)
	//nolint:gosec // G202: where is a fixed clause from RangeWhere; values are bound
	q := `
SELECT
    d.day                                    AS day,
    COALESCE(NULLIF(t.model, ''), 'unknown') AS model,
    SUM(d.cost_usd)                          AS total_cost
FROM ` + FromDays + `
WHERE ` + where + `
GROUP BY 1, 2
ORDER BY day ASC, total_cost DESC
`
	rows, err := h.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]dayPoint, 0)
	for rows.Next() {
		var p dayPoint
		if err := rows.Scan(&p.Day, &p.Model, &p.CostUSD); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// queryByWeek aggregates per-ISO-week totals; a week without usage between two
// others is 0. SQLite has no ISO week, so the days are bucketed in Go.
func (h *Handler) queryByWeek(ctx context.Context, from, to, project string) ([]weekPoint, error) {
	where, args := RangeWhere(from, to, project)
	//nolint:gosec // G202: where is a fixed clause from RangeWhere; values are bound
	q := `
SELECT
    d.day           AS day,
    SUM(d.cost_usd) AS total_cost
FROM ` + FromDays + `
WHERE ` + where + `
GROUP BY d.day
ORDER BY day ASC
`
	rows, err := h.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	weekTotals := make(map[string]float64)
	var first, last time.Time
	for rows.Next() {
		var day string
		var cost float64
		if err := rows.Scan(&day, &cost); err != nil {
			return nil, err
		}
		t, parseErr := time.Parse("2006-01-02", day)
		if parseErr != nil {
			continue
		}
		if first.IsZero() {
			first = t
		}
		last = t
		weekTotals[isoWeek(t)] += cost
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]weekPoint, 0, len(weekTotals))
	if first.IsZero() {
		return result, nil
	}
	for t := first; ; t = t.AddDate(0, 0, 7) {
		key := isoWeek(t)
		result = append(result, weekPoint{Week: key, CostUSD: weekTotals[key]})
		if key == isoWeek(last) {
			return result, nil
		}
	}
}

func isoWeek(t time.Time) string {
	year, week := t.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week)
}

// emptySummary returns a zero-value summary used when the DB is unavailable
// on a fresh install. The frontend handles empty slices gracefully.
func emptySummary(from, to time.Time) summaryResponse {
	return summaryResponse{
		ByModel:   []modelBreakdown{},
		ByProject: []projectBreakdown{},
		ByDay:     []dayPoint{},
		ByWeek:    []weekPoint{},
		From:      dateStr(from),
		To:        dateStr(to),
		UpdatedAt: time.Now().UnixMilli(),
	}
}
