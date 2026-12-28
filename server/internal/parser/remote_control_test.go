package parser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRemoteControlFolders_Match(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", root)
	dir := filepath.Join(root, "projects", "p")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	now := time.Now()
	write := func(n string, age time.Duration, lines ...string) string {
		path := filepath.Join(dir, "aaaaaaaa-0000-4000-8000-00000000000"+n+".jsonl")
		require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
		require.NoError(t, os.Chtimes(path, now.Add(-age), now.Add(-age)))
		return path
	}
	path := write("1", time.Minute,
		`{"type":"user","cwd":"/src/app","message":{"role":"user","content":"see session_inATextOnly1"}}`,
		`{"type":"ai-title","aiTitle":"Fix the login"}`)
	write("2", time.Hour, `{"type":"user","cwd":"/src/one"}`, `{"type":"ai-title","aiTitle":"Same"}`)
	write("3", time.Hour, `{"type":"user","cwd":"/src/two"}`, `{"type":"custom-title","customTitle":"Same"}`)
	write("4", 48*time.Hour, `{"type":"user","cwd":"/src/old"}`, `{"type":"ai-title","aiTitle":"Old"}`)

	var folders RemoteControlFolders
	since := now.Add(-24 * time.Hour)
	m := folders.Match(context.Background(), since)
	require.Equal(t, "/src/app", m.Folder("session_unknown01", " Fix the login "))
	require.Empty(t, m.Folder("session_inATextOnly1", ""), "an ID someone wrote in a message names no session")
	require.Empty(t, m.Folder("session_unknown01", "Same"), "two folders share the title")
	require.Empty(t, m.Folder("session_unknown01", "Old"), "older than the oldest session asked for")

	// The entry arrives later, under the ID's other prefix; only the new part is read.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(`{"type":"bridge-session","sessionId":"x","bridgeSessionId":"cse_01AbCdEf"}` + "\n")
	require.NoError(t, err)
	require.NoError(t, f.Close())
	read := folders.files[path].read
	require.Equal(t, "/src/app", folders.Match(context.Background(), since).Folder("session_01AbCdEf", "Renamed since"))
	require.Greater(t, folders.files[path].read, read)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.Equal(t, "/src/app", folders.Match(canceled, since).Folder("session_01AbCdEf", ""), "what is known survives a spent budget")
}
