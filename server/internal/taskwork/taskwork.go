// Package taskwork holds the git facts about one task's work: which branch and
// folder it is in, what it is compared with, and which actions are possible.
package taskwork

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/checkpoint"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

const maxDirtyPaths = 200

// installedDir is the folder, at any depth, whose untracked files are not part of
// the work: they are neither shown nor do they block an action.
const installedDir = "node_modules"

// ErrNoWork means the task has no branch of its own, so its changes can't be
// told from the user's.
var ErrNoWork = errors.New("task has no branch of its own")

// Work is the state of a task's work.
type Work struct {
	Dir             string // worktree, else the project folder
	HasWorktree     bool
	Branch          string // the branch checked out in the worktree, "" when detached
	CreatedByKontor bool   // made for this task: Kontor may delete the branch
	Target          string // "" = unknown
	BaseSHA         string // "" = unknown
	HeadSHA         string
	// Revision is the tree of the state shown, uncommitted files included. It is
	// "" only when the worktree holds a git repository without commits, which git
	// can't store.
	Revision   string
	Dirty      []string // at most 200 paths
	DirtyCount int
}

var runner = worktree.NewRunner()

// Resolve reads the state of t's work. It returns ErrNoWork for a task without
// a branch of its own.
func Resolve(ctx context.Context, t *ent.Task) (*Work, error) {
	if t.Kind == kindJob {
		return nil, ErrNoWork
	}
	taskBranch := worktree.CreateBranch(t.SourceBranch, t.Slug)
	landing := LandingOf(t)
	dir, hasWorktree := folder(ctx, t)
	w := &Work{Dir: dir, HasWorktree: hasWorktree, Branch: taskBranch}
	var err error
	if w.HasWorktree {
		if w.Branch, err = currentBranch(ctx, w.Dir); err != nil {
			return nil, err
		}
		if w.HeadSHA, err = git(ctx, w.Dir, "rev-parse", "--verify", "HEAD^{commit}"); err != nil {
			return nil, err
		}
	} else {
		if _, err := Dir(ctx, t); err != nil {
			return nil, err
		}
		if w.HeadSHA, err = commitSHA(ctx, w.Dir, "refs/heads/"+taskBranch); err != nil {
			return nil, err
		}
		if w.HeadSHA == "" && landing != nil {
			w.Branch = landing.Branch
			if w.HeadSHA, err = commitSHA(ctx, w.Dir, landing.HeadSHA); err != nil {
				return nil, err
			}
		}
		if w.HeadSHA == "" {
			return nil, ErrNoWork
		}
	}
	w.CreatedByKontor = w.Branch != "" && runner.CreatedBranch(ctx, w.Dir, w.Branch, t.ID)

	// Once merged, the merge base is the branch itself: only the record still
	// knows what the task changed.
	landed := landing != nil && landing.HeadSHA == w.HeadSHA
	if landed {
		w.Target = landing.Target
		if landing.BaseSHA != "" {
			w.BaseSHA, err = commitSHA(ctx, w.Dir, landing.BaseSHA)
		}
	} else if w.Target, err = targetOf(ctx, t, w, taskBranch); err == nil && w.Target != "" {
		w.BaseSHA, err = nearestBase(ctx, w.Dir, w.HeadSHA, w.Target)
	}
	if err != nil {
		return nil, err
	}

	if w.HasWorktree {
		if err := w.readWorktree(ctx); err != nil {
			return nil, err
		}
		return w, nil
	}
	shown := w.HeadSHA
	if landed && landing.RecoveryRef != "" {
		recovered, err := commitSHA(ctx, w.Dir, landing.RecoveryRef)
		if err != nil {
			return nil, err
		}
		if recovered != "" {
			shown = recovered
		}
	}
	w.Revision, err = git(ctx, w.Dir, "rev-parse", "--verify", shown+"^{tree}")
	if err != nil {
		return nil, err
	}
	return w, nil
}

// OwnBranch returns the name of the branch t was to work on, or "" when it works
// in the project folder. Kontor stores the branch when it makes the worktree.
func OwnBranch(t *ent.Task) string {
	isSet := func(s *string) bool { return s != nil && *s != "" }
	if t.Kind == kindJob || (!isSet(t.SourceBranch) && !isSet(t.WorktreePath) && !hasPullRequest(t)) {
		return ""
	}
	return worktree.CreateBranch(t.SourceBranch, t.Slug)
}

// folder returns the task's worktree if it is there, else the project folder.
func folder(ctx context.Context, t *ent.Task) (dir string, isWorktree bool) {
	if t.WorktreePath != nil && isCheckout(*t.WorktreePath) && worktree.IsGitWorkTree(ctx, *t.WorktreePath) {
		return *t.WorktreePath, true
	}
	return t.Cwd, false
}

// Dir returns the folder git runs in for t, or ErrNoWork outside a repository.
func Dir(ctx context.Context, t *ent.Task) (string, error) {
	dir, _ := folder(ctx, t)
	if !worktree.IsGitWorkTree(ctx, dir) {
		return "", ErrNoWork
	}
	return dir, nil
}

func (w *Work) readWorktree(ctx context.Context) error {
	// shortcut: edits to files marked skip-worktree or assume-unchanged are not shown,
	// list them here too when the refusal at the write is not enough.
	dirty, err := changedPaths(ctx, w.Dir, "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return err
	}
	w.DirtyCount = len(dirty)
	w.Dirty = dirty[:min(len(dirty), maxDirtyPaths)]

	w.Revision, err = checkpoint.WorkTree(ctx, w.Dir, []string{installedDir})
	if err != nil {
		nested, nestedErr := nestedRepos(ctx, w.Dir)
		unborn := slices.ContainsFunc(nested, func(path string) bool {
			sha, err := commitSHA(ctx, filepath.Join(w.Dir, path), "HEAD")
			return err == nil && sha == ""
		})
		if nestedErr != nil || !unborn {
			return err
		}
		w.Revision = ""
	}
	return nil
}

// targetOf names the branch the work should go into: the task's target, else the
// branch it was forked from, else origin's default branch. Never the branch itself.
// Only the task's target may name a branch that does not exist: it is the user's
// choice, while the record of a fork outlives the branch.
func targetOf(ctx context.Context, t *ent.Task, w *Work, taskBranch string) (string, error) {
	isTarget := func(c string) bool { return c != "" && c != w.Branch && c != taskBranch }
	if t.TargetBranch != nil && isTarget(*t.TargetBranch) {
		return *t.TargetBranch, nil
	}
	var candidates []string
	if w.Branch != "" {
		candidates = append(candidates, runner.ForkBranch(ctx, w.Dir, w.Branch))
	}
	candidates = append(candidates, runner.ForkBranch(ctx, w.Dir, taskBranch))
	// Not every clone has origin/HEAD; without it the default stays unknown.
	if ref, err := git(ctx, w.Dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		candidates = append(candidates, strings.TrimPrefix(ref, "refs/remotes/origin/"))
	}
	for _, c := range candidates {
		if !isTarget(c) {
			continue
		}
		if exists, err := branchExists(ctx, w.Dir, c); err != nil || exists {
			return c, err
		}
	}
	return "", nil
}

// branchExists reports whether there is a local branch of that name or one on origin.
func branchExists(ctx context.Context, dir, branch string) (bool, error) {
	for _, ref := range targetRefs(branch) {
		if sha, err := commitSHA(ctx, dir, ref); err != nil || sha != "" {
			return err == nil, err
		}
	}
	return false, nil
}

func targetRefs(branch string) []string {
	return []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch}
}

// NoBaseReason says why there is no commit to compare the work with, although
// the target is known. It is "" when there is one.
func (w *Work) NoBaseReason(ctx context.Context) (string, error) {
	if w.Target == "" || w.BaseSHA != "" {
		return "", nil
	}
	exists, err := branchExists(ctx, w.Dir, w.Target)
	switch {
	case err != nil:
		return "", err
	case !exists:
		return fmt.Sprintf("The target branch %s does not exist.", w.Target), nil
	case w.Branch == "":
		return fmt.Sprintf("The worktree and %s have no common history.", w.Target), nil
	default:
		return fmt.Sprintf("%s and %s have no common history.", w.Branch, w.Target), nil
	}
}

// nearestBase returns the merge base of head with the local or the origin ref of
// target, whichever leaves fewer commits, or "" when neither shares history.
func nearestBase(ctx context.Context, dir, head, target string) (string, error) {
	base, fewest := "", 0
	for _, ref := range targetRefs(target) {
		sha, err := commitSHA(ctx, dir, ref)
		if err != nil {
			return "", err
		}
		if sha == "" {
			continue
		}
		candidate, err := lookup(ctx, dir, "merge-base", head, sha)
		if err != nil {
			return "", err
		}
		if candidate == "" {
			continue
		}
		out, err := git(ctx, dir, "rev-list", "--count", candidate+".."+head)
		if err != nil {
			return "", err
		}
		count, err := strconv.Atoi(out)
		if err != nil {
			return "", fmt.Errorf("git rev-list --count: %w", err)
		}
		if base == "" || count < fewest {
			base, fewest = candidate, count
		}
	}
	return base, nil
}

// nestedRepos lists the folders in dir that are git repositories of their own.
// Git stores only a pointer to them, so their files are lost with the worktree.
func nestedRepos(ctx context.Context, dir string) ([]string, error) {
	untracked, err := git(ctx, dir, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	var nested []string
	for path := range strings.SplitSeq(untracked, "\x00") {
		// Files are listed one by one; only a repository shows up as a folder.
		if folder, ok := strings.CutSuffix(path, "/"); ok {
			nested = append(nested, folder)
		}
	}
	tracked, err := git(ctx, dir, "ls-files", "-z", "--stage")
	if err != nil {
		return nil, err
	}
	for entry := range strings.SplitSeq(tracked, "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		if strings.HasPrefix(meta, "160000 ") && isCheckout(filepath.Join(dir, path)) {
			nested = append(nested, path)
		}
	}
	return nested, nil
}

// undeclaredPointers lists the pointers to other repositories that the task's
// commits add or move and that .gitmodules does not name: nobody else can tell
// where their commits come from. Without a base, all of them count as the task's.
func undeclaredPointers(ctx context.Context, w *Work) ([]string, error) {
	pointers, err := pointersIn(ctx, w.Dir, w.HeadSHA)
	if err != nil || len(pointers) == 0 {
		return nil, err
	}
	if w.BaseSHA != "" {
		before, err := pointersIn(ctx, w.Dir, w.BaseSHA)
		if err != nil {
			return nil, err
		}
		maps.DeleteFunc(pointers, func(path, sha string) bool { return before[path] == sha })
	}
	declared := ""
	modules, err := lookup(ctx, w.Dir, "rev-parse", "--verify", "--quiet", w.HeadSHA+":.gitmodules")
	if err == nil && modules != "" {
		declared, err = lookup(ctx, w.Dir, "config", "--blob", modules, "-z", "--get-regexp", `^submodule\..*\.path$`)
	}
	if err != nil {
		return nil, err
	}
	for entry := range strings.SplitSeq(declared, "\x00") {
		_, path, _ := strings.Cut(entry, "\n")
		delete(pointers, path)
	}
	return slices.Sorted(maps.Keys(pointers)), nil
}

// pointersIn returns the commit each pointer to another repository has in rev, by path.
func pointersIn(ctx context.Context, dir, rev string) (map[string]string, error) {
	out, err := git(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", rev)
	if err != nil {
		return nil, err
	}
	pointers := map[string]string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		if sha, ok := strings.CutPrefix(meta, "160000 commit "); ok {
			pointers[path] = sha
		}
	}
	return pointers, nil
}

// changedPaths lists what git status reports in dir, except untracked files under
// installedDir. A failing status is an
// error: read as "clean", it would let work be thrown away.
func changedPaths(ctx context.Context, dir string, flags ...string) ([]string, error) {
	// --no-optional-locks keeps status from refreshing the real index.
	args := append([]string{"--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames"}, flags...)
	out, err := git(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	paths := []string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		if len(entry) <= 3 {
			continue
		}
		state, path := entry[:2], entry[3:]
		if state == "??" && strings.Contains("/"+path, "/"+installedDir+"/") {
			continue
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// isCheckout reports whether dir is the root of a repository or worktree. A
// folder without .git would make git answer for whatever repository surrounds it.
func isCheckout(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// currentBranch returns the branch checked out in dir, or "" when detached.
func currentBranch(ctx context.Context, dir string) (string, error) {
	ref, err := lookup(ctx, dir, "symbolic-ref", "--quiet", "HEAD")
	return strings.TrimPrefix(ref, "refs/heads/"), err
}

// commitSHA resolves rev to a commit, or to "" when there is none.
func commitSHA(ctx context.Context, dir, rev string) (string, error) {
	return lookup(ctx, dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
}

// lookup runs a git command that exits with 1 when it finds nothing.
func lookup(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := git(ctx, dir, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return out, err
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := runner.Output(ctx, dir, args...)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)), err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSuffix(out, "\n"), nil
}
