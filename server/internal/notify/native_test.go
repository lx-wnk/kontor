package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeNative stands in for macOS: allowed is the user's setting, and sent receives what was shown.
func fakeNative(t *testing.T, authorize func() (bool, error), allowed *bool) chan [3]string {
	t.Helper()
	sent := make(chan [3]string, 1)
	UseNative(Native{
		Authorize:  authorize,
		Authorized: func() (bool, error) { return *allowed, nil },
		Send: func(id, title, body string) error {
			sent <- [3]string{id, title, body}
			return nil
		},
	})
	t.Cleanup(func() { native.Store(nil) })
	t.Setenv("PATH", t.TempDir()) // no command to fall back to
	return sent
}

func TestNativeReplacesTheCommand(t *testing.T) {
	allowed := true
	sent := fakeNative(t, func() (bool, error) { return true, nil }, &allowed)
	assert.Empty(t, DesktopUnavailable())
	require.NoError(t, SendDesktop(t.Context(), Message{Key: "task:1", Title: "Permission needed", Body: "100% %@ $(id)"}))
	assert.Equal(t, [3]string{"task:1", "Permission needed", "100%% %%@ $(id)"}, <-sent)
}

func TestNativeRefusalIsUnavailableUntilTheUserAllowsIt(t *testing.T) {
	allowed := false
	fakeNative(t, func() (bool, error) { return allowed, errors.New("not allowed for this application") }, &allowed)
	assert.Empty(t, DesktopUnavailable(), "nobody was asked yet")

	assert.EqualError(t, SendDesktop(t.Context(), Message{Title: "T"}), notAllowed)
	assert.Equal(t, notAllowed, DesktopUnavailable())
	assert.True(t, DesktopReachable(), "the watch must go on, nothing tells Kontor when the user allows it")

	allowed = true
	assert.Empty(t, DesktopUnavailable())
}

func TestNativeShowsTheNotificationAfterALateAnswer(t *testing.T) {
	allowed := true
	answer := make(chan struct{})
	sent := fakeNative(t, func() (bool, error) { <-answer; return true, nil }, &allowed)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.EqualError(t, SendDesktop(ctx, Message{Title: "T"}), notAnswered)

	close(answer)
	select {
	case got := <-sent:
		assert.Equal(t, "T", got[1])
	case <-time.After(5 * time.Second):
		t.Fatal("the notification was lost")
	}
}
