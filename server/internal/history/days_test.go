package history

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setLocal(t *testing.T, name string) {
	t.Helper()
	loc, err := time.LoadLocation(name)
	require.NoError(t, err)
	saved := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = saved })
}

func blockLine(ts, id, model string, in int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"role":"assistant","model":%q,"usage":{"input_tokens":%d}}}`, ts, id, model, in)
}

func reportedLine(usd float64, apiMs int, unknown bool) string {
	return fmt.Sprintf(`{"type":"cost-state","totalCostUSD":%g,"totalAPIDuration":%d,"hasUnknownModelCost":%t}`, usd, apiMs, unknown)
}

func rowOf(t *testing.T, lines ...string) *repo.AgentCostRow {
	t.Helper()
	row, err := NewImporter(&stubCostRepo{}).extractCostRow(t.Context(), writeSession(t, t.TempDir(), "s", strings.Join(lines, "\n")))
	require.NoError(t, err)
	require.NotNil(t, row)
	return row
}

func writeSubagent(t *testing.T, dir, sessionID, name, content string) {
	t.Helper()
	sub := filepath.Join(dir, sessionID, "subagents")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	writeSession(t, sub, name, content)
}

const mtok = 1_000_000 // of claude-opus-5 input: 5 USD

func TestCostDays_SplitsTheEstimateByLocalDay(t *testing.T) {
	setLocal(t, "Europe/Berlin")
	row := rowOf(t,
		promptLine("2026-12-23T22:30:00Z", "hi"),
		blockLine("2026-12-23T22:59:00Z", "a", "claude-opus-5", mtok), // 23:59 local
		blockLine("2026-12-23T23:01:00Z", "a", "claude-opus-5", mtok), // its second block, after midnight
		blockLine("2026-12-23T23:02:00Z", "b", "claude-opus-5", 2*mtok),
		blockLine("2026-12-25T12:00:00Z", "c", "claude-future-9", mtok),
	)
	require.Equal(t, []string{"2026-12-23", "2026-12-24", "2026-12-25"}, []string{row.Days[0].Day, row.Days[1].Day, row.Days[2].Day})
	assert.Equal(t, mtok, row.Days[0].InputTokens, "a response stays on the day of its first line")
	assert.InDelta(t, 5, row.Days[0].CostUSD, 1e-9)
	assert.InDelta(t, 10, row.Days[1].CostUSD, 1e-9)
	assert.Zero(t, row.Days[2].CostUSD)
	assert.False(t, row.Days[1].CostUnknownModel)
	assert.True(t, row.Days[2].CostUnknownModel, "only the day of the unpriced model is incomplete")
	assert.InDelta(t, 15, row.CostUSD, 1e-9)
	assert.True(t, row.CostUnknownModel)
	assert.Equal(t, 4*mtok, row.InputTokens)
}

func TestCostDays_BooksTheGrowthOfTheReportedTotal(t *testing.T) {
	setLocal(t, "UTC")
	day1 := []string{
		promptLine("2026-12-23T10:00:00Z", "hi"),
		blockLine("2026-12-23T10:00:10Z", "a", "claude-opus-5", mtok),
		reportedLine(6, 8000, false),
	}
	first := rowOf(t, day1...)
	assert.InDelta(t, 6, first.CostUSD, 1e-9)

	row := rowOf(t, append(day1,
		promptLine("2026-12-24T10:00:00Z", "more"),
		blockLine("2026-12-24T10:00:10Z", "b", "claude-opus-5", mtok),
		blockLine("2026-12-25T10:00:10Z", "c", "claude-opus-5", 3*mtok),
		reportedLine(14, 12000, false),
	)...)
	require.Len(t, row.Days, 3)
	assert.Equal(t, first.Days[0], row.Days[0], "a past day never changes")
	assert.InDelta(t, 2, row.Days[1].CostUSD, 1e-9, "8 USD spread 1:3 over the two responses")
	assert.InDelta(t, 6, row.Days[2].CostUSD, 1e-9)
	assert.InDelta(t, 14, row.CostUSD, 1e-9)
	assert.Equal(t, int64(12000), row.AgentMs)
	assert.Equal(t, repo.SourceCostState, row.CostSource)
}

func TestCostDays_EdgesOfTheReportedTotal(t *testing.T) {
	setLocal(t, "UTC")
	t.Run("restarted counter", func(t *testing.T) {
		row := rowOf(t,
			blockLine("2026-12-23T10:00:00Z", "a", "claude-opus-5", mtok), reportedLine(6, 0, false),
			blockLine("2026-12-24T10:00:00Z", "b", "claude-opus-5", mtok), reportedLine(4, 0, false))
		assert.InDelta(t, 10, row.CostUSD, 1e-9)
		assert.InDelta(t, 4, row.Days[1].CostUSD, 1e-9)
	})
	t.Run("only unpriced responses", func(t *testing.T) {
		row := rowOf(t,
			blockLine("2026-12-23T10:00:00Z", "a", "claude-future-9", mtok),
			blockLine("2026-12-24T10:00:00Z", "b", "claude-future-9", mtok), reportedLine(4, 0, false))
		assert.InDelta(t, 2, row.Days[0].CostUSD, 1e-9)
		assert.InDelta(t, 2, row.Days[1].CostUSD, 1e-9)
		assert.False(t, row.CostUnknownModel, "Claude knew the price")
	})
	t.Run("growth without a response", func(t *testing.T) {
		row := rowOf(t,
			blockLine("2026-12-23T10:00:00Z", "a", "claude-opus-5", mtok), reportedLine(4, 0, false),
			promptLine("2026-12-24T10:00:00Z", "/compact"), reportedLine(5, 0, false))
		require.Len(t, row.Days, 2)
		assert.InDelta(t, 1, row.Days[1].CostUSD, 1e-9)
	})
	t.Run("subagent past midnight, session goes on later", func(t *testing.T) {
		dir := t.TempDir()
		lines := []string{blockLine("2026-12-23T22:00:00Z", "a", "claude-opus-5", mtok), reportedLine(20, 0, false)}
		writeSubagent(t, dir, "s", "agent-1", blockLine("2026-12-24T01:00:00Z", "sub", "claude-opus-5", 3*mtok))
		costs := func() (usd []float64) {
			row, err := NewImporter(&stubCostRepo{}).extractCostRow(t.Context(), writeSession(t, dir, "s", strings.Join(lines, "\n")))
			require.NoError(t, err)
			for _, d := range row.Days {
				usd = append(usd, d.CostUSD)
			}
			return usd
		}
		assert.InDeltaSlice(t, []float64{5, 15}, costs(), 1e-9)
		lines = append(lines, blockLine("2026-12-25T10:00:00Z", "b", "claude-opus-5", mtok), reportedLine(26, 0, false))
		assert.InDeltaSlice(t, []float64{5, 15, 6}, costs(), 1e-9, "past days never change")
	})
	t.Run("lines without a timestamp", func(t *testing.T) {
		row := rowOf(t,
			blockLine("", "a", "claude-opus-5", mtok),
			blockLine("2026-12-24T10:00:00Z", "b", "claude-opus-5", mtok))
		require.Len(t, row.Days, 1)
		assert.Equal(t, "2026-12-24", row.Days[0].Day)
		assert.InDelta(t, 10, row.Days[0].CostUSD, 1e-9)
	})
}

// Claude's flag stays set once an unpriced model was used; only the days that used one are incomplete.
func TestCostDays_UnknownModelFlagIsNotCarriedToLaterDays(t *testing.T) {
	setLocal(t, "UTC")
	flags := func(models [3]string, reported [3]bool) (got []bool) {
		row := rowOf(t,
			blockLine("2026-12-23T10:00:00Z", "a", models[0], mtok), reportedLine(5, 0, reported[0]),
			blockLine("2026-12-24T10:00:00Z", "b", models[1], mtok), reportedLine(10, 0, reported[1]),
			blockLine("2026-12-25T10:00:00Z", "c", models[2], mtok), reportedLine(15, 0, reported[2]))
		assert.True(t, row.CostUnknownModel)
		for _, d := range row.Days {
			got = append(got, d.CostUnknownModel)
		}
		return got
	}
	const known, future = "claude-opus-5", "claude-future-9"
	assert.Equal(t, []bool{false, true, false}, flags([3]string{known, future, known}, [3]bool{false, true, true}))
	assert.Equal(t, []bool{true, false, true}, flags([3]string{future, known, future}, [3]bool{true, true, true}))
	// Only Claude lacks the price: the first record with the flag names the day.
	assert.Equal(t, []bool{false, true, false}, flags([3]string{known, known, known}, [3]bool{false, true, true}))
}

// A subagent log can start with a copy of its parent's responses.
func TestExtractCostRow_CountsAResponseOnceAcrossTheFilesOfASession(t *testing.T) {
	setLocal(t, "UTC")
	dir := t.TempDir()
	a := blockLine("2026-12-23T10:00:00Z", "a", "claude-opus-5", mtok)
	b := blockLine("2026-12-23T10:01:00Z", "b", "claude-opus-5", mtok)
	path := writeSession(t, dir, "s", a+"\n"+b)
	writeSubagent(t, dir, "s", "agent-1", strings.Join([]string{a, b, blockLine("2026-12-23T10:02:00Z", "c", "claude-opus-5", mtok)}, "\n"))
	row, err := NewImporter(&stubCostRepo{}).extractCostRow(t.Context(), path)
	require.NoError(t, err)
	assert.Equal(t, 3*mtok, row.InputTokens)
	assert.InDelta(t, 15, row.CostUSD, 1e-9)
}

type stubOwners map[string]bool

func (o stubOwners) Claim(context.Context, string, []string) (map[string]bool, error) { return o, nil }

func TestCostDays_LeavesOutWhatAForkCopied(t *testing.T) {
	setLocal(t, "UTC")
	fork := func(model string, reported float64, unknown bool) *repo.AgentCostRow {
		path := writeSession(t, t.TempDir(), "fork", strings.Join([]string{
			promptLine("2026-12-23T10:00:00Z", "hi"),
			blockLine("2026-12-23T10:00:10Z", "a", "claude-opus-5", mtok),
			promptLine("2026-12-24T10:00:00Z", "on"),
			blockLine("2026-12-24T10:00:04Z", "b", model, mtok),
			reportedLine(reported, 14000, unknown),
			blockLine("2026-12-25T10:00:00Z", "c", "claude-opus-5", mtok),
			reportedLine(reported+6, 14000, unknown),
		}, "\n"))
		row, err := NewImporter(&stubCostRepo{}).WithResponseOwners(stubOwners{"a": true}).extractCostRow(t.Context(), path)
		require.NoError(t, err)
		require.Len(t, row.Days, 2, "the copied day belongs to the original")
		return row
	}
	for name, reported := range map[string]float64{"total goes on": 10, "total starts at 0": 5} {
		t.Run(name, func(t *testing.T) {
			row := fork("claude-opus-5", reported, false)
			assert.InDelta(t, 5, row.Days[0].CostUSD, 1e-9)
			assert.InDelta(t, 6, row.Days[1].CostUSD, 1e-9, "later growth is what Claude reported")
			assert.Equal(t, 2*mtok, row.InputTokens)
			assert.Equal(t, int64(4000), row.AgentMs)
			assert.Equal(t, repo.SourceEstimate, row.CostSource)
			assert.False(t, row.CostUnknownModel)
		})
	}
	t.Run("own response without a price", func(t *testing.T) {
		row := fork("claude-future-9", 10, false)
		assert.True(t, row.Days[0].CostUnknownModel, "its share of the total cannot be told")
		assert.False(t, row.Days[1].CostUnknownModel)
	})
	t.Run("only the original used a model without a price", func(t *testing.T) {
		assert.False(t, fork("claude-opus-5", 10, true).CostUnknownModel)
	})
}
