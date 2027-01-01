package knowledge_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/knowledge"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo has main checked out, feat/wt in a worktree and feat/ref nowhere, each with its
// own version of docs/plan.md, and an ignored outputs folder.
func newRepo(t *testing.T) (repo, wt string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, wt = filepath.Join(base, "repo"), filepath.Join(base, "wt")
	write(t, repo, ".gitignore", "outputs/\n")
	write(t, repo, "README.md", "# Shop")
	write(t, repo, "src/notes.md", "next to the code")
	write(t, repo, "src/app.json", "{}")
	write(t, repo, "docs/plan.md", "plan on main")
	write(t, repo, "docs/.env", "TOKEN=x")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "one")
	git(t, repo, "switch", "-qc", "feat/ref")
	write(t, repo, "docs/plan.md", "plan on the other branch\nsecond   line")
	write(t, repo, ".agent-context/only-ref.md", "only here")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "two")
	git(t, repo, "switch", "-q", "main")
	git(t, repo, "worktree", "add", "-q", "-b", "feat/wt", wt)
	write(t, wt, "docs/plan.md", "plan being edited")
	write(t, wt, "docs/new.md", "not committed yet")
	write(t, repo, "outputs/report.md", "the report")
	return repo, wt
}

func open(t *testing.T, folder, branch string) *knowledge.View {
	t.Helper()
	states, err := knowledge.States(t.Context(), folder)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := knowledge.Find(states, branch)
	if !ok {
		t.Fatalf("no state %q in %+v", branch, states)
	}
	v, err := knowledge.Open(t.Context(), folder, nil, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func paths(v *knowledge.View) []string {
	var out []string
	for _, f := range v.Files {
		p := f.Path
		if f.Untracked {
			p += " (untracked)"
		}
		out = append(out, p)
	}
	return out
}

func TestEveryStateHasItsOwnDocuments(t *testing.T) {
	repo, _ := newRepo(t)
	for _, tc := range []struct {
		branch string
		files  []string
		plan   string
	}{
		{"main", []string{"README.md", "docs/plan.md", "outputs/report.md (untracked)", "src/notes.md"}, "plan on main"},
		{"feat/wt", []string{"README.md", "docs/new.md (untracked)", "docs/plan.md", "outputs/report.md (untracked)", "src/notes.md"}, "plan being edited"},
		{"feat/ref", []string{".agent-context/only-ref.md", "README.md", "docs/plan.md", "outputs/report.md (untracked)", "src/notes.md"}, "plan on the other branch\nsecond   line"},
	} {
		v := open(t, repo, tc.branch)
		if got := paths(v); !slices.Equal(got, tc.files) {
			t.Errorf("%s: files %q, want %q", tc.branch, got, tc.files)
		}
		if _, text, err := v.Read(t.Context(), "docs/plan.md"); err != nil || text != tc.plan {
			t.Errorf("%s: plan %q, %v", tc.branch, text, err)
		}
		if _, text, err := v.Read(t.Context(), "outputs/report.md"); err != nil || text != "the report" {
			t.Errorf("%s: report %q, %v", tc.branch, text, err)
		}
		for _, p := range []string{"src/app.json", "docs/.env", "../wt/README.md", "/etc/hosts", ""} {
			if _, _, err := v.Read(t.Context(), p); !errors.Is(err, knowledge.ErrNoFile) {
				t.Errorf("%s: Read(%q) = %v, want ErrNoFile", tc.branch, p, err)
			}
		}
	}
}

func TestChangesShowWithoutAnyRefresh(t *testing.T) {
	repo, _ := newRepo(t)
	before := open(t, repo, "feat/ref")
	git(t, repo, "branch", "-f", "feat/ref", "main")
	if got := paths(open(t, repo, "feat/ref")); slices.Contains(got, ".agent-context/only-ref.md") {
		t.Errorf("still lists a file the branch lost: %q (before: %q)", got, paths(before))
	}
}

func TestSubfolderOfARepository(t *testing.T) {
	repo, _ := newRepo(t)
	write(t, repo, "apps/shop/docs/a.md", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "three")
	git(t, repo, "branch", "later")
	for _, branch := range []string{"main", "later"} {
		if got := paths(open(t, filepath.Join(repo, "apps/shop"), branch)); !slices.Equal(got, []string{"docs/a.md"}) {
			t.Errorf("%s: %q", branch, got)
		}
	}
	// feat/wt has no such folder.
	states, err := knowledge.States(t.Context(), filepath.Join(repo, "apps/shop"))
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := knowledge.Find(states, "feat/wt"); ok && s.Path != "" {
		t.Errorf("lists a worktree without the folder: %+v", s)
	}
}

func TestFolderOutsideGit(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "docs/a.md", "hello")
	states, err := knowledge.States(t.Context(), dir)
	if err != nil || len(states) != 1 || states[0].ID != "" {
		t.Fatalf("states %+v, %v", states, err)
	}
	v, err := knowledge.Open(t.Context(), dir, nil, states[0])
	if err != nil || !slices.Equal(paths(v), []string{"docs/a.md"}) {
		t.Errorf("files %q, %v", paths(v), err)
	}
	if _, err := knowledge.States(t.Context(), filepath.Join(dir, "gone")); !errors.Is(err, knowledge.ErrNoFolder) {
		t.Errorf("missing folder: %v", err)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	write(t, outside, "secret.md", "secret")
	write(t, dir, "private/inside.md", "private")
	write(t, dir, "docs/a.md", "a")
	for link, target := range map[string]string{
		"outputs":         outside,
		".agent-context":  "private",
		"docs/secret.md":  filepath.Join(outside, "secret.md"),
		"docs/inside.md":  "../private/inside.md",
		"docs/privatedir": "../private",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ named, want []string }{
		{nil, []string{"docs/a.md", "private/inside.md"}},
		{[]string{".agent-context", "docs", "outputs", "outputs/*", "docs/*/*"}, []string{"docs/a.md"}},
	} {
		v, err := knowledge.Open(t.Context(), dir, tc.named, knowledge.State{})
		if err != nil || !slices.Equal(paths(v), tc.want) {
			t.Errorf("%q: files %q, %v", tc.named, paths(v), err)
		}
	}
}

func TestDocumentsAreDiscovered(t *testing.T) {
	repo, _ := newRepo(t)
	for _, name := range []string{
		"packages/cart/README.md", "packages/cart/Docs/prices.csv", "research/2026/findings.json", ".claude/agents/review.md", // found
		"package.json", "src/config.yaml", "requirements.txt", "node_modules/x/README.md", "app/vendor/y/docs/a.md", // not
	} {
		write(t, repo, name, "text")
	}
	git(t, repo, "add", "-f", ".")
	git(t, repo, "commit", "-qm", "three")
	git(t, repo, "branch", "later")
	git(t, repo, "worktree", "add", "-q", "-b", "nested", filepath.Join(repo, ".worktrees/nested"))
	want := []string{
		".claude/agents/review.md", "README.md", "docs/plan.md", "outputs/report.md", "packages/cart/Docs/prices.csv",
		"packages/cart/README.md", "research/2026/findings.json", "src/notes.md",
	}
	for _, branch := range []string{"main", "later"} { // from disk and from git
		if got := paths(open(t, repo, branch)); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", branch, got, want)
		}
	}
	v, err := knowledge.Open(t.Context(), repo, []string{"src"}, knowledge.State{})
	if err != nil || !slices.Equal(paths(v), []string{"src/app.json", "src/config.yaml", "src/notes.md"}) {
		t.Errorf("named paths replace the discovery: %q, %v", paths(v), err)
	}
}

func TestSearch(t *testing.T) {
	repo, _ := newRepo(t)
	write(t, repo, "docs/plan.md", "branch first, then the other thing")
	search := func(branch, q string) (out []string) {
		t.Helper()
		hits, _, err := open(t, repo, branch).Search(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			out = append(out, h.Path+": "+h.Snippet)
		}
		return out
	}
	for _, tc := range []struct{ branch, q, want string }{
		{"feat/ref", "OTHER  branch", "docs/plan.md: plan on the other branch second line"},
		{"main", "other branch", "docs/plan.md: branch first, then the other thing"},
		{"main", "report outputs", "outputs/report.md: the report"},
		{"main", "plan nowhere", ""},
		{"main", "TOKEN", ""},
		{"feat/ref", "  ", ""},
	} {
		if got := strings.Join(search(tc.branch, tc.q), "|"); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.branch, tc.q, got, tc.want)
		}
	}
}

func TestLargeDocumentIsListedButNotRead(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "docs/big.json", strings.Repeat("x", 1<<20+1))
	v, err := knowledge.Open(t.Context(), dir, nil, knowledge.State{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.Read(t.Context(), "docs/big.json"); !errors.Is(err, knowledge.ErrTooLarge) {
		t.Errorf("Read: %v", err)
	}
	if _, truncated, err := v.Search(t.Context(), "x"); err != nil || !truncated {
		t.Errorf("Search must say that it left a document out: %v, %v", truncated, err)
	}
}

func TestRemoteBranches(t *testing.T) {
	repo, _ := newRepo(t)
	clone := filepath.Join(t.TempDir(), "clone")
	git(t, repo, "clone", "-q", repo, clone)
	states, err := knowledge.States(t.Context(), clone)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range states {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	// origin/main says the same as main, origin/HEAD is no branch.
	if want := []string{"", "refs/remotes/origin/feat/ref", "refs/remotes/origin/feat/wt"}; !slices.Equal(ids, want) {
		t.Errorf("states %q, want %q", ids, want)
	}
	if _, text, err := open(t, clone, "feat/ref").Read(t.Context(), ".agent-context/only-ref.md"); err != nil || text != "only here" {
		t.Errorf("%q, %v", text, err)
	}
	if _, err := knowledge.ByID(states, "--output=/tmp/x"); !errors.Is(err, knowledge.ErrNoState) {
		t.Errorf("ByID: %v", err)
	}
}
