package notify

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
)

// Native is how the desktop app shows notifications under its own name and icon.
type Native struct {
	// Authorize asks the user the first time, which can take minutes, and returns their answer.
	Authorize func() (bool, error)
	// Authorized never asks. It is false for a refusal and also before the first question.
	Authorized func() (bool, error)
	Send       func(id, title, body string) error
}

const (
	notAllowed  = "macOS does not let Kontor show notifications. Allow them under System Settings › Notifications › Kontor."
	notAnswered = "macOS asks whether Kontor may show notifications. The notification appears once you allow it."
)

// settingsURL opens Kontor's page in System Settings › Notifications. The id is
// CFBundleIdentifier in desktop/build/darwin/Info.plist.
const settingsURL = "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=com.lxwnk.kontor"

type nativeChannel struct {
	Native
	refused atomic.Bool
}

// native is nil unless a desktop app hosts the server.
var native atomic.Pointer[nativeChannel]

// UseNative makes SendDesktop show notifications through n instead of a command.
func UseNative(n Native) {
	native.Store(&nativeChannel{Native: n})
}

func (n *nativeChannel) unavailable() string {
	if n.refused.Load() {
		// The user may have allowed it since.
		if ok, _ := n.Authorized(); !ok {
			return notAllowed
		}
	}
	return ""
}

func (n *nativeChannel) send(ctx context.Context, m Message) error {
	done := make(chan error, 1)
	// Goes on after ctx ends, so an answer that comes later still shows the notification.
	go func() {
		ok, _ := n.Authorize() // a refusal comes with an error too
		n.refused.Store(!ok)
		if !ok {
			done <- errors.New(notAllowed) //nolint:staticcheck // a sentence shown in Settings
			return
		}
		// macOS reads the body as a printf format, "%%" is a percent sign.
		done <- n.Send(m.Key, m.Title, strings.ReplaceAll(m.Body, "%", "%%"))
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return errors.New(notAnswered) //nolint:staticcheck // a sentence shown in Settings
	}
}
