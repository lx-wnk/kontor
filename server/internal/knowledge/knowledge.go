// Package knowledge reads the documents a project keeps beside its code: agent context,
// docs, outputs. Every read goes to the disk or to git, nothing is copied or indexed, so
// what it returns is always the state of the branch or worktree that was asked for.
package knowledge

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/validation"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// PathsOf returns the paths p names as its documents, nil to have them discovered.
func PathsOf(p *ent.Project) []string {
	if p != nil && p.KnowledgePaths != nil {
		if paths := validation.KnowledgePaths(*p.KnowledgePaths); paths != nil {
			return paths
		}
	}
	return nil
}

const (
	maxStates = 300
	maxFiles  = 5000
	// maxEntries bounds the walk through a folder that turns out to be huge, such as a home directory.
	maxEntries  = 200_000
	maxFileSize = 1 << 20
	// shortcut: a search reads every document again; keep an index per state once projects exceed this.
	maxSearchBytes = 64 << 20
	// MaxHits bounds the result of one search.
	MaxHits = 100
)

// textExtensions are the files worth reading as text. A list of what is allowed, so that
// .env, keys and databases inside a knowledge folder stay unread.
var textExtensions = []string{
	".md", ".mdx", ".markdown", ".txt", ".rst", ".adoc", ".org", ".mmd",
	".json", ".yaml", ".yml", ".toml", ".csv", ".tsv", ".html", ".htm", ".xml",
}

// Without paths of its own a project's documents are discovered: prose wherever it lies,
// any other text only in a folder whose name says that it holds documents, because
// elsewhere a .json or .yaml is code or configuration.
var (
	proseExtensions = []string{".md", ".mdx", ".markdown", ".rst", ".adoc", ".org", ".mmd"}
	documentDirs    = []string{
		".agent-context", "adr", "adrs", "decisions", "doc", "docs", "documentation", "knowledge", "memory",
		"notes", "output", "outputs", "reports", "research", "specs", "wiki",
	}
	// foreignDirs hold what others wrote or a tool built.
	foreignDirs = []string{
		".cache", ".git", ".gradle", ".next", ".nuxt", ".terraform", ".tox", ".venv", "__pycache__", "bower_components",
		"build", "carthage", "coverage", "deriveddata", "dist", "node_modules", "pods", "site-packages", "target",
		"third_party", "vendor", "venv",
	}
)

func isForeignDir(name string) bool { return slices.Contains(foreignDirs, strings.ToLower(name)) }

func discovered(name string) bool {
	dirs := strings.Split(strings.ToLower(path.Dir(name)), "/")
	if slices.ContainsFunc(dirs, isForeignDir) {
		return false
	}
	return slices.Contains(proseExtensions, strings.ToLower(path.Ext(name))) ||
		slices.ContainsFunc(dirs, func(d string) bool { return slices.Contains(documentDirs, d) })
}

var (
	// ErrNoState is returned for a branch or worktree that does not exist (any more).
	ErrNoState = errors.New("this branch or worktree does not exist any more")
	// ErrNoFile is returned for a path that is not among the documents of the state.
	ErrNoFile = errors.New("this document does not exist on this branch")
	// ErrTooLarge is returned for a document over maxFileSize.
	ErrTooLarge = errors.New("this document is larger than 1 MB")
	// ErrNoFolder is returned when the project folder is missing on this machine.
	ErrNoFolder = errors.New("the project folder cannot be read")
)

var runner = worktree.NewRunner()

// State is one version of a project folder. Mirrors KnowledgeState in
// src/features/knowhow/projectDocs.ts; keep the two in step by hand.
type State struct {
	// ID names the state in a request; "" is the project folder as it is on disk.
	ID     string `json:"id"`
	Branch string `json:"branch"`
	// Path is the folder on disk, empty for a branch that is checked out nowhere.
	Path string `json:"path,omitempty"`
	// Remote marks a branch as the last fetch saw it.
	Remote bool `json:"remote,omitempty"`

	sha string
}

// File is one document. Mirrors KnowledgeFile in src/features/knowhow/projectDocs.ts.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Version changes whenever the content does.
	Version string `json:"version"`
	// ModifiedMs is 0 for a file read from git, which knows no such time.
	ModifiedMs int64 `json:"modifiedMs,omitempty"`
	// Untracked marks a file git does not hold: it is the same on every branch.
	Untracked bool `json:"untracked,omitempty"`

	// dir is where to read it from, empty for a git object, whose ID is Version.
	dir string
}

// Hit is one document a search found.
type Hit struct {
	Path      string `json:"path"`
	Snippet   string `json:"snippet"`
	Untracked bool   `json:"untracked,omitempty"`
}

// View is a project folder in one state.
type View struct {
	State     State
	Files     []File
	Truncated bool
	folder    string
}

// States lists the versions of folder: itself, its other worktrees, then the branches
// that are not checked out, newest first. Outside git there is only the folder itself.
func States(ctx context.Context, folder string) ([]State, error) {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%w: %s", ErrNoFolder, folder)
	}
	top, err := runner.Output(ctx, folder, "rev-parse", "--show-toplevel")
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return []State{{Path: folder}}, nil
	}
	prefix, err := runner.Output(ctx, folder, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, fmt.Errorf("git rev-parse: %w", err)
	}
	top, prefix = strings.TrimSuffix(top, "\n"), strings.TrimSuffix(prefix, "\n")

	list, err := runner.Output(ctx, folder, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}
	own := State{Path: folder}
	var states []State
	checkedOut := map[string]bool{}
	for block := range strings.SplitSeq(list, "\n\n") {
		var root, branch string
		for line := range strings.Lines(block) {
			line = strings.TrimSuffix(line, "\n")
			if v, ok := strings.CutPrefix(line, "worktree "); ok {
				root = v
			} else if v, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				branch = v
			}
		}
		if root == top {
			own.Branch = branch
			checkedOut[branch] = true
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(prefix))
		if info, err := os.Stat(dir); root == "" || err != nil || !info.IsDir() {
			continue // bare, or removed without git knowing
		}
		checkedOut[branch] = true
		states = append(states, State{ID: "worktree:" + root, Branch: branch, Path: dir})
	}

	refs, err := runner.Output(ctx, folder, "for-each-ref", "--sort=-committerdate",
		"--format=%(objectname) %(symref) %(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, fmt.Errorf("git for-each-ref: %w", err)
	}
	var branches []State
	local := map[string]string{} // branch → commit
	for line := range strings.Lines(refs) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), " ", 3)
		if len(f) != 3 || f[1] != "" { // a symref such as origin/HEAD names another branch
			continue
		}
		if name, ok := strings.CutPrefix(f[2], "refs/heads/"); ok {
			local[name] = f[0]
			if !checkedOut[name] {
				branches = append(branches, State{ID: f[2], Branch: name, sha: f[0]})
			}
		} else {
			branches = append(branches, State{ID: f[2], Branch: strings.TrimPrefix(f[2], "refs/remotes/"), Remote: true, sha: f[0]})
		}
	}
	// A remote branch that says the same as the local one is listed once.
	branches = slices.DeleteFunc(branches, func(s State) bool {
		_, name, _ := strings.Cut(s.Branch, "/")
		return s.Remote && local[name] == s.sha
	})
	states = append(append([]State{own}, states...), branches...)
	return states[:min(len(states), maxStates)], nil
}

// Find returns the state a branch name stands for: where it is checked out, else the
// local branch, else the remote one.
func Find(states []State, branch string) (State, bool) {
	for _, match := range []func(State) bool{
		func(s State) bool { return !s.Remote && s.Branch == branch },
		func(s State) bool { return s.Remote && s.Branch == branch },
		func(s State) bool {
			return s.Remote && strings.HasSuffix(s.Branch, "/"+branch) && strings.Count(s.Branch, "/") == strings.Count(branch, "/")+1
		},
	} {
		if i := slices.IndexFunc(states, match); branch != "" && i >= 0 {
			return states[i], true
		}
	}
	return State{}, false
}

// ByID returns the state with this ID. Only a listed state is ever read, so an ID from
// outside reaches neither git nor the file system.
func ByID(states []State, id string) (State, error) {
	i := slices.IndexFunc(states, func(s State) bool { return s.ID == id })
	if i < 0 {
		return State{}, ErrNoState
	}
	return states[i], nil
}

// Open lists the documents under paths, or the ones it discovers when paths is nil, in one
// state of folder. Files of the project
// folder that git does not hold, such as an ignored outputs folder, are part of every
// state: no branch has a version of its own.
func Open(ctx context.Context, folder string, paths []string, state State) (*View, error) {
	tracked, inGit, err := trackedFiles(ctx, folder)
	if err != nil {
		return nil, err
	}
	onDisk, truncated, err := listDisk(ctx, folder, paths)
	if err != nil {
		return nil, err
	}
	for i := range onDisk {
		onDisk[i].Untracked = inGit && !tracked[onDisk[i].Path]
	}

	v := &View{State: state, folder: folder}
	switch {
	case state.ID == "":
		v.Files = onDisk
	case state.Path != "":
		var more bool
		if v.Files, more, err = listDisk(ctx, state.Path, paths); err != nil {
			return nil, err
		}
		truncated = truncated || more
		if tracked, _, err = trackedFiles(ctx, state.Path); err != nil {
			return nil, err
		}
		for i := range v.Files {
			v.Files[i].Untracked = !tracked[v.Files[i].Path]
		}
	default:
		if v.Files, err = listGit(ctx, folder, paths, state.sha); err != nil {
			return nil, err
		}
	}
	if state.ID != "" {
		have := make(map[string]bool, len(v.Files))
		for _, f := range v.Files {
			have[f.Path] = true
		}
		for _, f := range onDisk {
			if f.Untracked && !have[f.Path] {
				v.Files = append(v.Files, f)
			}
		}
	}
	slices.SortFunc(v.Files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	if v.Files == nil {
		v.Files = []File{}
	}
	v.Truncated = truncated || len(v.Files) > maxFiles
	v.Files = v.Files[:min(len(v.Files), maxFiles)]
	return v, nil
}

// Read returns the text of one document of the view.
func (v *View) Read(ctx context.Context, name string) (File, string, error) {
	i := slices.IndexFunc(v.Files, func(f File) bool { return f.Path == name })
	if i < 0 {
		return File{}, "", ErrNoFile
	}
	f := v.Files[i]
	if f.Size > maxFileSize {
		return f, "", ErrTooLarge
	}
	var body string
	found := false
	err := v.each(ctx, []File{f}, func(_ File, text string) bool {
		body, found = text, true
		return true
	})
	if err == nil && !found {
		err = ErrNoFile
	}
	return f, body, err
}

// Search finds the documents that hold every word of query in their path or text. The
// ones that hold it as a phrase come first, then those that have it in the path.
func (v *View) Search(ctx context.Context, query string) (hits []Hit, truncated bool, err error) {
	words := strings.Fields(query)
	if len(words) == 0 {
		return []Hit{}, false, nil
	}
	phrase := parser.NewTextSearch(strings.Join(words, " "))
	searches := make([]*parser.TextSearch, len(words))
	for i, w := range words {
		searches[i] = parser.NewTextSearch(w)
	}

	var files []File
	var total int64
	for _, f := range v.Files {
		if f.Size > maxFileSize || total+f.Size > maxSearchBytes {
			truncated = true
			continue
		}
		total += f.Size
		files = append(files, f)
	}

	type ranked struct {
		Hit
		rank int
	}
	var found []ranked
	err = v.each(ctx, files, func(f File, text string) bool {
		inPath := true
		var first *parser.Snippet
		for _, s := range searches {
			hit := s.In(text)
			if s.In(f.Path) == nil {
				inPath = false
				if hit == nil {
					return true
				}
			}
			if first == nil {
				first = hit
			}
		}
		r := ranked{Hit: Hit{Path: f.Path, Untracked: f.Untracked}, rank: 2}
		if inPath {
			r.rank = 1
		}
		if p := phrase.In(text); p != nil {
			first, r.rank = p, 0
		}
		if first != nil {
			r.Snippet = strings.TrimSpace(first.Before + first.Match + first.After)
		}
		found = append(found, r)
		return true
	})
	if err != nil {
		return nil, false, err
	}
	slices.SortStableFunc(found, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.Path, b.Path))
	})
	truncated = truncated || len(found) > MaxHits
	hits = make([]Hit, 0, min(len(found), MaxHits))
	for _, r := range found[:min(len(found), MaxHits)] {
		hits = append(hits, r.Hit)
	}
	return hits, truncated, nil
}

// each calls fn with the text of every file until fn returns false. A file that is gone
// by now is left out.
func (v *View) each(ctx context.Context, files []File, fn func(File, string) bool) error {
	roots := map[string]*os.Root{}
	defer func() {
		for _, r := range roots {
			_ = r.Close()
		}
	}()
	var objects []File
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.dir == "" {
			objects = append(objects, f)
			continue
		}
		root := roots[f.dir]
		if root == nil {
			var err error
			if root, err = os.OpenRoot(f.dir); err != nil {
				return fmt.Errorf("%w: %w", ErrNoFolder, err)
			}
			roots[f.dir] = root
		}
		text, err := readFile(root, f.Path)
		if err != nil {
			continue
		}
		if !fn(f, text) {
			return nil
		}
	}
	return v.eachObject(ctx, objects, fn)
}

// readFile reads a regular file below root; os.Root refuses a path that leaves it.
func readFile(root *os.Root, name string) (string, error) {
	// The listing skipped links and pipes; a file swapped for one since then must not block.
	if info, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() {
		return "", ErrNoFile
	}
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileSize))
	return strings.ToValidUTF8(string(b), "\uFFFD"), err
}

func (v *View) eachObject(ctx context.Context, files []File, fn func(File, string) bool) error {
	if len(files) == 0 {
		return nil
	}
	var ids strings.Builder
	for _, f := range files {
		ids.WriteString(f.Version + "\n")
	}
	out, err := runner.OutputWith(ctx, v.folder, strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	r := bufio.NewReader(strings.NewReader(out))
	for _, f := range files {
		header, err := r.ReadString('\n') // "<id> blob <size>", or "<id> missing"
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		body := make([]byte, size+1) // and the newline git puts after it
		if _, err := io.ReadFull(r, body); err != nil {
			return fmt.Errorf("git cat-file: %w", err)
		}
		if !fn(f, strings.ToValidUTF8(string(body[:size]), "\uFFFD")) {
			return nil
		}
	}
	return nil
}

// trackedFiles lists what git holds below dir; inGit is false outside a repository.
func trackedFiles(ctx context.Context, dir string) (tracked map[string]bool, inGit bool, err error) {
	out, err := runner.Output(ctx, dir, "ls-files", "-z")
	if err != nil {
		return nil, false, ctx.Err()
	}
	tracked = map[string]bool{}
	for name := range strings.SplitSeq(out, "\x00") {
		tracked[name] = true
	}
	return tracked, true, nil
}

func isText(name string) bool {
	return slices.Contains(textExtensions, strings.ToLower(path.Ext(name)))
}

// covers reports whether name is one of paths or lies in one of them.
func covers(paths []string, name string) bool {
	if paths == nil {
		return discovered(name)
	}
	for p := name; p != "."; p = path.Dir(p) {
		if slices.ContainsFunc(paths, func(pattern string) bool {
			ok, _ := path.Match(pattern, p)
			return ok
		}) {
			return true
		}
	}
	return false
}

func listGit(ctx context.Context, folder string, paths []string, sha string) ([]File, error) {
	out, err := runner.Output(ctx, folder, "ls-tree", "-r", "-l", "-z", sha)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}
	var files []File
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, name, ok := strings.Cut(entry, "\t") // "<mode> <type> <id> <size>\t<path>"
		f := strings.Fields(meta)
		if !ok || len(f) != 4 || !strings.HasPrefix(f[0], "100") || !isText(name) || !covers(paths, name) {
			continue // links and submodules have another mode
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		files = append(files, File{Path: name, Size: size, Version: f[2]})
	}
	return files, nil
}

// listDisk walks paths below dir. It follows no link, so nothing outside dir is listed.
func listDisk(ctx context.Context, dir string, paths []string) (files []File, truncated bool, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", ErrNoFolder, err)
	}
	defer root.Close()
	fsys := root.FS()
	seen := map[string]bool{}
	entries := 0
	patterns := paths
	if paths == nil {
		patterns = []string{"."}
	}
	for _, pattern := range patterns {
		starts, err := fs.Glob(fsys, pattern)
		if err != nil {
			return nil, false, err
		}
		for _, start := range starts {
			if throughLink(root, start) {
				continue
			}
			err := fs.WalkDir(fsys, start, func(name string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil {
					return nil // unreadable: the rest still counts
				}
				if entries++; entries > maxEntries {
					truncated = true
					return fs.SkipAll
				}
				if d.IsDir() {
					if d.Name() == ".git" || d.Name() == "node_modules" || paths == nil && name != "." && (isForeignDir(d.Name()) || isRepository(root, name)) {
						return fs.SkipDir
					}
					return nil
				}
				if seen[name] || !d.Type().IsRegular() || !isText(name) || paths == nil && !discovered(name) {
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return nil
				}
				if len(files) == maxFiles {
					truncated = true
					return fs.SkipAll
				}
				seen[name] = true
				files = append(files, File{
					Path: name, Size: info.Size(), ModifiedMs: info.ModTime().UnixMilli(),
					Version: fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size()), dir: dir,
				})
				return nil
			})
			if err != nil {
				return nil, false, err
			}
		}
	}
	return files, truncated, nil
}

// isRepository reports whether dir is a repository or worktree of its own, whose documents
// are not those of the folder around it.
func isRepository(root *os.Root, dir string) bool {
	_, err := root.Lstat(path.Join(dir, ".git"))
	return err == nil
}

// throughLink reports whether any part of name is a symbolic link. WalkDir follows one
// at its start, and a link inside the folder could name a file git would not show there.
func throughLink(root *os.Root, name string) bool {
	for p := name; p != "."; p = path.Dir(p) {
		if info, err := root.Lstat(p); err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}
