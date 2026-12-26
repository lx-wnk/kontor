package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/parser"
)

const (
	// shortHold is how long a prompt is held when nothing shows whether it is
	// still open: a background subagent, whose terminal prompt waits for the
	// hook, or a Claude Code too old to write its status.
	shortHold = 25 * time.Second

	// longHold is how long a prompt that stands in a terminal is held. It stays
	// under the hook script's curl --max-time (590s), which stays under the hook
	// `timeout` written into settings (600s, internal/hookinstall/hookinstall.go).
	longHold = 580 * time.Second

	// promptPollInterval is how often a held session's status record is read.
	promptPollInterval = 500 * time.Millisecond

	// maxHoldsPerSession and maxHolds cap concurrent holds. Past them the answer
	// is "no decision", so the overflow degrades to a terminal prompt.
	maxHoldsPerSession = 8
	maxHolds           = 64

	// transcriptTailBytes is how much of a transcript is searched for the result
	// of a call that was answered while another prompt is still open.
	transcriptTailBytes = 512 * 1024
)

var (
	errPromptGone = errors.New("the prompt was answered or cancelled in the terminal")
	errHoldLapsed = errors.New("nobody answered in time")
)

// promptHold is one permission prompt, AskUserQuestion included, kept open for
// an answer from the browser.
type promptHold struct {
	sessionID  string
	agentID    string // set for a subagent's prompt
	tool       string
	input      any // decoded tool input, for comparison
	argument   string
	transcript string
	since      time.Time
	record     sessionRecord
	cancel     context.CancelCauseFunc
}

// sessionRecord locates the status file Claude Code keeps for a running session.
type sessionRecord struct {
	pid   int
	dir   string
	alive bool // the pid is visible from here; not so inside a container
}

func (r sessionRecord) read() (*parser.PidSession, bool) {
	return parser.ReadPidSession(r.pid, []string{r.dir})
}

func (r sessionRecord) exists() bool {
	_, err := os.Stat(filepath.Join(r.dir, "sessions", strconv.Itoa(r.pid)+".json"))
	return err == nil
}

// configDirs lists where a session's status record can be: the config dir its
// transcript lies in, then the known ones.
func configDirs(transcript string) []string {
	dirs := parser.AllClaudeConfigDirs()
	// <config dir>/projects/<project>/<session>.jsonl
	if projects := filepath.Dir(filepath.Dir(transcript)); filepath.Base(projects) == "projects" {
		dirs = append([]string{filepath.Dir(projects)}, dirs...)
	}
	return dirs
}

// findSessionRecord returns the newest status record that names sessionID,
// preferring one whose process runs: a crashed session leaves its file behind.
func findSessionRecord(sessionID string, dirs []string) (sessionRecord, *parser.PidSession, bool) {
	var best sessionRecord
	var bestSession *parser.PidSession
	for _, dir := range dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "sessions", "*.json"))
		for _, f := range files {
			pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
			if err != nil {
				continue
			}
			rec := sessionRecord{pid: pid, dir: dir, alive: pidExists(pid)}
			ps, ok := rec.read()
			if !ok || ps.SessionID != sessionID {
				continue
			}
			if bestSession == nil || (rec.alive && !best.alive) ||
				(rec.alive == best.alive && ps.StatusUpdatedAt > bestSession.StatusUpdatedAt) {
				best, bestSession = rec, ps
			}
		}
	}
	return best, bestSession, bestSession != nil
}

func pidExists(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// openHold registers a prompt and returns a context that ends when the prompt
// does. ok is false when it must not be held at all.
func (b *HookEnforcer) openHold(ctx context.Context, p permissionPayload) (context.Context, *promptHold, bool) {
	h := &promptHold{
		sessionID:  p.SessionID,
		agentID:    p.AgentID,
		tool:       p.ToolName,
		argument:   argumentOf(p),
		transcript: p.TranscriptPath,
		since:      time.Now(),
	}
	_ = json.Unmarshal(p.ToolInput, &h.input)
	rec, session, found := findSessionRecord(p.SessionID, configDirs(p.TranscriptPath))
	if found {
		h.record = rec
		// `claude -p` and SDK hosts have no terminal prompt: one treats no answer
		// as a refusal, the other asks its own host. Holding only delays both.
		if strings.HasPrefix(session.Entrypoint, "sdk-") {
			return nil, nil, false
		}
	}

	b.mu.Lock()
	sameSession := 0
	for other := range b.holds {
		if other.sessionID == p.SessionID {
			sameSession++
		}
	}
	if sameSession >= maxHoldsPerSession || len(b.holds) >= maxHolds {
		b.mu.Unlock()
		return nil, nil, false
	}
	ctx, h.cancel = context.WithCancelCause(ctx)
	b.holds[h] = struct{}{}
	// A notice still there is about an earlier prompt.
	delete(b.notices, p.SessionID)
	b.mu.Unlock()

	go b.watch(ctx, h, found)
	return ctx, h, true
}

// closeHold forgets a hold and settles what is known about the terminal.
func (b *HookEnforcer) closeHold(ctx context.Context, h *promptHold) {
	cause := context.Cause(ctx)
	h.cancel(nil)
	b.mu.Lock()
	delete(b.holds, h)
	if errors.Is(cause, errHoldLapsed) {
		// The terminal prompt still stands. The Notification for it has either
		// arrived during the hold or follows shortly.
		call := lapse{at: b.nowFn(), tool: h.tool, argument: h.argument}
		if n, ok := b.notices[h.sessionID]; ok {
			n.tool, n.argument = call.tool, call.argument
			b.notices[h.sessionID] = n
		} else {
			b.lapsed[h.sessionID] = call
		}
	} else if !b.holdsAnotherLocked(h) {
		// Answered, here or there: no prompt is left to report.
		delete(b.notices, h.sessionID)
	}
	b.mu.Unlock()
	b.changed()
}

func (b *HookEnforcer) holdsAnotherLocked(h *promptHold) bool {
	for other := range b.holds {
		if other != h && other.sessionID == h.sessionID {
			return true
		}
	}
	return false
}

// watch ends a hold once its prompt is gone. Answering "Yes" in the terminal
// sends the hook no signal, so the session's own status record is what tells.
func (b *HookEnforcer) watch(ctx context.Context, h *promptHold, found bool) {
	ticker := time.NewTicker(b.pollEvery)
	defer ticker.Stop()
	lapse := time.NewTimer(b.shortHold)
	defer lapse.Stop()

	var seenWaiting bool
	var waitingSince int64
	var transcriptSize int64
	for {
		// Of two terminals with this session, the one that asks says so within moments.
		if !found || !seenWaiting {
			h.record, _, found = findSessionRecord(h.sessionID, configDirs(h.transcript))
		}
		if found {
			rec, ok := h.record.read()
			switch {
			case !ok:
				// Unreadable can also mean half written.
				if !h.record.exists() {
					h.cancel(errPromptGone)
					return
				}
			case rec.SessionID != h.sessionID, h.record.alive && !pidExists(h.record.pid):
				h.cancel(errPromptGone)
				return
			case rec.Status != "waiting":
				// Before the first "waiting" the record is merely a moment behind.
				if seenWaiting {
					h.cancel(errPromptGone)
					return
				}
			case !seenWaiting:
				seenWaiting, waitingSince = true, rec.StatusUpdatedAt
				if rec.Entrypoint == "cli" && h.agentID == "" {
					lapse.Reset(b.longHold - time.Since(h.since))
				}
			case rec.StatusUpdatedAt != waitingSince:
				// Answered, and the next prompt opened between two reads.
				h.cancel(errPromptGone)
				return
			}
		}
		// With several prompts open the status stays "waiting" until the last one
		// is answered; the transcript shows which calls went ahead.
		b.mu.Lock()
		several := b.holdsAnotherLocked(h)
		b.mu.Unlock()
		if several && h.answeredInTranscript(&transcriptSize) {
			h.cancel(errPromptGone)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-lapse.C:
			h.cancel(errHoldLapsed)
			return
		case <-ticker.C:
		}
	}
}

// sessionEvent ends the holds a later hook event of the same session proves
// answered. Kontor installs no such hook; users forward them on their own.
func (b *HookEnforcer) sessionEvent(event string, p permissionPayload) {
	var input any
	_ = json.Unmarshal(p.ToolInput, &input)
	b.mu.Lock()
	defer b.mu.Unlock()
	for h := range b.holds {
		if h.sessionID != p.SessionID {
			continue
		}
		switch event {
		case "SessionEnd":
		case "Stop", "Interrupt", "PostToolBatch":
			// The main session's turn ends while a background subagent still asks.
			if h.agentID != p.AgentID {
				continue
			}
		case "PostToolUse", "PostToolUseFailure":
			if h.agentID != p.AgentID || h.tool != p.ToolName || !reflect.DeepEqual(h.input, input) {
				continue
			}
		default:
			return
		}
		h.cancel(errPromptGone)
	}
}

// answeredInTranscript reports whether this very call has a result that is newer
// than the hold. size remembers how long the file was, to read it only when it
// grew.
func (h *promptHold) answeredInTranscript(size *int64) bool {
	// The path comes from the hook payload; only the session's own transcript is
	// ever opened.
	if filepath.Base(h.transcript) != h.sessionID+".jsonl" {
		return false
	}
	f, err := os.Open(h.transcript)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == *size {
		return false
	}
	*size = info.Size()
	tail, err := io.ReadAll(io.NewSectionReader(f, max(0, *size-transcriptTailBytes), transcriptTailBytes))
	if err != nil {
		return false
	}
	calls := map[string]bool{}
	for _, line := range bytes.Split(tail, []byte("\n")) {
		var entry struct {
			Timestamp time.Time `json:"timestamp"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		var blocks []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			Name      string `json:"name"`
			Input     any    `json:"input"`
			ToolUseID string `json:"tool_use_id"`
		}
		if json.Unmarshal(line, &entry) != nil || json.Unmarshal(entry.Message.Content, &blocks) != nil {
			continue
		}
		for _, block := range blocks {
			switch {
			case block.Type == "tool_use" && block.Name == h.tool && reflect.DeepEqual(block.Input, h.input):
				calls[block.ID] = true
			case block.Type == "tool_result" && calls[block.ToolUseID] && entry.Timestamp.After(h.since):
				return true
			}
		}
	}
	return false
}
