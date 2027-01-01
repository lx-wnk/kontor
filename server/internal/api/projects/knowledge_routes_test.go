package projects

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKnowledge(t *testing.T) {
	h := newTestHandler(t, false)
	id := seedProject(t, h)
	do := func(method, path, body string, admin bool) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		authedRouter(h).ServeHTTP(rr, withJWT(t, httptest.NewRequest(method, "/api/projects/"+id+path, bytes.NewBufferString(body)), admin))
		return rr
	}
	expect := func(rr *httptest.ResponseRecorder, code int, parts ...string) {
		t.Helper()
		if rr.Code != code {
			t.Fatalf("got %d, want %d: %s", rr.Code, code, rr.Body)
		}
		for _, p := range parts {
			if !strings.Contains(rr.Body.String(), p) {
				t.Fatalf("no %s in %s", p, rr.Body)
			}
		}
	}
	expect(do("GET", "/knowledge", "", false), http.StatusOK, `"folders":[]`, `"files":[]`)

	dir := t.TempDir()
	for name, text := range map[string]string{"docs/a.md": "# Alpha", "app/b.json": "# Beta"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.folders.Create(t.Context(), id, dir, nil, true); err != nil {
		t.Fatal(err)
	}
	expect(do("GET", "/knowledge", "", false), http.StatusOK, `"path":"docs/a.md"`)
	expect(do("GET", "/knowledge/file?path=docs/a.md", "", false), http.StatusOK, `"body":"# Alpha"`)
	expect(do("GET", "/knowledge/file?path=app/b.json", "", false), http.StatusNotFound)
	expect(do("GET", "/knowledge/search?q=alpha", "", false), http.StatusOK, `"snippet":"# Alpha"`)
	expect(do("GET", "/knowledge/search?q=%20", "", false), http.StatusBadRequest)
	expect(do("GET", "/knowledge?state=refs/heads/gone", "", false), http.StatusNotFound, "does not exist any more")
	expect(do("GET", "/knowledge?folder=gone", "", false), http.StatusNotFound)

	expect(do("PATCH", "", `{"knowledgePaths":"app"}`, false), http.StatusForbidden)
	expect(do("PATCH", "", `{"knowledgePaths":"../x"}`, true), http.StatusBadRequest)
	expect(do("PATCH", "", `{"knowledgePaths":"app"}`, true), http.StatusOK, `"knowledgePaths":"app"`)
	expect(do("GET", "/knowledge/file?path=app/b.json", "", false), http.StatusOK, "# Beta")
	expect(do("GET", "/knowledge/file?path=docs/a.md", "", false), http.StatusNotFound)
	expect(do("PATCH", "", `{"knowledgePaths":null}`, true), http.StatusOK)
	expect(do("GET", "/knowledge/file?path=docs/a.md", "", false), http.StatusOK)
}
