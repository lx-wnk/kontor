package folderdialog

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/platform"
)

func TestCommandPicksWhatTheComputerHas(t *testing.T) {
	only := func(names ...string) func(string) bool {
		return func(n string) bool {
			for _, have := range names {
				if n == have {
					return true
				}
			}
			return false
		}
	}
	screen := func(k string) string { return map[string]string{"DISPLAY": ":0"}[k] }
	noScreen := func(string) string { return "" }

	name, args := command(false, only("osascript"), noScreen, true)
	require.Equal(t, "osascript", name)
	require.Contains(t, args, `set chosen to choose folder with prompt "Choose folders for Kontor" multiple selections allowed true`)

	name, args = command(true, only("zenity", "kdialog"), screen, true)
	require.Equal(t, "zenity", name)
	require.Contains(t, args, "--multiple")
	_, args = command(true, only("zenity"), screen, false)
	require.NotContains(t, args, "--multiple")

	name, _ = command(true, only("kdialog"), screen, true)
	require.Equal(t, "kdialog", name)
	name, _ = command(true, only("zenity"), noScreen, true)
	require.Empty(t, name, "a server without a screen has no dialog")
	name, _ = command(true, only(), screen, true)
	require.Empty(t, name)
}

func TestChoose(t *testing.T) {
	if !platform.IsLinux {
		t.Skip("drives a stand-in for zenity")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":0")
	dialog := func(script string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "zenity"), []byte("#!/bin/sh\n"+script), 0o755)) //nolint:gosec // has to run
	}

	dialog(`printf '/work/one two/\n/work/three\n'`)
	got, err := Choose(context.Background(), true)
	require.NoError(t, err)
	require.Equal(t, []string{"/work/one two", "/work/three"}, got)

	dialog("exit 1")
	got, err = Choose(context.Background(), true)
	require.NoError(t, err, "cancel is no error")
	require.Empty(t, got)

	dialog("echo broken >&2; exit 5")
	_, err = Choose(context.Background(), true)
	require.ErrorContains(t, err, "broken")

	open.Lock()
	defer open.Unlock()
	_, err = Choose(context.Background(), true)
	require.ErrorIs(t, err, ErrBusy)
}

func TestChooseAsksThroughTheAppThatHostsTheServer(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no command to fall back on
	require.False(t, Available())
	UseNative(func(_ context.Context, multiple bool) ([]string, error) {
		_, err := Choose(context.Background(), multiple)
		require.ErrorIs(t, err, ErrBusy, "one dialog at a time")
		if !multiple {
			return nil, nil
		}
		return []string{"/work/one", "/work/two"}, nil
	})
	t.Cleanup(func() { native.Store(nil) })

	require.True(t, Available())
	got, err := Choose(context.Background(), true)
	require.NoError(t, err)
	require.Equal(t, []string{"/work/one", "/work/two"}, got)
	got, err = Choose(context.Background(), false)
	require.NoError(t, err)
	require.Empty(t, got, "cancelled")
}
