package notify

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/platform"
)

const hostile = "--urgency=critical \"quoted\" 'single' \\ $(id) `id` <b>&\nend tell"

func TestDesktopTextIsOnlyEverAnArgument(t *testing.T) {
	command, args := desktopCommand(true, "Kontor: T", hostile)
	assert.Equal(t, "notify-send", command)
	assert.Equal(t, []string{
		"--app-name=Kontor", "--", "Kontor: T",
		"--urgency=critical \"quoted\" 'single' \\ $(id) `id` &lt;b&gt;&amp;\nend tell",
	}, args)

	command, args = desktopCommand(false, "Kontor: T", hostile)
	assert.Equal(t, "osascript", command)
	assert.Equal(t, append(append([]string{}, appleScript...), "Kontor: T", hostile), args)
}

// fakeNotifySend puts a notify-send on PATH that writes its arguments, NUL-separated, to the returned file.
func fakeNotifySend(t *testing.T, exit string) string {
	t.Helper()
	if !platform.IsLinux {
		t.Skip("notify-send is the Linux tool")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notify-send"),
		[]byte("#!/bin/sh\nprintf '%s\\0' \"$@\" > '"+out+"'\necho no server >&2\nexit "+exit+"\n"), 0o755))
	t.Setenv("PATH", dir)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	return out
}

func TestSendDesktopRunsTheToolWithTheTextAsArguments(t *testing.T) {
	out := fakeNotifySend(t, "0")
	require.NoError(t, SendDesktop(t.Context(), Message{Title: "Permission needed", Body: "-x \"$(id)\""}))
	got, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, "--app-name=Kontor\x00--\x00Kontor: Permission needed\x00-x \"$(id)\"\x00", string(got))
}

func TestSendDesktopLetsTheAppShowItAndFallsBackToTheTool(t *testing.T) {
	out := fakeNotifySend(t, "0")
	t.Cleanup(func() { desktopApp.Store(nil) })
	var shown []Message
	var refuse error
	UseDesktopApp(func(m Message) error { shown = append(shown, m); return refuse })
	m := Message{Key: "task:a", Title: "T"}
	require.NoError(t, SendDesktop(t.Context(), m))
	assert.Equal(t, []Message{m}, shown)
	assert.NoFileExists(t, out)

	refuse = errors.New("not allowed to notify")
	require.NoError(t, SendDesktop(t.Context(), m))
	assert.FileExists(t, out)
}

func TestSendDesktopReportsAToolThatFails(t *testing.T) {
	fakeNotifySend(t, "1")
	assert.ErrorContains(t, SendDesktop(t.Context(), Message{Title: "T"}), "no server")
}

func TestDesktopUnavailableNamesTheReason(t *testing.T) {
	fakeNotifySend(t, "0")
	assert.Empty(t, DesktopUnavailable())

	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	assert.Contains(t, DesktopUnavailable(), "without a desktop session")

	t.Setenv("PATH", t.TempDir())
	assert.Contains(t, DesktopUnavailable(), "notify-send is not installed")
	assert.Error(t, SendDesktop(t.Context(), Message{Title: "T"}))
}
