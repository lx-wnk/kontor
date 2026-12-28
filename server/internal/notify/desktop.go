package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lx-wnk/kontor/server/internal/platform"
)

const desktopTimeout = 10 * time.Second

// appleScript shows its two arguments. The text never becomes part of the script.
var appleScript = []string{
	"-e", "on run argv",
	"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
	"-e", "end run",
}

// desktopCommand builds the command that shows title and body. Agents choose
// parts of body, so it is only ever an argument, after a point where no option
// is parsed any more: "--" for notify-send, the title for osascript.
func desktopCommand(linux bool, title, body string) (string, []string) {
	if linux {
		// Notification servers read the body as markup, and GNOME shows an escaped quote as is.
		return "notify-send", []string{"--app-name=Kontor", "--", title, escapeMarkup.Replace(body)}
	}
	return "osascript", append(append([]string{}, appleScript...), title, body)
}

// DesktopUnavailable says why this machine cannot show a notification, "" when it can.
func DesktopUnavailable() string {
	command, _ := desktopCommand(platform.IsLinux, "", "")
	if _, err := exec.LookPath(command); err != nil {
		return command + " is not installed on the computer Kontor runs on."
	}
	if platform.IsLinux && !hasSessionBus() {
		return "Kontor runs without a desktop session, for example in Docker or on a server."
	}
	return ""
}

func hasSessionBus() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "bus")) // #nosec G703 -- the user's own environment, and only existence is checked
	return err == nil
}

// desktopApp shows a notification as the app Kontor runs in, so that a click comes back to it.
var desktopApp atomic.Pointer[func(m Message) error]

// UseDesktopApp makes SendDesktop hand every notification to show first.
func UseDesktopApp(show func(m Message) error) { desktopApp.Store(&show) }

// SendDesktop shows m on the computer the server runs on.
func SendDesktop(ctx context.Context, m Message) error {
	if show := desktopApp.Load(); show != nil {
		err := (*show)(m)
		if err == nil {
			return nil
		}
		slog.Warn("notify: the app could not show a notification, using the system's tool", "err", err)
	}
	if reason := DesktopUnavailable(); reason != "" {
		return errors.New(reason)
	}
	ctx, cancel := context.WithTimeout(ctx, desktopTimeout)
	defer cancel()
	command, args := desktopCommand(platform.IsLinux, "Kontor: "+m.Title, m.Body)
	out, err := exec.CommandContext(ctx, command, args...).CombinedOutput() // #nosec G204 -- constant command, text only in argv, no shell
	if err != nil {
		return fmt.Errorf("%s: %w: %s", command, err, name(strings.TrimSpace(string(out))))
	}
	return nil
}
