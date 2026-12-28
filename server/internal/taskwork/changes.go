package taskwork

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	maxCommits    = 100
	maxFiles      = 2000
	maxPatchBytes = 512 << 10
	patchTimeout  = 15 * time.Second
)

// Commit is one commit of a task.
type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

// ChangedFile is one file that differs between the base and the state shown.
type ChangedFile struct {
	Path      string  `json:"path"`
	OldPath   *string `json:"oldPath"`
	Status    string  `json:"status"` // added | modified | deleted | renamed
	Additions int     `json:"additions"`
	Deletions int     `json:"deletions"`
	Binary    bool    `json:"binary"`
}

// Commits lists the task's commits, newest first, at most 100. Without a known
// base there is no telling which ones are the task's.
func (w *Work) Commits(ctx context.Context) ([]Commit, error) {
	commits := []Commit{}
	if w.BaseSHA == "" {
		return commits, nil
	}
	out, err := git(ctx, w.Dir, "log", "--no-show-signature", "--no-color", "--max-count="+strconv.Itoa(maxCommits), "--format=%H%x09%s", w.BaseSHA+".."+w.HeadSHA)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(out) {
		sha, subject, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		commits = append(commits, Commit{SHA: sha, Subject: subject})
	}
	return commits, nil
}

// Files lists what changed between the base and the state shown, at most 2000
// files. Without a known base that is what is not committed yet.
func (w *Work) Files(ctx context.Context) (files []ChangedFile, truncated bool, err error) {
	base := w.BaseSHA
	if base == "" {
		base = w.HeadSHA
	}
	out, err := git(ctx, w.Dir, append(diffTree(), "-z", "--raw", "--numstat", base, w.Revision)...)
	if err != nil {
		return nil, false, err
	}
	files, err = parseFiles(out)
	if err != nil {
		return nil, false, err
	}
	if len(files) > maxFiles {
		return files[:maxFiles], true, nil
	}
	return files, false, nil
}

// diffTree is the command both the list and the patches come from. Being
// plumbing, it takes no notice of the user's diff settings, and the flags keep
// it from running programs configured for diffs and from leaving out submodules
// that .gitmodules says to ignore.
func diffTree() []string {
	return []string{"--literal-pathspecs", "-c", "core.quotePath=false", "diff-tree", "-r", "-M", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none"}
}

// parseFiles reads `diff-tree -z --raw --numstat`: first one raw entry per file
// (":modes and IDs status", path, and for a rename the new path), then one line
// count per file in the same order.
func parseFiles(out string) ([]ChangedFile, error) {
	files := []ChangedFile{}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if out == "" {
		return files, nil
	}
	next := func() string {
		if len(fields) == 0 {
			return ""
		}
		field := fields[0]
		fields = fields[1:]
		return field
	}
	for len(fields) > 0 && strings.HasPrefix(fields[0], ":") {
		raw := next()
		file := ChangedFile{Path: next(), Status: "modified"}
		switch raw[strings.LastIndexByte(raw, ' ')+1:][:1] {
		case "A":
			file.Status = "added"
		case "D":
			file.Status = "deleted"
		case "R":
			old := file.Path
			file.Status, file.OldPath, file.Path = "renamed", &old, next()
		}
		files = append(files, file)
	}
	for i := range files {
		count := strings.SplitN(next(), "\t", 3)
		if len(count) != 3 {
			return nil, errors.New("git diff-tree: unexpected output")
		}
		if count[2] == "" { // a rename: both paths follow
			next()
			next()
		}
		if count[0] == "-" {
			files[i].Binary = true
			continue
		}
		var addErr, delErr error
		files[i].Additions, addErr = strconv.Atoi(count[0])
		files[i].Deletions, delErr = strconv.Atoi(count[1])
		if err := errors.Join(addErr, delErr); err != nil {
			return nil, fmt.Errorf("git diff-tree: %w", err)
		}
	}
	return files, nil
}

// IsObjectID reports whether s is a full git object ID, the only form of a
// revision taken from a request.
func IsObjectID(s string) bool { return shaRE.MatchString(s) }

// Patch returns the unified diff of one file between two object IDs, or
// tooLarge when it is over 512 KB. oldPath is set for a renamed file. IDs that
// are not in the repository give an empty patch.
func Patch(ctx context.Context, dir, base, rev, path, oldPath string) (patch string, tooLarge bool, err error) {
	for _, id := range []string{base, rev} {
		if !IsObjectID(id) {
			return "", false, fmt.Errorf("%q is not an object ID", id)
		}
		tree, err := lookup(ctx, dir, "rev-parse", "--verify", "--quiet", id+"^{tree}")
		if err != nil || tree == "" {
			return "", false, err
		}
	}
	// Paths are given from the root, and a project folder may lie below it.
	root, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false, err
	}
	args := append(diffTree(), "-p", base, rev, "--", path)
	if oldPath != "" {
		args = append(args, oldPath)
	}

	ctx, cancel := context.WithTimeout(ctx, patchTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- IDs are checked above, paths follow "--" and are taken literally
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", false, fmt.Errorf("git diff-tree: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", false, fmt.Errorf("git diff-tree: %w", err)
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, maxPatchBytes+1))
	if len(out) > maxPatchBytes {
		cancel()
		_ = cmd.Wait() // killed on purpose
		return "", true, nil
	}
	if err := errors.Join(readErr, cmd.Wait(), ctx.Err()); err != nil {
		return "", false, fmt.Errorf("git diff-tree: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	return string(out), false, nil
}
