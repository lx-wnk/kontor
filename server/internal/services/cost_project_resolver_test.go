package services

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestProjectFolderIndex_Match(t *testing.T) {
	idx := NewProjectFolderIndex([]*ent.ProjectFolder{
		{Path: "/code/acme", Edges: ent.ProjectFolderEdges{Project: &ent.Project{ID: "p-acme", Name: "Acme"}}},
		{Path: "/code/acme/sub/", Edges: ent.ProjectFolderEdges{Project: &ent.Project{ID: "p-sub", Name: "Sub"}}},
		{Path: "/code/orphan"},
	})

	id, name, ok := idx.Match("/code/acme/sub/pkg")
	assert.True(t, ok)
	assert.Equal(t, "p-sub", id)
	assert.Equal(t, "Sub", name)

	id, _, ok = idx.Match("/code/acme/other")
	assert.True(t, ok)
	assert.Equal(t, "p-acme", id)

	_, _, ok = idx.Match("/code/acme-tools")
	assert.False(t, ok, "prefix match must stop at a path separator")
	_, _, ok = idx.Match("/code/orphan/x")
	assert.False(t, ok, "a folder without a loaded project is no match")
	_, _, ok = idx.Match("")
	assert.False(t, ok)
}

func TestResolveUncached_DashboardFolderMatchWins(t *testing.T) {
	// ensureFoldersLocked sorts folders longest-first; mirror that ordering here.
	folders := []folderEntry{
		{path: "/code/acme/sub", name: "Acme Sub"},
		{path: "/code/acme", name: "Acme"},
	}

	// cwd under the more specific folder → that folder wins.
	path, name := resolveUncached("/code/acme/sub/pkg", folders)
	assert.Equal(t, "/code/acme/sub", path)
	assert.Equal(t, "Acme Sub", name)

	// cwd under only the broader folder.
	path, name = resolveUncached("/code/acme/other", folders)
	assert.Equal(t, "/code/acme", path)
	assert.Equal(t, "Acme", name)

	// Exact match on a folder path.
	path, name = resolveUncached("/code/acme", folders)
	assert.Equal(t, "/code/acme", path)
	assert.Equal(t, "Acme", name)
}

func TestResolveUncached_PrefixIsBoundaryAware(t *testing.T) {
	folders := []folderEntry{{path: "/code/acme", name: "Acme"}}
	// "/code/acme-tools" must NOT match "/code/acme" (no trailing separator).
	// It is not a git repo here, so it falls through to the basename fallback.
	path, name := resolveUncached("/code/acme-tools", folders)
	assert.Equal(t, "/code/acme-tools", path)
	assert.Equal(t, "acme-tools", name)
}

func TestResolveUncached_FallbackToBasename(t *testing.T) {
	// A non-git temp dir with no matching folder → fallback path = cwd, name = base.
	dir := t.TempDir()
	path, name := resolveUncached(dir, nil)
	assert.Equal(t, filepath.Clean(dir), path)
	assert.Equal(t, filepath.Base(dir), name)
}

func TestCostProjectResolver_EmptyCwd(t *testing.T) {
	r := NewCostProjectResolver(nil)
	path, name := r.Resolve(context.Background(), "")
	assert.Empty(t, path)
	assert.Empty(t, name)
}

func TestCostProjectResolver_CachesResult(t *testing.T) {
	r := NewCostProjectResolver(nil) // nil folders → dashboard match skipped
	dir := t.TempDir()
	p1, n1 := r.Resolve(context.Background(), dir)
	p2, n2 := r.Resolve(context.Background(), dir)
	assert.Equal(t, p1, p2)
	assert.Equal(t, n1, n2)
	// Second call must be served from cache.
	r.mu.Lock()
	_, cached := r.cache[dir]
	r.mu.Unlock()
	assert.True(t, cached, "result should be cached after first Resolve")
}

// folderRepo answers ListAll the way a database does: not on a cancelled context.
type folderRepo struct {
	repo.ProjectFolderRepo
	fail error
	rows []*ent.ProjectFolder
}

func (r *folderRepo) ListAll(ctx context.Context) ([]*ent.ProjectFolder, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return r.rows, r.fail
}

// The History page resolves with its request's context. An aborted request must
// not leave a fallback in the cache, which the importer would store for good.
func TestCostProjectResolver_CancelledCallerDoesNotPoisonTheCache(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, exec.Command("git", "init", "-q", root).Run())
	sub := filepath.Join(root, "frontend")
	require.NoError(t, os.Mkdir(sub, 0o755))
	r := NewCostProjectResolver(&folderRepo{rows: []*ent.ProjectFolder{
		{Path: "/code/acme", Edges: ent.ProjectFolderEdges{Project: &ent.Project{ID: "p", Name: "Acme"}}},
	}})

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	r.Resolve(cancelled, sub)

	path, _ := r.Resolve(t.Context(), sub)
	assert.Equal(t, root, path, "git repo root")
	_, name := r.Resolve(t.Context(), "/code/acme/web")
	assert.Equal(t, "Acme", name, "project folders still load")
}

func TestCostProjectResolver_RetriesAFailedFolderLoad(t *testing.T) {
	folders := &folderRepo{fail: errors.New("database is locked"), rows: []*ent.ProjectFolder{
		{Path: "/code/acme", Edges: ent.ProjectFolderEdges{Project: &ent.Project{ID: "p", Name: "Acme"}}},
	}}
	r := NewCostProjectResolver(folders)
	r.Resolve(t.Context(), "/code/acme/web")
	folders.fail = nil
	_, name := r.Resolve(t.Context(), "/code/acme/web")
	assert.Equal(t, "Acme", name)
}

func TestRepoSlug(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:Acme/App.git\n":         "acme/app",
		"https://github.com/acme/app/":          "acme/app",
		"ssh://git@git.example.com:22/acme/app": "acme/app",
		"acme/app":                              "acme/app",
		"app":                                   "",
		"":                                      "",
	} {
		if got := RepoSlug(in); got != want {
			t.Errorf("RepoSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

// RepoRoot reads git's files itself, so it must say what git says.
func TestRepoRootAnswersLikeGit(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...).CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
		return strings.TrimSpace(string(out))
	}
	dir := func(p string) string {
		d := filepath.Join(base, p)
		require.NoError(t, os.MkdirAll(d, 0o755))
		return d
	}
	repo := dir("repo")
	git(repo, "init", "-q")
	git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	git(repo, "worktree", "add", "-q", "--detach", filepath.Join(base, "wt"))
	git(repo, "worktree", "add", "-q", "--detach", filepath.Join(base, "relative"))
	require.NoError(t, os.WriteFile(filepath.Join(base, "relative", ".git"), []byte("gitdir: ../repo/.git/worktrees/relative\n"), 0o600))
	super := dir("super")
	git(super, "init", "-q")
	git(super, "submodule", "--quiet", "add", repo, "sub")
	git(base, "clone", "-q", "--bare", repo, "bare.git")
	git(filepath.Join(base, "bare.git"), "worktree", "add", "-q", "--detach", filepath.Join(base, "bare-wt"))
	require.NoError(t, os.Symlink(repo, filepath.Join(base, "link")))
	require.NoError(t, os.WriteFile(filepath.Join(dir("moved"), ".git"), []byte("gitdir: /gone/.git/worktrees/x\n"), 0o600))

	for _, p := range []string{"repo/a/b", "wt/c", "plain/d", "repo/e/.git"} {
		dir(p)
	}
	for path, want := range map[string]string{
		"repo":        "repo",
		"repo/a/b":    "repo",
		"wt/c":        "repo",
		"relative":    "repo",
		"link":        "repo",
		"super":       "super",
		"super/sub":   "super/sub",
		"bare-wt":     "bare-wt",
		"bare.git":    "",
		"moved":       "",
		"plain/d":     "",
		"repo/e/.git": "repo", // an empty .git folder is no repository
		"missing":     "",
	} {
		cwd := filepath.Join(base, path)
		got, ok := RepoRoot(cwd)
		require.Equal(t, want != "", ok, path)
		if want == "" {
			require.Empty(t, got, path)
			continue
		}
		require.Equal(t, filepath.Join(base, want), got, path)
		common := git(cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if filepath.Base(common) == ".git" {
			require.Equal(t, filepath.Dir(common), got, path)
		} else {
			require.Equal(t, git(cwd, "rev-parse", "--show-toplevel"), got, path)
		}
	}
}
