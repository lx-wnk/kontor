package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

// gitResolveTimeout bounds each git invocation so a slow/hung repo can never
// stall its caller.
const gitResolveTimeout = 3 * time.Second

// CostProjectResolver maps a session working directory to a stable grouping key
// (path) and a human display name. Resolution precedence, given an absolute cwd:
//
//  1. Dashboard project: the ProjectFolder whose path is the longest prefix of
//     cwd → that folder's owning Project name (key = folder path).
//  2. Git repo root: the main checkout, with linked worktrees collapsed onto it
//     (RepoRoot) → key = root, name = filepath.Base(root).
//  3. Fallback: the cwd itself → name = filepath.Base(cwd).
//
// Results are cached per cwd (many sessions share a handful of cwds), and the
// dashboard folder list is loaded once on first use. Safe for concurrent use.
//
// It satisfies the history.ProjectResolver interface structurally; the wiring in
// the composition root performs the assignment, so this package does not depend
// on the history package.
type CostProjectResolver struct {
	folders repo.ProjectFolderRepo

	mu       sync.Mutex
	cache    map[string][2]string // cwd → {path, name}
	folders0 ProjectFolderIndex   // loaded once
	loaded   bool
}

type folderEntry struct {
	path      string
	projectID string
	name      string
}

// ProjectFolderIndex matches a cwd to the registered project folder that
// contains it, most specific folder first.
type ProjectFolderIndex []folderEntry

// NewProjectFolderIndex indexes rows, which need their project edge loaded
// (ProjectFolderRepo.ListAll loads it).
func NewProjectFolderIndex(rows []*ent.ProjectFolder) ProjectFolderIndex {
	idx := make(ProjectFolderIndex, 0, len(rows))
	for _, f := range rows {
		e := folderEntry{path: filepath.Clean(f.Path)}
		if f.Edges.Project != nil {
			e.projectID = f.Edges.Project.ID
			e.name = f.Edges.Project.Name
		}
		idx = append(idx, e)
	}
	sort.Slice(idx, func(i, j int) bool { return len(idx[i].path) > len(idx[j].path) })
	return idx
}

// Match returns the ID and name of the project whose folder contains cwd.
func (idx ProjectFolderIndex) Match(cwd string) (projectID, name string, ok bool) {
	if cwd == "" {
		return "", "", false
	}
	f, found := matchFolder(filepath.Clean(cwd), idx)
	if !found || f.projectID == "" {
		return "", "", false
	}
	return f.projectID, f.name, true
}

// matchFolder returns the first folder that is clean or an ancestor of it;
// folders must be sorted longest path first.
func matchFolder(clean string, folders []folderEntry) (folderEntry, bool) {
	for _, f := range folders {
		if f.path == "" {
			continue
		}
		if clean == f.path || strings.HasPrefix(clean, f.path+string(filepath.Separator)) {
			return f, true
		}
	}
	return folderEntry{}, false
}

// NewCostProjectResolver builds a resolver backed by the dashboard ProjectFolder
// repo. folders may be nil, in which case dashboard-project matching is skipped
// and resolution falls through to git/basename.
func NewCostProjectResolver(folders repo.ProjectFolderRepo) *CostProjectResolver {
	return &CostProjectResolver{folders: folders, cache: make(map[string][2]string)}
}

// Resolve returns the grouping key (path) and display name for a session cwd.
func (r *CostProjectResolver) Resolve(ctx context.Context, cwd string) (string, string) {
	if cwd == "" {
		return "", ""
	}
	// The result is cached for the process: a caller that gives up (an aborted
	// request) must not turn into a wrong project for everyone after it.
	ctx = context.WithoutCancel(ctx)

	r.mu.Lock()
	if v, ok := r.cache[cwd]; ok {
		r.mu.Unlock()
		return v[0], v[1]
	}
	r.ensureFoldersLocked(ctx)
	folders, complete := r.folders0, r.loaded
	r.mu.Unlock()

	path, name := resolveUncached(cwd, folders)

	if complete { // without the folder list this may be the wrong tier
		r.mu.Lock()
		r.cache[cwd] = [2]string{path, name}
		r.mu.Unlock()
	}
	return path, name
}

// ensureFoldersLocked loads the dashboard folder list once; a failed load is
// tried again on the next call. Caller holds r.mu.
func (r *CostProjectResolver) ensureFoldersLocked(ctx context.Context) {
	if r.loaded || r.folders == nil {
		r.loaded = true
		return
	}
	rows, err := r.folders.ListAll(ctx)
	if err != nil {
		return // leave folders0 empty; resolution falls through to git/basename
	}
	r.folders0 = NewProjectFolderIndex(rows)
	r.loaded = true
}

// resolveUncached applies the three-tier precedence for a single cwd.
func resolveUncached(cwd string, folders []folderEntry) (string, string) {
	clean := filepath.Clean(cwd)

	// 1. Dashboard folder prefix match (folders are sorted longest-first).
	if f, ok := matchFolder(clean, folders); ok {
		name := f.name
		if name == "" {
			name = filepath.Base(f.path)
		}
		return f.path, name
	}

	// 2. Git repo root, with worktrees collapsed onto the main checkout.
	if root, ok := RepoRoot(clean); ok {
		return root, filepath.Base(root)
	}

	// 3. Fallback: the cwd itself.
	return clean, filepath.Base(clean)
}

// RepoRoot returns the main repository root for cwd, collapsing linked
// worktrees onto the primary checkout; false outside a repository. It reads
// what git would, without a process: callers ask for hundreds of folders.
func RepoRoot(cwd string) (string, bool) {
	dir, err := filepath.EvalSymlinks(cwd) // git answers with the real path
	if err != nil || !filepath.IsAbs(dir) {
		return "", false
	}
	for {
		dotGit := filepath.Join(dir, ".git")
		if isGitDir(dotGit) {
			return dir, true
		}
		// A linked worktree or a submodule has a file there that names its git directory.
		if raw, err := os.ReadFile(dotGit); err == nil { // #nosec G304 -- a .git file above a session's folder
			target, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
			gitDir := absFrom(dir, strings.TrimSpace(target))
			if !ok || !isGitDir(gitDir) {
				return "", false // git stops here too, for example after the main checkout moved
			}
			// Only a linked worktree shares the git directory of another checkout.
			if common, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil { // #nosec G304 G703 -- where git looks too; only read
				if c := absFrom(gitDir, strings.TrimSpace(string(common))); filepath.Base(c) == ".git" {
					return filepath.Dir(c), true
				}
			}
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// isGitDir reports whether path is a git directory; an empty .git folder is none.
func isGitDir(path string) bool {
	info, err := os.Lstat(filepath.Join(path, "HEAD")) // #nosec G703 -- only looks whether it is there
	return err == nil && !info.IsDir()
}

func absFrom(base, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// OriginRepo returns the repository a checkout was cloned from as "owner/name" in
// lower case (see RepoSlug), or "".
func OriginRepo(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, gitResolveTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return ""
	}
	return RepoSlug(string(out))
}

// RepoSlug reduces a remote URL or a repository name to "owner/name" in lower case,
// so that both can be compared; "" when it holds no owner.
func RepoSlug(remote string) string {
	remote = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(remote), "/"), ".git")
	parts := strings.FieldsFunc(remote, func(r rune) bool { return r == '/' || r == ':' })
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(parts[len(parts)-2] + "/" + parts[len(parts)-1])
}
