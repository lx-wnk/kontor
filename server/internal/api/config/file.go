package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/lx-wnk/kontor/server/internal/cmdscope"
)

// maxConfigFileBytes caps both the read response and the accepted write payload.
const maxConfigFileBytes = 1 * 1024 * 1024 // 1 MB

var (
	errTooLarge = errors.New("file exceeds 1 MB limit")
	errModified = errors.New("file modified since it was loaded")
)

type fileResponse struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	MTime    int64  `json:"mtime"`
	Editable bool   `json:"editable"`
	Source   string `json:"source"`
}

type filePutRequest struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	BaseMTime int64  `json:"baseMtime"`
}

type filePutResponse struct {
	Path  string `json:"path"`
	MTime int64  `json:"mtime"`
	Size  int64  `json:"size"`
}

// File handles GET /api/config/file?path=&spawnerId=&sessionId=&cwd=.
// It returns the content of an enumerated, editable config file. The scope is
// resolved exactly as the enumeration endpoints, and the requested path is
// authorized only if it is a member of that scope's editable set.
func (h *Handler) File(w http.ResponseWriter, r *http.Request) {
	scope := h.resolve(r)
	reqPath := r.URL.Query().Get("path")
	if reqPath == "" {
		http.Error(w, "missing path", http.StatusBadRequest)
		return
	}

	canon, source, ok := h.resolveEditable(scope, reqPath)
	if !ok {
		http.Error(w, "path is not an editable config file in this scope", http.StatusForbidden)
		return
	}

	data, info, err := readEditable(canon)
	if errors.Is(err, os.ErrNotExist) {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, errTooLarge) {
		http.Error(w, "file exceeds 1 MB limit", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}

	writeJSON(w, fileResponse{
		Path:     canon,
		Content:  string(data),
		MTime:    info.ModTime().Unix(),
		Editable: true,
		Source:   source,
	})
}

// SaveFile handles PUT /api/config/file?spawnerId=&sessionId=&cwd= with a JSON
// body {path, content, baseMtime}. Scope params travel as query string (same as
// the GET) so resolution is identical. The write is authorized only if the path
// is in the re-resolved editable set; it is rejected on concurrent modification
// (409) and oversize content (413), and is applied atomically.
func (h *Handler) SaveFile(w http.ResponseWriter, r *http.Request) {
	var req filePutRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxConfigFileBytes+4096)).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Path == "" {
		http.Error(w, "missing path", http.StatusBadRequest)
		return
	}
	if int64(len(req.Content)) > maxConfigFileBytes {
		http.Error(w, "content exceeds 1 MB limit", http.StatusRequestEntityTooLarge)
		return
	}

	scope := h.resolve(r)
	canon, _, ok := h.resolveEditable(scope, req.Path)
	if !ok {
		http.Error(w, "path is not an editable config file in this scope", http.StatusForbidden)
		return
	}

	newInfo, err := writeEditable(canon, []byte(req.Content), req.BaseMTime)
	switch {
	case errors.Is(err, os.ErrNotExist):
		http.Error(w, "file not found", http.StatusNotFound)
		return
	case errors.Is(err, errModified):
		http.Error(w, "file modified since it was loaded", http.StatusConflict)
		return
	case err != nil:
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, filePutResponse{
		Path:  canon,
		MTime: newInfo.ModTime().Unix(),
		Size:  newInfo.Size(),
	})
}

// resolveEditable canonicalizes reqPath and looks it up in the scope's editable
// allow-list. ok is false for any path that is not an enumerated, editable file
// — including traversal and symlink-escape attempts, which canonicalize to a
// path that is simply not a key in the set.
func (h *Handler) resolveEditable(scope cmdscope.Scope, reqPath string) (canon, source string, ok bool) {
	c, err := canonical(reqPath)
	if err != nil {
		return "", "", false
	}
	source, ok = h.editableFiles(scope)[c]
	return c, source, ok
}

// editableFiles builds the write allow-list for a scope: a map from the
// canonicalized absolute path of every editable skill/command/memory file to
// its source layer ("user" | "project"). Enumeration IS the allow-list.
func (h *Handler) editableFiles(scope cmdscope.Scope) map[string]string {
	out := map[string]string{}
	add := func(path, source string) {
		if path == "" || !cmdscope.IsEditableSource(source) {
			return
		}
		// Every editable file is Markdown. A symlink in a project, which an agent
		// can create, must not turn another file (a key, Kontor's own secrets) into one.
		if c, err := canonical(path); err == nil && filepath.Ext(c) == ".md" {
			out[c] = source
		}
	}
	for _, s := range scope.Skills() {
		add(s.Path, s.Source)
	}
	for _, c := range scope.CommandDetails() {
		add(c.Path, c.Source)
	}
	for _, m := range enumerateMemoryFiles(scope) {
		add(m.Path, m.Scope)
	}
	return out
}

// canonical resolves path to an absolute, symlink-free form. EvalSymlinks
// requires the file to exist, which enforces the v1 rule: only existing files
// may be read or written (no create).
func canonical(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// readEditable reads the file resolveEditable allowed. The path can have been
// swapped since, so the open itself refuses a symlink, and everything else is
// asked of the open file. A folder swapped above it leads at most to another
// Markdown file, which the allow-list permits through a symlink anyway.
func readEditable(canon string) ([]byte, os.FileInfo, error) {
	f, info, err := cmdscope.OpenRegular(canon)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConfigFileBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxConfigFileBytes {
		return nil, nil, errTooLarge
	}
	return data, info, nil
}

// writeEditable replaces the file resolveEditable allowed: a temp file renamed
// over it, so a reader never observes a partial file. It works on the opened
// folder, so the entry it checks is the one it replaces even when the path is
// swapped meanwhile. A baseMTime other than 0 must match the file's.
func writeEditable(canon string, data []byte, baseMTime int64) (os.FileInfo, error) {
	dir, err := os.OpenRoot(filepath.Dir(canon))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name := filepath.Base(canon)
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", canon)
	}
	if baseMTime != 0 && info.ModTime().Unix() != baseMTime {
		return nil, errModified
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}

	tmpName := ".config-edit-" + rand.Text() + ".tmp"
	tmp, err := dir.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Remove(tmpName) }() // no-op once the rename succeeds
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = dir.Rename(tmpName, name)
	}
	if err != nil {
		return nil, err
	}
	return dir.Lstat(name)
}
