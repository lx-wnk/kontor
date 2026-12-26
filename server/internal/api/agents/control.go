package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/claudeconfig"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

const (
	// escapeKey is the key that ends a turn in Claude Code and keeps the session.
	escapeKey = "\x1b"
	// controlGrace is how long a stopped session may take to exit on SIGTERM.
	controlGrace = 5 * time.Second
	controlPoll  = 50 * time.Millisecond
	// inputSettle gives Claude Code time to draw the prompt it puts back.
	inputSettle = 150 * time.Millisecond
	// clearInputGap keeps the clearInputKeys apart.
	clearInputGap = 50 * time.Millisecond
	// interruptTimeout bounds what goes on after the client has left.
	interruptTimeout = 15 * time.Second
)

// clearInputKeys empties Claude Code's input box, does nothing in an empty one,
// and Ctrl+Y brings the text back. One Ctrl+U deletes one line or one line break,
// so this covers 50 lines. Claude Code drops more than about 60 that arrive
// together as a paste, hence the small groups and clearInputGap.
var clearInputKeys = func() []string {
	lines := strings.Repeat("\x15", 20)
	return []string{lines, lines, lines, lines, lines, "\x0b"} // Ctrl+K: what is behind the cursor
}()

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
	// interrupting holds a *sync.Mutex per pid: one Escape finishes before the
	// next for the same session is considered.
	interrupting sync.Map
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
// session's terminal and empties the input box once the turn has ended.
func (h *ControlHandler) Interrupt(w http.ResponseWriter, r *http.Request) error {
	return h.control(w, r, h.interrupt)
}

// Stop handles POST /api/agents/{pid}/stop: it asks the session's process to end
// and answers once it is gone. It never sends more than SIGTERM.
func (h *ControlHandler) Stop(w http.ResponseWriter, r *http.Request) error {
	return h.control(w, r, h.stop)
}

// target is the process a request acts on.
type target struct {
	agent sdk.Agent
	// session is what the process itself says about its session, read now.
	session func() (parser.PidSession, bool)
	// sameProcess reports whether the pid still names the process the scan saw.
	sameProcess func() bool
}

// confirmed reports whether the process is still the one the scan saw and itself
// says that it runs the session. The scan's own pairing is a guess when several
// processes share a folder. Ask it right before touching the process.
func (t target) confirmed() bool {
	own, ok := t.session()
	return ok && own.SessionID == t.agent.SessionID && t.sameProcess()
}

// control resolves the session named in the body and runs act on it. The pid in
// the path only says which process the client saw: act runs when a scan made now
// finds that session in that process.
func (h *ControlHandler) control(w http.ResponseWriter, r *http.Request, act func(context.Context, target) error) error {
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
	t := target{
		agent: *agent,
		session: func() (parser.PidSession, bool) {
			return parser.OwnSession(pid, claudeconfig.SessionDir(agent.ClaudeConfigDir, agent.ClaudeConfigDirKnown))
		},
		sameProcess: func() bool { return token != "" && h.startToken(pid) == token },
	}
	if agent.InternalProcess {
		// Its background service would start a signalled session again.
		if own, _ := t.session(); own.JobID != "" {
			return apierr.NewAppError(http.StatusConflict, "This is a background session. End it with: claude stop "+own.JobID)
		}
	}
	if agent.Provider != sdk.ProviderClaude || agent.InternalProcess {
		return apierr.NewAppError(http.StatusConflict, "Kontor can only control Claude sessions.")
	}
	if !t.confirmed() {
		return errUnconfirmed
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
	if err := act(r.Context(), t); err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

var errUnconfirmed = apierr.NewAppError(http.StatusConflict,
	"Kontor can't tell for sure that this process runs this session, so it sent nothing. Use the session's terminal.")

// turnOver reports whether status says that no turn runs. With "shell" only a
// command the turn left in the background still does.
func turnOver(status string) bool { return status == "idle" || status == "shell" }

func (h *ControlHandler) interrupt(ctx context.Context, t target) error {
	pid := t.agent.PID
	lock, _ := h.interrupting.LoadOrStore(pid, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	// A client that leaves after the Escape must not leave the prompt in the input box.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptTimeout)
	defer cancel()
	errNoChannel := apierr.NewAppError(http.StatusConflict, "Kontor can't type into this session. Press Esc in its terminal.")
	if namesTmuxPane(pid) && !bridgeConfirmsParent(pid) {
		return errNoChannel // a crashed bridge's file: the pane may be another session's by now
	}
	before, _ := t.session()
	if turnOver(before.Status) || before.Status == "" && !t.agent.Working {
		// Escape on an idle session opens Claude Code's Rewind menu.
		return apierr.NewAppError(http.StatusConflict, "This session is not working, so there is nothing to interrupt.")
	}
	if !t.confirmed() {
		return errUnconfirmed
	}
	_, err := h.manager.SendAnswerKeys(ctx, pid, []string{escapeKey})
	if errors.Is(err, ErrNoAnswerChannel) {
		return errNoChannel
	}
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, "Could not interrupt the session: "+err.Error())
	}
	if before.Status == "" {
		return nil // an older Claude Code, which does not report when its turn ends
	}

	errEnded := apierr.NewAppError(http.StatusConflict, "The session ended while Kontor was interrupting it.")
	alive := func() bool { return proc.IsPidAlive(pid) && t.sameProcess() }
	after := before
	for deadline := time.Now().Add(h.grace); after.Status == before.Status && after.StatusUpdatedAt == before.StatusUpdatedAt; {
		if time.Now().After(deadline) {
			return apierr.NewAppError(http.StatusConflict, "Esc was sent, but the session is still working. Interrupt it again, or look at its terminal: "+
				"if the turn ends later, your prompt may be back in the input box and would go along with your next message.")
		}
		time.Sleep(controlPoll)
		if !alive() {
			return errEnded
		}
		if now, _ := t.session(); now.Status != "" { // not while the record is being written
			after = now
		}
	}
	if !turnOver(after.Status) {
		return nil // a message queued in the terminal has started the next turn
	}
	// A prompt Claude had not answered yet is back in the input box, and the next
	// message from Kontor would be sent along with it.
	time.Sleep(inputSettle)
	if !alive() {
		return errEnded
	}
	if !t.confirmed() {
		return nil // it moved on to another session, say with /clear
	}
	for i, keys := range clearInputKeys {
		if i > 0 {
			time.Sleep(clearInputGap)
		}
		if _, err := h.manager.SendAnswerKeys(ctx, pid, []string{keys}); err != nil {
			return apierr.NewAppError(http.StatusBadGateway, "The turn was interrupted, but its prompt may still be in the session's input box: "+err.Error())
		}
	}
	return nil
}

func (h *ControlHandler) stop(_ context.Context, t target) error {
	pid := t.agent.PID
	own := h.manager.OwnsLiveSession(pid)
	// On Linux the handle pins the process, so a pid reused after the check is not hit either.
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("agent control: find pid %d: %w", pid, err)
	}
	defer process.Release() //nolint:errcheck // only frees the handle
	if !t.confirmed() {
		return errUnconfirmed
	}
	if own {
		err = terminateGroup(pid)
	} else {
		err = process.Signal(syscall.SIGTERM)
	}
	running := func() bool { return proc.IsPidAlive(pid) && t.sameProcess() }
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
