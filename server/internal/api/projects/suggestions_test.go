package projects

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

// The setup and the settings offer the folders of past sessions as projects:
// one entry per repository, and nothing the user already has or cannot use.
func TestSuggestions(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("KONTOR_CLAUDE_CONFIG_DIRS", "")
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", "")
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	dir := func(p ...string) string {
		d := filepath.Join(append([]string{home}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	git := func(cwd string, args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", cwd, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(home, "init", "-q") // dotfiles: must not swallow every folder below
	repo := dir("code", "shop")
	git(repo, "init", "-q")
	git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	worktree := filepath.Join(home, "code", "shop-fix")
	git(repo, "worktree", "add", "-q", worktree)
	mine := dir("code", "mine")
	git(mine, "init", "-q")

	n := 0
	now := time.Now().Truncate(time.Second)
	session := func(cwd string, age time.Duration) {
		n++
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
		p := filepath.Join(dir(".claude", "projects", fmt.Sprintf("p%d", n)), id+".jsonl")
		if err := os.WriteFile(p, []byte(fmt.Sprintf(`{"type":"user","cwd":%q}`, cwd)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	session(repo, 3*time.Hour)
	session(dir("code", "shop", "web"), 2*time.Hour)
	session(worktree, 5*time.Hour)
	session(dir("notes"), time.Hour)
	session(dir("code", "mine", "sub"), 0)
	session(filepath.Join(home, "deleted"), 0)
	session(home, 0)
	session("/", 0)
	session(dir(".claude", "skills"), 0)
	if err := os.MkdirAll(filepath.Join(cache, "kontor", "session"), 0o755); err != nil {
		t.Fatal(err)
	}
	session(filepath.Join(cache, "kontor", "session"), 0)

	h := newTestHandler(t, true)
	if _, err := h.folders.Create(t.Context(), seedProject(t, h), mine, nil, true); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	h.Mount(r)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, httptest.NewRequest("GET", "/api/projects/suggestions", nil))
	if rr.Code != 200 {
		t.Fatalf("got %d: %s", rr.Code, rr.Body.String())
	}
	var got []suggestionView
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []suggestionView{
		{Path: filepath.Join(home, "notes"), Name: "notes", Sessions: 1, LastUsed: now.Add(-time.Hour).UTC().Format(time.RFC3339)},
		{Path: repo, Name: "shop", Sessions: 3, LastUsed: now.Add(-2 * time.Hour).UTC().Format(time.RFC3339)},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestChooseFoldersNeedsTheSingleUserMode(t *testing.T) {
	require.ErrorContains(t, newTestHandler(t, false).ChooseFolders(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/projects/choose-folders", nil)), "without logins")

	t.Setenv("PATH", t.TempDir())
	require.ErrorContains(t, newTestHandler(t, true).ChooseFolders(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/projects/choose-folders", nil)), "no folder dialog")
}
