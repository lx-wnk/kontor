package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

const (
	// escapeKey is the key that ends a turn in Claude Code and keeps the session.
	escapeKey = "\x1b"
	// controlGrace is how long a stopped session may take to exit on SIGTERM.
	controlGrace = 5 * time.Second
	controlPoll  = 50 * time.Millisecond
)

// AgentTaskFn returns the task whose running stage agent works for, "" when it
// is not a pipeline agent. Production uses pipeline.AgentTaskID.
type AgentTaskFn func(ctx context.Context, agent sdk.Agent) (taskID string, err error)

// ControlHandler interrupts and stops local Claude sessions.
type ControlHandler struct {
	getAgents  GetAgentsFn
	manager    *SpawnManager
	agentTask  AgentTaskFn // nil without a database, so without a pipeline
	rescan     func()
	startToken func(pid int) string
	grace      time.Duration
}

// NewControlHandler creates a ControlHandler. getAgents must scan afresh, and
// rescan pushes a new list to the connected clients.
func NewControlHandler(getAgents GetAgentsFn, manager *SpawnManager, agentTask AgentTaskFn, rescan func()) *ControlHandler {
	return &ControlHandler{
		getAgents: getAgents, manager: manager, agentTask: agentTask, rescan: rescan,
		startToken: proc.StartToken, grace: controlGrace,
	}
}

// Interrupt handles POST /api/agents/{pid}/interrupt: it presses Escape in the
// session's terminal.
func (h *ControlHandler) Interrupt(w http.ResponseWriter, r *http.Request) error {
	return h.control(w, r, h.interrupt)
}

// Stop handles POST /api/agents/{pid}/stop: it asks the session's process to end
// and answers once it is gone. It never sends more than SIGTERM.
func (h *ControlHandler) Stop(w http.ResponseWriter, r *http.Request) error {
	return h.control(w, r, h.stop)
}

// control resolves the session named in the body and runs act on it. The pid in
// the path only says which process the client saw: act runs when a scan made now
// finds that session in that process. same reports whether the pid still names
// the process the scan saw; act must ask it right before it touches the process.
func (h *ControlHandler) control(w http.ResponseWriter, r *http.Request, act func(ctx context.Context, agent sdk.Agent, same func() bool) error) error {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	if err != nil || pid <= 1 {
		return apierr.NewAppError(http.StatusBadRequest, "invalid pid")
	}
	var body struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.SessionID == "" {
		return apierr.NewAppError(http.StatusBadRequest, "sessionId is required")
	}

	// Read before the scan: a token that still matches afterwards belongs to the
	// process the scan saw, not to one that took over its pid since.
	token := h.startToken(pid)
	list, err := h.getAgents(r.Context())
	if err != nil {
		return fmt.Errorf("agent control: get agents: %w", err)
	}
	defer h.rescan()
	var agent *sdk.Agent
	for i := range list {
		if list[i].PID == pid && list[i].SessionID == body.SessionID && list[i].Status != sdk.AgentStatusFinished {
			agent = &list[i]
			break
		}
	}
	if agent == nil {
		return apierr.NewAppError(http.StatusNotFound, "This session is not running any more.")
	}
	if agent.Provider != sdk.ProviderClaude || agent.InternalProcess {
		return apierr.NewAppError(http.StatusConflict, "Kontor can only control Claude sessions.")
	}
	if h.agentTask != nil {
		taskID, err := h.agentTask(r.Context(), *agent)
		if err != nil {
			return fmt.Errorf("agent control: look up the task: %w", err)
		}
		if taskID != "" {
			apierr.WriteJSON(w, http.StatusConflict, map[string]string{
				"error":  "This session works on a pipeline task. Cancel the task to stop it.",
				"taskId": taskID,
			})
			return nil
		}
	}
	same := func() bool { return token != "" && h.startToken(pid) == token }
	if err := act(r.Context(), *agent, same); err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

var errProcessChanged = apierr.NewAppError(http.StatusConflict, "The session's process changed in the meantime. Nothing was sent to it.")

func (h *ControlHandler) interrupt(ctx context.Context, agent sdk.Agent, same func() bool) error {
	if !same() {
		return errProcessChanged
	}
	_, err := h.manager.SendAnswerKeys(ctx, agent.PID, []string{escapeKey})
	if errors.Is(err, ErrNoAnswerChannel) {
		return apierr.NewAppError(http.StatusConflict, "Kontor can't type into this session. Press Esc in its terminal.")
	}
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, "Could not interrupt the session: "+err.Error())
	}
	return nil
}

func (h *ControlHandler) stop(_ context.Context, agent sdk.Agent, same func() bool) error {
	pid := agent.PID
	own := h.manager.OwnsLiveSession(pid)
	// On Linux the handle pins the process, so a pid reused after the check is not hit either.
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("agent control: find pid %d: %w", pid, err)
	}
	defer process.Release() //nolint:errcheck // only frees the handle
	if !same() {
		return errProcessChanged
	}
	if own {
		err = h.manager.TerminateSession(pid)
	} else {
		err = process.Signal(syscall.SIGTERM)
	}
	running := func() bool { return proc.IsPidAlive(pid) && same() }
	if err != nil && running() {
		return apierr.NewAppError(http.StatusBadGateway, "Could not stop the session: "+err.Error())
	}
	for deadline := time.Now().Add(h.grace); running(); time.Sleep(controlPoll) {
		if time.Now().After(deadline) {
			return apierr.NewAppError(http.StatusConflict,
				fmt.Sprintf("The session was asked to stop but is still running after %s. End it in its terminal.", h.grace))
		}
	}
	return nil
}
