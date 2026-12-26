package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/channelconfig"
	"github.com/lx-wnk/kontor/server/internal/proc"
	"github.com/lx-wnk/kontor/server/internal/services"
)

const controlSession = "sess-1"

// startSession starts script as a session somebody opened in a terminal: a real
// process this package's manager knows nothing about.
func startSession(t *testing.T, script string) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	pid := cmd.Process.Pid
	_, err = bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL); <-done })
	return pid
}

type controlFixture struct {
	*ControlHandler
	rescans int
}

func newControl(t *testing.T, agents ...sdk.Agent) *controlFixture {
	t.Helper()
	sessionHome(t)
	f := &controlFixture{}
	f.ControlHandler = NewControlHandler(
		func(context.Context) ([]sdk.Agent, error) { return agents, nil },
		NewSpawnManager(0, 0, 0, 0, nil, services.NewSpawnPolicy(nil)),
		nil,
		func() { f.rescans++ },
	)
	return f
}

func localAgent(pid int) sdk.Agent {
	return sdk.Agent{PID: pid, SessionID: controlSession, Provider: sdk.ProviderClaude, Status: sdk.AgentStatusActive}
}

func callControl(t *testing.T, h apierr.HandlerFunc, pid int, sessionID string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"sessionId":%q}`, sessionID)))
	req.SetPathValue("pid", strconv.Itoa(pid))
	rec := httptest.NewRecorder()
	apierr.ErrorMiddleware(h)(rec, req)
	var body map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	return rec.Code, body
}

const sleeperScript = "echo ready; exec sleep 60"

func TestStop_EndsAForeignSessionButNotItsProcessGroup(t *testing.T) {
	// The shell stands in for a wrapper around the session; only the session is ours to end.
	cmd := exec.Command("sh", "-c", `sleep 60 & echo $!; wait; echo over; sleep 60`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	require.NoError(t, err)

	h := newControl(t, localAgent(pid))
	code, body := callControl(t, h.Stop, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	require.False(t, proc.IsPidAlive(pid), "the session must be gone when the call returns")
	require.True(t, proc.IsPidAlive(cmd.Process.Pid), "its shell must survive")
	require.Equal(t, 1, h.rescans)
}

func TestStop_EndsAnOwnSpawnWithItsProcessGroup(t *testing.T) {
	h := newControl(t)
	stubPIDExecScript(t, "sleep 60 & echo $$; wait")
	cwd := filepath.Join(os.Getenv("HOME"), "session")
	require.NoError(t, os.MkdirAll(cwd, 0o700))
	pid, err := h.manager.SpawnSession(t.Context(), SessionSpawnOptions{Cwd: cwd, Name: "x", MCPConfigPath: "/tmp/k.json"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	h.getAgents = func(context.Context) ([]sdk.Agent, error) { return []sdk.Agent{localAgent(pid)}, nil }

	code, body := callControl(t, h.Stop, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	require.False(t, proc.IsPidAlive(pid))
	require.Eventually(t, func() bool { return !groupHasLiveMember(pid) }, 5*time.Second, 20*time.Millisecond,
		"the session's children must be gone too")
}

// groupHasLiveMember ignores zombies: whether a killed orphan is reaped is up to init.
func groupHasLiveMember(pgid int) bool {
	out, _ := exec.Command("ps", "-eo", "pgid=,stat=").Output()
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == strconv.Itoa(pgid) && !strings.HasPrefix(f[1], "Z") {
			return true
		}
	}
	return false
}

func TestControl_RefusesWhatTheScanDoesNotConfirm(t *testing.T) {
	pid := startSession(t, sleeperScript)
	finished, codex, internal := localAgent(pid), localAgent(pid), localAgent(pid)
	finished.Status = sdk.AgentStatusFinished
	codex.Provider = sdk.ProviderCodex
	internal.InternalProcess = true
	cases := map[string]struct {
		agents []sdk.Agent
		want   int
	}{
		"unknown session":                       {nil, http.StatusNotFound},
		"the pid runs another session by now":   {[]sdk.Agent{{PID: pid, SessionID: "other", Provider: sdk.ProviderClaude}}, http.StatusNotFound},
		"the session runs in another process":   {[]sdk.Agent{localAgent(pid + 1)}, http.StatusNotFound},
		"finished card of a session that ended": {[]sdk.Agent{finished}, http.StatusNotFound},
		"another provider":                      {[]sdk.Agent{codex}, http.StatusConflict},
		"Claude Code's own helper process":      {[]sdk.Agent{internal}, http.StatusConflict},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newControl(t, tc.agents...)
			code, _ := callControl(t, h.Stop, pid, controlSession)
			require.Equal(t, tc.want, code)
			code, _ = callControl(t, h.Interrupt, pid, controlSession)
			require.Equal(t, tc.want, code)
			require.True(t, proc.IsPidAlive(pid))
		})
	}
}

// The scan names the pid, then its process ends and the system hands the number
// to another one before the signal goes out.
func TestControl_NeverTouchesAReusedPid(t *testing.T) {
	pid := startSession(t, sleeperScript)
	agent := localAgent(pid)
	agent.LiveInjectable = true
	h := newControl(t, agent)
	calls := recordTmux(t, pid)
	scanned := false
	list := h.getAgents
	h.getAgents = func(ctx context.Context) ([]sdk.Agent, error) {
		scanned = true
		return list(ctx)
	}
	h.startToken = func(int) string {
		if scanned {
			return "the process that has the pid now"
		}
		return "the session's process"
	}

	for name, act := range map[string]apierr.HandlerFunc{"stop": h.Stop, "interrupt": h.Interrupt} {
		scanned = false
		code, _ := callControl(t, act, pid, controlSession)
		require.Equal(t, http.StatusConflict, code, name)
	}
	require.True(t, proc.IsPidAlive(pid), "a reused pid must never be signalled")
	require.Empty(t, *calls)
}

func TestStop_RefusesAProcessWithoutAReadableIdentity(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	h.startToken = func(int) string { return "" }
	code, _ := callControl(t, h.Stop, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.True(t, proc.IsPidAlive(pid))
}

func TestControl_LeavesAPipelineAgentToItsTask(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	h.agentTask = func(_ context.Context, a sdk.Agent) (string, error) {
		require.Equal(t, pid, a.PID)
		return "task-1", nil
	}
	for _, act := range []apierr.HandlerFunc{h.Stop, h.Interrupt} {
		code, body := callControl(t, act, pid, controlSession)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "task-1", body["taskId"])
	}

	// Not knowing is not a no.
	h.agentTask = func(context.Context, sdk.Agent) (string, error) { return "", errors.New("db down") }
	code, _ := callControl(t, h.Stop, pid, controlSession)
	require.Equal(t, http.StatusInternalServerError, code)
	require.True(t, proc.IsPidAlive(pid))
}

func TestStop_ReportsASessionThatIgnoresSIGTERM(t *testing.T) {
	pid := startSession(t, `trap "" TERM; echo ready; while :; do sleep 1; done`)
	h := newControl(t, localAgent(pid))
	h.grace = 200 * time.Millisecond

	code, body := callControl(t, h.Stop, pid, controlSession)

	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "still running")
	require.True(t, proc.IsPidAlive(pid), "nothing stronger than SIGTERM may follow")
}

// recordTmux gives pid a tmux pane and records what would be typed into it.
func recordTmux(t *testing.T, pid int) *[][]string {
	t.Helper()
	home := os.Getenv("HOME")
	require.NoError(t, os.MkdirAll(filepath.Join(home, channelconfig.DiscoveryDir), 0o700))
	require.NoError(t, os.WriteFile(channelconfig.DiscoveryFile(home, pid), []byte(`{"tmuxPane":"%3"}`), 0o600))
	calls := &[][]string{}
	run, look := tmuxRunner, tmuxLookPath
	t.Cleanup(func() { tmuxRunner, tmuxLookPath = run, look })
	tmuxLookPath = func() (string, error) { return "/usr/bin/tmux", nil }
	tmuxRunner = func(_ context.Context, args ...string) error {
		*calls = append(*calls, args)
		return nil
	}
	return calls
}

func TestInterrupt_PressesEscapeInTheSessionsPane(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	calls := recordTmux(t, pid)

	code, body := callControl(t, h.Interrupt, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, [][]string{{"send-keys", "-t", "%3", "Escape"}}, *calls)
	require.True(t, proc.IsPidAlive(pid))
	require.Equal(t, 1, h.rescans)
}

func TestInterrupt_WritesEscapeToThePtyBroker(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	got := make(chan string, 1)
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := bufio.NewReader(r.Body).ReadString(0)
		got <- r.URL.Path + " " + b
	}))
	t.Cleanup(broker.Close)
	port := broker.URL[strings.LastIndexByte(broker.URL, ':')+1:]
	home := os.Getenv("HOME")
	require.NoError(t, os.MkdirAll(filepath.Join(home, channelconfig.DiscoveryDir), 0o700))
	require.NoError(t, os.WriteFile(channelconfig.DiscoveryPtyFile(home, pid), []byte(`{"port":`+port+`,"token":"x"}`), 0o600))

	code, body := callControl(t, h.Interrupt, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "/keys \x1b", <-got)
}

func TestInterrupt_RefusesASessionItCannotTypeInto(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "terminal")
}

func TestControl_RejectsABadRequest(t *testing.T) {
	h := newControl(t)
	for pid, session := range map[int]string{0: controlSession, 1: controlSession, 4711: ""} {
		code, _ := callControl(t, h.Stop, pid, session)
		require.Equal(t, http.StatusBadRequest, code)
	}
}
