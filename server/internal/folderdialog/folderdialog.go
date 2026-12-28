// Package folderdialog lets the user pick folders in the system's own dialog,
// on the computer Kontor runs on.
package folderdialog

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/lx-wnk/kontor/server/internal/platform"
)

// ErrBusy means a dialog is already open.
var ErrBusy = errors.New("a folder dialog is already open")

// ErrUnavailable means this computer has no dialog to show.
var ErrUnavailable = errors.New("this computer has no folder dialog Kontor can open")

var open sync.Mutex

// native is nil unless a desktop app hosts the server.
var native atomic.Pointer[func(ctx context.Context, multiple bool) ([]string, error)]

// UseNative makes Choose ask through the app instead of a command. No folder means the user cancelled.
func UseNative(choose func(ctx context.Context, multiple bool) ([]string, error)) {
	native.Store(&choose)
}

// Available reports whether Choose has a dialog to open.
func Available() bool {
	if native.Load() != nil {
		return true
	}
	name, _ := command(platform.IsLinux, lookPath, os.Getenv, false)
	return name != ""
}

// Choose opens the dialog and waits for the user. No folder means they cancelled.
// The dialog closes when ctx ends.
func Choose(ctx context.Context, multiple bool) ([]string, error) {
	app := native.Load()
	name, args := command(platform.IsLinux, lookPath, os.Getenv, multiple)
	if app == nil && name == "" {
		return nil, ErrUnavailable
	}
	if !open.TryLock() {
		return nil, ErrBusy
	}
	defer open.Unlock()
	if app != nil {
		return (*app)(ctx, multiple)
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- constant commands and arguments
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if cancelled(name, err, stderr.String()) {
			return nil, nil
		}
		return nil, fmt.Errorf("folder dialog: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return folders(string(out)), nil
}

func lookPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// command returns "" when there is nothing to open a dialog with.
func command(linux bool, has func(string) bool, env func(string) string, multiple bool) (string, []string) {
	if !linux {
		if !has("osascript") {
			return "", nil
		}
		// Without activate the dialog opens behind the window the user clicked in.
		return "osascript", []string{
			"-e", "tell me to activate",
			"-e", fmt.Sprintf(`set chosen to choose folder with prompt "Choose folders for Kontor" multiple selections allowed %t`, multiple),
			"-e", `if class of chosen is not list then set chosen to {chosen}`,
			"-e", `set out to ""`,
			"-e", `repeat with f in chosen`,
			"-e", `set out to out & POSIX path of f & linefeed`,
			"-e", `end repeat`,
			"-e", `out`,
		}
	}
	if env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "" {
		return "", nil
	}
	if has("zenity") {
		args := []string{"--file-selection", "--directory", "--title=Choose folders for Kontor"}
		if multiple {
			args = append(args, "--multiple", "--separator=\n")
		}
		return "zenity", args
	}
	if has("kdialog") { // picks one folder at a time
		return "kdialog", []string{"--title", "Choose a folder for Kontor", "--getexistingdirectory"}
	}
	return "", nil
}

// cancelled: osascript names the code of "User canceled.", the Linux dialogs exit with 1.
func cancelled(name string, err error, stderr string) bool {
	if name == "osascript" {
		return strings.Contains(stderr, "(-128)")
	}
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}

func folders(out string) []string {
	var list []string
	for line := range strings.Lines(out) {
		if p := strings.TrimSuffix(line, "\n"); filepath.IsAbs(p) {
			list = append(list, filepath.Clean(p))
		}
	}
	return list
}
