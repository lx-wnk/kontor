package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	home := sessionHome(t)
	for _, a := range agents {
		writeRecord(t, home, a.PID, map[string]any{"sessionId": a.SessionID, "status": "busy", "statusUpdatedAt": 1})
	}
	f := &controlFixture{}
	f.ControlHandler = NewControlHandler(
		func(context.Context) ([]sdk.Agent, error) { return agents, nil },
		NewSpawnManager(0, 0, 0, 0, nil, services.NewSpawnPolicy(nil)),
		nil,
		func() { f.rescans++ },
	)
	return f
}

// writeRecord writes what Claude Code keeps about its own process pid. The file
// gets replaced as a whole: the handler polls it.
func writeRecord(t *testing.T, home string, pid int, fields map[string]any) {
	t.Helper()
	rec := map[string]any{"pid": pid, "startedAt": time.Now().UnixMilli()}
	maps.Copy(rec, fields)
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	dir := filepath.Join(home, ".claude", "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	file := filepath.Join(dir, strconv.Itoa(pid)+".json")
	require.NoError(t, os.WriteFile(file+".tmp", data, 0o600))
	require.NoError(t, os.Rename(file+".tmp", file))
}

func localAgent(pid int) sdk.Agent {
	return sdk.Agent{PID: pid, SessionID: controlSession, Provider: sdk.ProviderClaude, Status: sdk.AgentStatusActive}
}

func callControl(t *testing.T, h apierr.HandlerFunc, pid int, sessionID string) (int, map[string]any) {
	t.Helper()
	return callControlWith(t.Context(), t, h, pid, sessionID)
}

func callControlWith(ctx context.Context, t *testing.T, h apierr.HandlerFunc, pid int, sessionID string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"sessionId":%q}`, sessionID)))
	req.SetPathValue("pid", strconv.Itoa(pid))
	rec := httptest.NewRecorder()
	apierr.ErrorMiddleware(h)(rec, req)
	var body map[string]any
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	return rec.Code, body
}

const (
	sleeperScript = "echo ready; exec sleep 60"
	// bridgedScript is a session with a child that stands in for its channel bridge.
	bridgedScript = "sleep 60 & echo ready; wait"
)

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
	writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession})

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
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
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

// Several processes share a folder and one has no record of its own: the scan
// pairs them by file time and may put a session on the wrong process.
func TestControl_RefusesAPairingTheProcessDoesNotConfirm(t *testing.T) {
	const uuid = "9dbb8e1d-0000-4000-8000-000000000001"
	cases := map[string]struct {
		record  map[string]any
		script  string
		session string
		want    int
	}{
		"its record names another session":        {map[string]any{"sessionId": "other"}, sleeperScript, controlSession, http.StatusConflict},
		"it has no record, like claude mcp serve": {nil, sleeperScript, controlSession, http.StatusConflict},
		"its record is from an earlier process with this pid": {
			map[string]any{"sessionId": controlSession, "startedAt": time.Now().Add(-time.Hour).UnixMilli()}, sleeperScript, controlSession, http.StatusConflict,
		},
		"no record, but its command line names the session":       {nil, namedScript(uuid), uuid, http.StatusOK},
		"no record, and its command line names another session":   {nil, namedScript(uuid), controlSession, http.StatusConflict},
		"its record wins over the command line, say after /clear": {map[string]any{"sessionId": "other"}, namedScript(uuid), uuid, http.StatusConflict},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pid := startSession(t, tc.script)
			h := newControl(t)
			agent := localAgent(pid)
			agent.SessionID = tc.session
			h.getAgents = func(context.Context) ([]sdk.Agent, error) { return []sdk.Agent{agent}, nil }
			if tc.record != nil {
				writeRecord(t, os.Getenv("HOME"), pid, tc.record)
			}
			if tc.want != http.StatusOK {
				calls := recordTmux(t, pid)
				code, body := callControl(t, h.Interrupt, pid, tc.session)
				require.Equal(t, tc.want, code, body)
				require.Empty(t, *calls)
			}

			code, body := callControl(t, h.Stop, pid, tc.session)

			require.Equal(t, tc.want, code, body)
			require.Equal(t, tc.want != http.StatusOK, proc.IsPidAlive(pid))
		})
	}
}

// namedScript is a process whose command line carries --session-id.
func namedScript(id string) string {
	return "echo ready; exec sh -c 'exec 1>&-; sleep 60; :' claude --session-id " + id
}

// The session moves on, say with /clear, between the scan and the signal.
func TestStop_ReadsTheRecordAgainRightBeforeTheSignal(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	h.agentTask = func(context.Context, sdk.Agent) (string, error) {
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": "next"})
		return "", nil
	}
	code, _ := callControl(t, h.Stop, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.True(t, proc.IsPidAlive(pid))
}

func TestStop_PointsToClaudeStopForABackgroundSession(t *testing.T) {
	pid := startSession(t, sleeperScript)
	agent := localAgent(pid)
	agent.InternalProcess = true
	h := newControl(t, agent)
	writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "jobId": "b45a1540"})
	code, body := callControl(t, h.Stop, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "claude stop b45a1540")
}

// recordTmux gives pid a tmux pane, confirmed by a bridge when pid has a child,
// and records what would be typed into it.
func recordTmux(t *testing.T, pid int) *[][]string {
	t.Helper()
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	bridge, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	home := os.Getenv("HOME")
	require.NoError(t, os.MkdirAll(filepath.Join(home, channelconfig.DiscoveryDir), 0o700))
	require.NoError(t, os.WriteFile(channelconfig.DiscoveryFile(home, pid), fmt.Appendf(nil, `{"tmuxPane":"%%3","channelPid":%d}`, bridge), 0o600))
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

var (
	escapeCall = []string{"send-keys", "-t", "%3", "Escape"}
	clearCalls = func() [][]string {
		line := []string{"send-keys", "-t", "%3", "-l", "--", strings.Repeat("\x15", 20)}
		return [][]string{line, line, line, line, line, {"send-keys", "-t", "%3", "-l", "--", "\x0b"}}
	}()
)

// onEscape runs what Claude Code does when it reads the key.
func onEscape(do func()) {
	next := tmuxRunner
	tmuxRunner = func(ctx context.Context, args ...string) error {
		if slices.Equal(args, escapeCall) {
			defer do()
		}
		return next(ctx, args...)
	}
}

func TestInterrupt_EndsTheTurnAndEmptiesTheInputBox(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	calls := recordTmux(t, pid)
	onEscape(func() {
		require.Len(t, *calls, 1, "the box is only cleared once the turn has ended")
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	})

	code, body := callControl(t, h.Interrupt, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, append([][]string{escapeCall}, clearCalls...), *calls)
	require.True(t, proc.IsPidAlive(pid))
	require.Equal(t, 1, h.rescans)

	// A second press on the idle session would open Claude's Rewind menu.
	*calls = nil
	code, body = callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "not working")
	require.Empty(t, *calls)
}

// Claude Code takes many control characters that arrive together for a paste and drops them.
func TestInterrupt_PausesBetweenTheClearingKeys(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	recordTmux(t, pid)
	onEscape(func() {
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	})
	var at []time.Time
	next := tmuxRunner
	tmuxRunner = func(ctx context.Context, args ...string) error {
		at = append(at, time.Now())
		return next(ctx, args...)
	}
	callControl(t, h.Interrupt, pid, controlSession)
	require.Len(t, at, 1+len(clearCalls))
	for i := 2; i < len(at); i++ {
		require.GreaterOrEqual(t, at[i].Sub(at[i-1]), 50*time.Millisecond)
	}
}

func TestInterrupt_FinishesWhenTheBrowserGoesAway(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	calls := recordTmux(t, pid)
	ctx, cancel := context.WithCancel(t.Context())
	onEscape(func() {
		cancel()
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	})
	next := tmuxRunner
	tmuxRunner = func(ctx context.Context, args ...string) error {
		if ctx.Err() != nil {
			return ctx.Err() // as exec does
		}
		return next(ctx, args...)
	}
	callControlWith(ctx, t, h.Interrupt, pid, controlSession)
	require.Equal(t, append([][]string{escapeCall}, clearCalls...), *calls)
}

// "shell": the turn is over, a command it left in the background still runs.
func TestInterrupt_TakesShellForTheEndOfTheTurn(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	calls := recordTmux(t, pid)
	onEscape(func() {
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "status": "shell", "statusUpdatedAt": 2})
	})
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, append([][]string{escapeCall}, clearCalls...), *calls)

	*calls = nil
	code, _ = callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Empty(t, *calls)
}

func TestInterrupt_SaysWhenTheSessionEnds(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	h.grace = 2 * time.Second
	calls := recordTmux(t, pid)
	onEscape(func() { require.NoError(t, syscall.Kill(pid, syscall.SIGKILL)) })
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "ended")
	require.Equal(t, [][]string{escapeCall}, *calls)
}

func TestInterrupt_DoesNotWaitForAnotherSession(t *testing.T) {
	slow, quick := startSession(t, bridgedScript), startSession(t, bridgedScript)
	h := newControl(t, localAgent(slow), localAgent(quick))
	h.rescan = func() {}
	recordTmux(t, slow)
	calls := recordTmux(t, quick)
	h.grace = time.Minute
	sent := make(chan struct{})
	first := true
	onEscape(func() {
		if first {
			first = false // this session reports its end only below
			close(sent)
			return
		}
		writeRecord(t, os.Getenv("HOME"), quick, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	})
	done := make(chan int, 1)
	go func() {
		code, _ := callControl(t, h.Interrupt, slow, controlSession)
		done <- code
	}()
	select {
	case <-sent:
	case code := <-done:
		t.Fatalf("the slow session got no Escape: %d", code)
	}
	code, body := callControl(t, h.Interrupt, quick, controlSession)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, *calls, escapeCall)
	select {
	case <-done:
		t.Fatal("it waited for the other session")
	default:
	}
	writeRecord(t, os.Getenv("HOME"), slow, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	require.Equal(t, http.StatusOK, <-done)
}

func TestInterrupt_LeavesTheInputBoxToAQueuedMessage(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	calls := recordTmux(t, pid)
	onEscape(func() {
		writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession, "status": "busy", "statusUpdatedAt": 2})
	})
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, [][]string{escapeCall}, *calls)
}

// In vim mode the first Escape only leaves insert mode.
func TestInterrupt_SaysWhenTheTurnGoesOn(t *testing.T) {
	pid := startSession(t, bridgedScript)
	h := newControl(t, localAgent(pid))
	h.grace = 100 * time.Millisecond
	calls := recordTmux(t, pid)
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "still working")
	require.Contains(t, body["error"], "input box", "the turn may end later and put the prompt back")
	require.Equal(t, [][]string{escapeCall}, *calls)
}

func TestInterrupt_WithoutAReportedStatusGoesByTheScan(t *testing.T) {
	pid := startSession(t, bridgedScript)
	agent := localAgent(pid)
	h := newControl(t, agent)
	h.getAgents = func(context.Context) ([]sdk.Agent, error) { return []sdk.Agent{agent}, nil }
	writeRecord(t, os.Getenv("HOME"), pid, map[string]any{"sessionId": controlSession})
	calls := recordTmux(t, pid)

	code, _ := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Empty(t, *calls)

	agent.Working = true
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, [][]string{escapeCall}, *calls)
}

func TestInterrupt_WritesToThePtyBroker(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	home := os.Getenv("HOME")
	var got []string
	broker := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.URL.Path+" "+string(b))
		writeRecord(t, home, pid, map[string]any{"sessionId": controlSession, "status": "idle", "statusUpdatedAt": 2})
	}))
	t.Cleanup(broker.Close)
	port := broker.URL[strings.LastIndexByte(broker.URL, ':')+1:]
	require.NoError(t, os.MkdirAll(filepath.Join(home, channelconfig.DiscoveryDir), 0o700))
	require.NoError(t, os.WriteFile(channelconfig.DiscoveryPtyFile(home, pid), []byte(`{"port":`+port+`,"token":"x"}`), 0o600))

	code, body := callControl(t, h.Interrupt, pid, controlSession)

	require.Equal(t, http.StatusOK, code, body)
	line := "/keys " + strings.Repeat("\x15", 20)
	require.Equal(t, []string{"/keys \x1b", line, line, line, line, line, "/keys \x0b"}, got)
}

func TestInterrupt_RefusesASessionItCannotTypeInto(t *testing.T) {
	pid := startSession(t, sleeperScript)
	h := newControl(t, localAgent(pid))
	code, body := callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Contains(t, body["error"], "terminal")

	// A crashed bridge leaves its file behind, and the pane in it may be anybody's by now.
	calls := recordTmux(t, pid)
	code, _ = callControl(t, h.Interrupt, pid, controlSession)
	require.Equal(t, http.StatusConflict, code)
	require.Empty(t, *calls)
}

func TestControl_RejectsABadRequest(t *testing.T) {
	h := newControl(t)
	for pid, session := range map[int]string{0: controlSession, 1: controlSession, 4711: ""} {
		code, _ := callControl(t, h.Stop, pid, session)
		require.Equal(t, http.StatusBadRequest, code)
	}
}
