package serverapp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/config"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/restart"
)

// askingAgent speaks just enough ACP to ask for one permission and then waits.
const askingAgent = `#!/bin/sh
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*) r='{"protocolVersion":1}' ;;
    *'"method":"session/new"'*) r='{"sessionId":"s1","modes":{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"}]}}' ;;
    *'"method":"session/set_mode"'*) r='{}' ;;
    *'"method":"session/prompt"'*)
      echo '{"jsonrpc":"2.0","id":900,"method":"session/request_permission","params":{"sessionId":"s1","toolCall":{"toolCallId":"c1","title":"Run ls"},"options":[{"optionId":"no","name":"No","kind":"reject_once"}]}}'
      continue ;;
    *) continue ;;
  esac
  printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$r"
done
`

// The dashboard learns of an ACP agent's request from the tasks topic only.
func TestRun_InProcess_ACPPermissionRequestReachesTheStream(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	agent := filepath.Join(dir, "agent.sh")
	require.NoError(t, os.WriteFile(agent, []byte(askingAgent), 0o700)) //nolint:gosec // the test runs it

	dbPath := filepath.Join(dir, "acp.db")
	bundle, err := db.Open(dbPath)
	require.NoError(t, err)
	spawner, err := repo.NewSpawnerRepo(bundle.Client).Create(t.Context(),
		"Asking agent", "asking-agent", agent, nil, nil, nil, nil, "acp", map[string]string{"command": agent}, false)
	require.NoError(t, err)
	require.NoError(t, settingsRepoAdapter{inner: repo.NewAppSettingRepo(bundle.Client)}.Set(t.Context(), "worktree.force", "false")) // dir is no git repository
	require.NoError(t, bundle.Client.Close())

	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- Run(ctx, config.Config{
			Host:        "127.0.0.1",
			Port:        port,
			DBPath:      dbPath,
			RestartMode: "reexec",
			JWTSecret:   "test-secret-test-secret-test-secret-32",
			HooksSecret: "test-hooks-secret-test-hooks-secret-32",
		}, "", restart.NewController("reexec"))
	}()
	defer func() {
		cancel()
		<-runErrCh
	}()

	do := func(method, path, body string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		return http.DefaultClient.Do(req)
	}
	var stream *http.Response
	require.Eventually(t, func() bool {
		stream, err = do(http.MethodGet, "/api/stream", "")
		return err == nil && stream.StatusCode == http.StatusOK
	}, 15*time.Second, 50*time.Millisecond)
	defer stream.Body.Close()

	res, err := do(http.MethodPost, "/api/tasks", fmt.Sprintf(
		`{"slug":"acp-ask","title":"ACP ask","cwd":%q,"stage":"implementation","autonomy":"manual","spawnerId":%q}`, dir, spawner.ID))
	require.NoError(t, err)
	var task struct{ ID string }
	require.NoError(t, json.NewDecoder(res.Body).Decode(&task))
	_ = res.Body.Close()
	require.NotEmpty(t, task.ID, "create task: status %d", res.StatusCode)
	// The orchestrator may have picked the task up already, so the status does not matter.
	res, err = do(http.MethodPost, "/api/tasks/"+task.ID+"/progress", "")
	require.NoError(t, err)
	_ = res.Body.Close()

	lines := bufio.NewScanner(stream.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok || !strings.Contains(data, `"permission_request"`) {
			continue
		}
		var event struct {
			TaskID  string
			Payload struct{ HasPendingPermissions bool }
		}
		require.NoError(t, json.Unmarshal([]byte(data), &event))
		require.Equal(t, task.ID, event.TaskID)
		require.True(t, event.Payload.HasPendingPermissions)
		return
	}
	t.Fatalf("no permission_request on the stream: %v", lines.Err())
}
