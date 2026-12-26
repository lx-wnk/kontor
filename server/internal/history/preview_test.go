package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/parser"
)

func TestPreview_ReadsBothEndsOfALargeTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	raw := `{"type":"user","timestamp":"2026-10-20T10:00:00Z","cwd":"/work/acme","message":{"role":"user","content":"first prompt"}}` + "\n" +
		`{"type":"x","pad":"` + strings.Repeat("x", 3*previewBytes) + `"}` + "\n" +
		`{"type":"ai-title","aiTitle":"Generated title"}` + "\n"
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	ended := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	got, err := NewImporter(nil).Preview(t.Context(), parser.SessionFile{SessionID: "s", Path: path, ModTime: ended})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Generated title" || got.ProjectName != "acme" || got.ProjectPath != "/work/acme" || !got.RecordedAt.Equal(ended) {
		t.Fatalf("got %+v", got)
	}
	if got.CostSource != "" {
		t.Fatalf("cost source %q, want none: a partial read has no usage", got.CostSource)
	}
}
