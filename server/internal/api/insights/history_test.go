package insights

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/history"
	"github.com/lx-wnk/kontor/server/internal/parser"
)

func sid(n int) string { return fmt.Sprintf("11111111-2222-3333-4444-%012d", n) }

// historySetup serves /api/history/sessions over rows and a config dir of its own.
func historySetup(t *testing.T, live map[string]bool, liveErr error, rows ...repo.AgentCostRow) (h http.Handler, projects string) {
	t.Helper()
	h, projects, _ = historySetupWithImporter(t, live, liveErr, rows...)
	return h, projects
}

func historySetupWithImporter(t *testing.T, live map[string]bool, liveErr error, rows ...repo.AgentCostRow) (http.Handler, string, *history.Importer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", home)
	bundle, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = bundle.Close() })
	costRepo := repo.NewAgentCostTrendRepo(bundle.Client)
	if err := costRepo.Upsert(t.Context(), rows); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	imp := history.NewImporter(costRepo)
	r := chi.NewRouter()
	NewHandler(bundle.DB).WithPreview(imp.Preview).
		MountHistory(r, func(context.Context) (map[string]bool, error) { return live, liveErr })
	return r, filepath.Join(home, "projects"), imp
}

func writeTranscript(t *testing.T, projects, id, raw string, mtime time.Time) {
	t.Helper()
	path := filepath.Join(projects, "-work-acme", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func historyIDs(t *testing.T, h http.Handler, query string) ([]string, historyResponse) {
	t.Helper()
	var got historyResponse
	if c := get(t, h, "/api/history/sessions?"+query, &got); c != http.StatusOK {
		t.Fatalf("%q: status %d", query, c)
	}
	ids := []string{}
	for _, r := range got.Rows {
		ids = append(ids, r.SessionID)
	}
	return ids, got
}

func TestHistory_RunningSessionHidesOnlyItself(t *testing.T) {
	h, _ := historySetup(t, map[string]bool{sid(1): true}, nil, row(sid(1), "2026-10-20", 1), row(sid(2), "2026-10-19", 1))
	if ids, got := historyIDs(t, h, ""); fmt.Sprint(ids) != fmt.Sprint([]string{sid(2)}) || got.Total != 1 {
		t.Fatalf("ids = %v, total %d", ids, got.Total)
	}
}

func TestHistory_UnknownLiveAgentsKeepTheList(t *testing.T) {
	h, _ := historySetup(t, nil, errors.New("ps failed"), row(sid(1), "2026-10-20", 1))
	if ids, _ := historyIDs(t, h, ""); len(ids) != 1 {
		t.Fatalf("ids = %v", ids)
	}
}

func TestHistory_SearchesAndPagesEverySession(t *testing.T) {
	var rows []repo.AgentCostRow
	for i := range 150 {
		r := row(sid(i), "2026-10-20", 1)
		r.RecordedAt = r.RecordedAt.Add(-time.Duration(i) * time.Hour)
		rows = append(rows, r)
	}
	rows[149].Title = "Über-Seite neu bauen"
	rows[148].ProjectName = "Homepage"
	h, _ := historySetup(t, nil, nil, rows...)

	ids, got := historyIDs(t, h, "limit=50&offset=100")
	if got.Total != 150 || len(ids) != 50 || ids[0] != sid(100) || ids[49] != sid(149) {
		t.Fatalf("total %d, %d rows, %v", got.Total, len(ids), ids)
	}
	for q, want := range map[string]string{"ÜBER-seite": sid(149), " homepage ": sid(148), sid(7): sid(7)} {
		if ids, got := historyIDs(t, h, "q="+url.QueryEscape(q)); len(ids) != 1 || ids[0] != want || got.Total != 1 {
			t.Errorf("q=%q: %v (total %d), want %s", q, ids, got.Total, want)
		}
	}
	if ids, _ := historyIDs(t, h, "offset=500"); len(ids) != 0 {
		t.Errorf("past the end: %v", ids)
	}
	for _, q := range []string{"limit=0", "limit=201", "offset=-1", "limit=x"} {
		if c := get(t, h, "/api/history/sessions?"+q, nil); c != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", q, c)
		}
	}
}

func TestHistory_ShowsASessionTheImporterHasNotRead(t *testing.T) {
	h, projects := historySetup(t, nil, nil, row(sid(1), "2026-10-20", 1), row("agent-abc", "2026-10-21", 1))
	writeTranscript(t, projects, sid(2), `{"type":"user","timestamp":"2026-10-22T10:00:00Z","cwd":"/work/acme","message":{"role":"user","content":"Fix the router"}}
{"type":"assistant","timestamp":"2026-10-22T10:00:05Z","cwd":"/work/acme/sub","message":{"role":"assistant","model":"m","usage":{"input_tokens":1,"output_tokens":1}}}
`, day("2026-10-22"))

	ids, got := historyIDs(t, h, "")
	if fmt.Sprint(ids) != fmt.Sprint([]string{sid(2), sid(1)}) {
		t.Fatalf("ids = %v", ids)
	}
	fresh, gone := got.Rows[0], got.Rows[1]
	if fresh.Title != "Fix the router" || fresh.CostSource != "" || !fresh.HasTranscript || fresh.RecordedAt != "2026-10-22T10:00:00Z" {
		t.Errorf("fresh = %+v", fresh)
	}
	// Resume needs the folder the session started in, not the one it last moved to.
	if fresh.Cwd != "/work/acme" {
		t.Errorf("cwd = %q", fresh.Cwd)
	}
	if gone.HasTranscript || gone.Cwd != "" || gone.CostSource == "" {
		t.Errorf("gone = %+v", gone)
	}
	if ids, _ := historyIDs(t, h, "q=ROUTER"); len(ids) != 1 || ids[0] != sid(2) {
		t.Errorf("search: %v", ids)
	}
}

// A new session claims no cost; once imported, the list shows the priced part and
// says that the rest has no known price.
func TestHistory_CostOfAnUnpricedModelIsMarkedOnceImported(t *testing.T) {
	h, projects, imp := historySetupWithImporter(t, nil, nil)
	reply := func(id, model string) string {
		return `{"type":"assistant","timestamp":"2026-10-22T10:00:05Z","cwd":"/work/acme","message":{"id":"` + id + `","role":"assistant","model":"` + model + `","usage":{"input_tokens":1000000,"output_tokens":0}}}` + "\n"
	}
	// Claude Code repeats a response's usage on every line of it.
	writeTranscript(t, projects, sid(1), reply("a", "claude-opus-4-5")+reply("a", "claude-opus-4-5")+reply("b", "no-such-model"), day("2026-10-22"))

	_, got := historyIDs(t, h, "")
	if s := got.Rows[0]; s.CostSource != "" || s.CostUSD != 0 || s.CostUnknownModel {
		t.Fatalf("before the import: %+v", s)
	}
	imp.RunScheduled(t.Context(), 0)
	_, got = historyIDs(t, h, "")
	if s := got.Rows[0]; s.CostSource != "estimate" || s.CostUSD != 5 || !s.CostUnknownModel || s.InputTokens != 2_000_000 {
		t.Fatalf("after the import: %+v", s)
	}
}

// A stored session that was resumed and has just ended belongs on top before the next scan.
func TestHistory_ResumedSessionMovesUpBeforeTheNextScan(t *testing.T) {
	resumed, other, untouched, rescan := row(sid(1), "2026-10-01", 1), row(sid(2), "2026-10-20", 1), row(sid(3), "2026-10-02", 1), row(sid(4), "2026-10-03", 1)
	resumed.SourceMtime = day("2026-10-01").UnixNano()
	untouched.SourceMtime = day("2026-10-21").UnixNano()
	rescan.SourceMtime = 0 // reset by a migration: says nothing about the file
	h, projects := historySetup(t, nil, nil, resumed, other, untouched, rescan)
	for id, d := range map[string]string{sid(1): "2026-10-22", sid(3): "2026-10-21", sid(4): "2026-10-23"} {
		writeTranscript(t, projects, id, `{"cwd":"/work/acme"}`+"\n", day(d))
	}

	ids, got := historyIDs(t, h, "")
	if fmt.Sprint(ids) != fmt.Sprint([]string{sid(1), sid(2), sid(4), sid(3)}) || got.Rows[0].RecordedAt != "2026-10-22T10:00:00Z" {
		t.Fatalf("ids = %v, first ended %s", ids, got.Rows[0].RecordedAt)
	}
}

func TestHistory_SessionIDMatchesFromItsStart(t *testing.T) {
	h, _ := historySetup(t, nil, nil, row(sid(42), "2026-10-20", 1))
	for q, want := range map[string]int{"1111": 1, "42": 0} {
		if ids, _ := historyIDs(t, h, "q="+q); len(ids) != want {
			t.Errorf("q=%s: %d rows, want %d", q, len(ids), want)
		}
	}
}

func TestDescribeNew_StopsWhenTheRequestIsGone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	h := NewHandler(nil).WithPreview(func(context.Context, parser.SessionFile) (repo.AgentCostRow, error) {
		calls++
		cancel()
		return repo.AgentCostRow{}, nil
	})
	h.describeNew(ctx, []historyRow{{HasTranscript: true}, {HasTranscript: true}}, nil)
	if calls != 1 {
		t.Fatalf("read %d transcripts for an abandoned request, want 1", calls)
	}
}

func TestHistory_SearchesTheConversationsOnRequest(t *testing.T) {
	h, projects := historySetup(t, map[string]bool{sid(3): true}, nil, row(sid(1), "2026-10-20", 1), row(sid(2), "2026-10-19", 1))
	said := func(text string) string {
		return `{"type":"user","cwd":"/work/acme","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	old := time.Now().Add(-time.Hour)
	for n, text := range map[int]string{1: "the needle is here", 2: "nothing", 3: "a needle in a running session", 4: "Needle, never imported"} {
		writeTranscript(t, projects, sid(n), said(text), old)
	}

	if ids, _ := historyIDs(t, h, "q=needle+is"); len(ids) != 0 {
		t.Errorf("without content=1: %v", ids)
	}
	ids, got := historyIDs(t, h, "q=needle&content=1")
	if len(ids) != 2 || !slices.Contains(ids, sid(1)) || !slices.Contains(ids, sid(4)) {
		t.Fatalf("content search: %v", ids)
	}
	for _, r := range got.Rows {
		if r.SessionID == sid(1) && (r.Snippet == nil || *r.Snippet != parser.Snippet{Before: "the ", Match: "needle", After: " is here"}) {
			t.Errorf("snippet: %+v", r.Snippet)
		}
	}

	// A refresh trusts an unchanged file and reads a changed one again.
	writeTranscript(t, projects, sid(1), said("gone, but the file looks the same"), old)
	writeTranscript(t, projects, sid(2), said("now a needle"), old.Add(time.Minute))
	if ids, _ := historyIDs(t, h, "q=needle&content=1"); len(ids) != 3 {
		t.Errorf("after a change: %v", ids)
	}
	if ids, _ := historyIDs(t, h, "q=now+a&content=1"); len(ids) != 1 || ids[0] != sid(2) {
		t.Errorf("another text: %v", ids)
	}
}
