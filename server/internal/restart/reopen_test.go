package restart

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReopenWaitsForTheProcessToEndAndTriesTwice(t *testing.T) {
	old := exec.Command("sleep", "60")
	require.NoError(t, old.Start())
	dir := t.TempDir()
	open, log := filepath.Join(dir, "open"), filepath.Join(dir, "log")
	// Fails on its first call, as `open` does while macOS still lists the old app.
	require.NoError(t, os.WriteFile(open, []byte("#!/bin/sh\necho \"$1\" >> '"+log+"'\n[ \"$(wc -l < '"+log+"')\" -gt 1 ]\n"), 0o755))

	require.NoError(t, reopen(old.Process.Pid, open, "/Applications/My Kontor.app"))
	time.Sleep(500 * time.Millisecond)
	require.NoFileExists(t, log, "opened while the old app still ran")

	require.NoError(t, old.Process.Kill())
	_ = old.Wait()
	require.Eventually(t, func() bool {
		b, _ := os.ReadFile(log)
		return string(b) == "/Applications/My Kontor.app\n/Applications/My Kontor.app\n"
	}, 10*time.Second, 50*time.Millisecond)
}
