package insights_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/api/cost"
	"github.com/lx-wnk/kontor/server/internal/api/insights"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/history"
)

// From the log file to the numbers the pages show: a session of an older
// installation that ran on two local days, every response written as several lines.
func TestImportedSessionIsSplitByLocalDay(t *testing.T) {
	saved := time.Local
	time.Local = time.FixedZone("UTC+2", 2*3600)
	t.Cleanup(func() { time.Local = saved })

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", "")
	line := func(ts, id string, in int) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"role":"assistant","model":"claude-opus-5","usage":{"input_tokens":%d}}}`, ts, id, in) + "\n"
	}
	logFile := filepath.Join(home, ".claude", "projects", "-p", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
		t.Fatal(err)
	}
	log := strings.Repeat(line("2026-12-23T21:00:00Z", "a", 1_000_000), 3) + // 23:00 local, 5 USD
		strings.Repeat(line("2026-12-23T22:30:00Z", "b", 2_000_000), 2) // 00:30 on the 24th, 10 USD
	if err := os.WriteFile(logFile, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(home, "old.db")
	old, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(logFile)
	if err := repo.NewAgentCostTrendRepo(old.Client).Upsert(t.Context(), []repo.AgentCostRow{
		{SessionID: "s1", Model: "claude-opus-5", InputTokens: 7_000_000, CostUSD: 35, RecordedAt: time.Date(2026, 12, 23, 22, 30, 0, 0, time.UTC), SourceMtime: info.ModTime().UnixNano()},
		{SessionID: "gone", Model: "claude-opus-5", InputTokens: 1, CostUSD: 1, RecordedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), SourceMtime: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := old.DB.Exec(`DELETE FROM applied_migrations WHERE name = 'cost-days-v1'`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()

	bundle, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bundle.Close() })
	imp := history.NewImporter(repo.NewAgentCostTrendRepo(bundle.Client))
	router := chi.NewRouter()
	insights.NewHandler(bundle.DB).Mount(router)
	cost.NewHandler(bundle.DB).Mount(router)
	get := func(url string, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}

	for run := range 2 { // a second import changes nothing
		imp.RunScheduled(t.Context(), 0)
		var sum struct {
			ByDay []struct {
				Day     string
				CostUSD float64
			}
		}
		get("/api/cost/summary?from=2026-12-01&to=2026-12-31", &sum)
		got := fmt.Sprint(sum.ByDay)
		if want := "[{2026-12-20 1} {2026-12-23 5} {2026-12-24 10}]"; got != want {
			t.Errorf("run %d: byDay = %s, want %s", run, got, want)
		}
		var period struct{ Current, Previous struct{ CostUSD float64 } }
		get("/api/insights/summary?from=2026-12-24&to=2026-12-24", &period)
		if math.Abs(period.Current.CostUSD-10) > 1e-9 || math.Abs(period.Previous.CostUSD-5) > 1e-9 {
			t.Errorf("run %d: period = %+v, want 10 against 5", run, period)
		}
	}
}
