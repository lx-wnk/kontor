package projects

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// suggestionView is a folder with past Claude Code sessions that belongs to no project yet.
type suggestionView struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Sessions int    `json:"sessions"`
	LastUsed string `json:"lastUsed"`
}

// Suggestions lists the folders of past sessions that are in no project, last used first.
// GET /api/projects/suggestions
func (h *Handler) Suggestions(w http.ResponseWriter, r *http.Request) error {
	rows, err := h.folders.ListAll(r.Context())
	if err != nil {
		return err
	}
	out := suggest(r.Context(), parser.SessionFiles(), services.NewProjectFolderIndex(rows))
	if err := r.Context().Err(); err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, out)
	return nil
}

// suggest groups files (newest first) by repository, or by folder outside of one.
func suggest(ctx context.Context, files []parser.SessionFile, taken services.ProjectFolderIndex) []suggestionView {
	home, _ := os.UserHomeDir()
	policy := services.NewSpawnPolicy(nil)
	folderOf := make(map[string]string) // session cwd → folder to suggest, "" for none
	byFolder := make(map[string]*suggestionView)
	order := []*suggestionView{}
	cwds := sessionFolders(ctx, files)
	for i, f := range files {
		cwd := cwds[i]
		if !filepath.IsAbs(cwd) {
			continue
		}
		folder, known := folderOf[cwd]
		if !known {
			folder = projectFolder(ctx, filepath.Clean(cwd), home, policy, taken)
			folderOf[cwd] = folder
		}
		if folder == "" {
			continue
		}
		s := byFolder[folder]
		if s == nil {
			s = &suggestionView{Path: folder, Name: filepath.Base(folder), LastUsed: f.ModTime.UTC().Format(time.RFC3339)}
			byFolder[folder] = s
			order = append(order, s)
		}
		s.Sessions++
	}
	out := make([]suggestionView, len(order))
	for i, s := range order {
		out[i] = *s
	}
	return out
}

// sessionFolders reads the folder of each session, several at a time: thousands of files on a cold disk take seconds.
func sessionFolders(ctx context.Context, files []parser.SessionFile) []string {
	cwds := make([]string, len(files))
	var g errgroup.Group
	g.SetLimit(8)
	for i, f := range files {
		if ctx.Err() != nil {
			break
		}
		g.Go(func() error {
			cwds[i] = parser.SessionCWD(f.Path)
			return nil
		})
	}
	_ = g.Wait()
	return cwds
}

// projectFolder returns the folder a session in cwd would be a project of; "" when
// it is gone, already in a project, or no place for one.
func projectFolder(ctx context.Context, cwd, home string, policy services.SpawnPolicy, taken services.ProjectFolderIndex) string {
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return ""
	}
	folder := cwd
	// A home directory kept in git (dotfiles) is not the project of everything in it.
	if root, ok := services.RepoRoot(cwd); ok && !sameDir(root, home) {
		folder = root
	}
	for _, p := range []string{cwd, folder} {
		if _, _, ok := taken.Match(p); ok {
			return ""
		}
	}
	if folder == "/" || sameDir(folder, home) || policy.Allow(ctx, folder) != nil {
		return ""
	}
	// Kontor's own session runs in the cache directory.
	if cache, err := os.UserCacheDir(); err == nil && strings.HasPrefix(folder, cache+string(filepath.Separator)) {
		return ""
	}
	return folder
}

func sameDir(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ai, bi)
}
