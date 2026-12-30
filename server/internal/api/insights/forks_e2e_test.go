package insights_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/insights"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/rawrepo"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/history"
)

// The logs have the form Claude Code 2.1.358 writes. A fork repeats the lines of its
// original with their message.id and timestamp. The total of `--fork-session` goes
// on from that of the original, the one of `/branch` starts at 0.
func TestForkedSessionsCountCopiedResponsesOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", "")
	dir := filepath.Join(home, ".claude", "projects", "-p")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	write := func(id string, lines ...string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	}
	answer := func(minute int, id string) string { // 5 USD
		return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-12-23T10:%02d:00Z","message":{"id":%q,"role":"assistant","model":"claude-opus-5","usage":{"input_tokens":1000000}}}`, minute, id)
	}
	branched := func(line string) string {
		return strings.Replace(line, `{`, `{"forkedFrom":{"sessionId":"original"},`, 1)
	}
	reported := func(usd int) string { return fmt.Sprintf(`{"type":"cost-state","totalCostUSD":%d}`, usd) }
	a, b := answer(1, "a"), answer(2, "b")

	forked := []string{`{"type":"queue-operation","timestamp":"2026-12-23T10:03:00Z"}`, a, b, answer(4, "c"), reported(15)}
	write("1-forked", forked...)
	write("2-branched", branched(a), branched(b), answer(5, "d"), reported(5))
	write("3-unused", branched(a), branched(b))
	write("original", a, b, reported(10), answer(6, "e"), reported(15)) // goes on after the forks

	bundle, err := db.Open(filepath.Join(home, "k.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	imp := history.NewImporter(repo.NewAgentCostTrendRepo(bundle.Client)).WithResponseOwners(rawrepo.NewResponseOwnerRepo(bundle.DB))
	router := chi.NewRouter()
	insights.NewHandler(bundle.DB).Mount(router)
	check := func(wantUSD float64, sessions map[string]float64) {
		t.Helper()
		imp.RunScheduled(t.Context(), 0)
		get := func(url string, into any) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body)
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into))
		}
		var sum struct {
			Current struct {
				CostUSD float64
				Tokens  int
			}
		}
		get("/api/insights/summary?from=2026-12-23&to=2026-12-23", &sum)
		require.InDelta(t, wantUSD, sum.Current.CostUSD, 1e-9)
		require.Equal(t, int(wantUSD/5)*1_000_000, sum.Current.Tokens)
		var list struct {
			Rows []struct {
				SessionID string
				CostUSD   float64
			}
		}
		get("/api/insights/sessions?from=2026-12-23&to=2026-12-23", &list)
		got := map[string]float64{}
		for _, r := range list.Rows {
			got[r.SessionID] = r.CostUSD
		}
		require.InDeltaMapValues(t, sessions, got, 1e-9)
	}
	check(25, map[string]float64{"original": 15, "1-forked": 5, "2-branched": 5, "3-unused": 0})

	// Claude Code deletes old logs; what the original used must not move to its fork.
	require.NoError(t, os.Remove(filepath.Join(dir, "original.jsonl")))
	write("1-forked", append(forked, answer(7, "f"), reported(20))...)
	check(30, map[string]float64{"original": 15, "1-forked": 10, "2-branched": 5, "3-unused": 0})
}
