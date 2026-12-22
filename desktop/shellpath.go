package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// pathMarker brackets PATH in the login shell's output, so whatever its rc files print is ignored.
const pathMarker = "__KONTOR_LOGIN_PATH__"

// pathCommand is constant: no user input reaches the shell.
const pathCommand = `printf '` + pathMarker + `%s` + pathMarker + `' "$PATH"`

// loginShellTimeout bounds the login shell; a slow rc file must not hold up startup.
const loginShellTimeout = 5 * time.Second

// importLoginShellPath gives this process, and every child the server starts,
// the PATH the user's login shell has. An app opened from Finder inherits
// launchd's minimal PATH, so claude, gh, npx and friends would not be found.
// It never fails: without the shell's PATH it appends the well-known bin dirs.
func importLoginShellPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	home, _ := os.UserHomeDir()
	_ = os.Setenv("PATH", resolvePath(shell, os.Getenv("PATH"), home, loginShellTimeout))
}

// resolvePath is the shell's PATH followed by current, or current plus the
// existing fallback dirs when the shell gives none.
func resolvePath(shell, current, home string, timeout time.Duration) string {
	shellPath, err := loginShellPath(shell, timeout)
	if err == nil {
		return mergePath(shellPath, current)
	}
	var fallback []string
	for _, dir := range fallbackDirs(home) {
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			fallback = append(fallback, dir)
		}
	}
	slog.Info("login shell PATH unavailable, adding the well-known bin dirs", "shell", shell, "err", err, "added", fallback)
	return mergePath(current, strings.Join(fallback, string(os.PathListSeparator)))
}

// fallbackDirs are where claude, Homebrew and npm/bun globals usually live.
func fallbackDirs(home string) []string {
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"))
	}
	return append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
}

// loginShellPath runs shell as an interactive login shell and returns the PATH it printed.
func loginShellPath(shell string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// #nosec G204 -- shell is the user's own $SHELL and the command is constant.
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", pathCommand)
	cmd.Env = append(os.Environ(), "TERM=dumb")
	// A child the rc files left running may hold stdout open; don't wait on it.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output() // stdin is nil, so the shell reads /dev/null
	if err != nil {
		return "", err
	}
	return parseMarkedPath(string(out))
}

// parseMarkedPath returns the text between the first two markers.
func parseMarkedPath(out string) (string, error) {
	_, rest, ok := strings.Cut(out, pathMarker)
	if !ok {
		return "", errors.New("no PATH marker in the login shell's output")
	}
	path, _, ok := strings.Cut(rest, pathMarker)
	if !ok || path == "" {
		return "", errors.New("no PATH between the markers in the login shell's output")
	}
	return path, nil
}

// mergePath joins the lists in order, dropping duplicates, empty and relative entries.
func mergePath(lists ...string) string {
	seen := map[string]bool{}
	var out []string
	for _, list := range lists {
		for _, dir := range filepath.SplitList(list) {
			if !filepath.IsAbs(dir) || seen[dir] {
				continue
			}
			seen[dir] = true
			out = append(out, dir)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}
