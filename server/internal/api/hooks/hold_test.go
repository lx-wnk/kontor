package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

// session is a running Claude Code session as its files show it.
type session struct {
	t          *testing.T
	id         string
	pid        int
	dir        string
	entrypoint string
}

func newSession(t *testing.T, id string) *session {
	t.Helper()
	s := &session{t: t, id: id, pid: os.Getpid(), dir: filepath.Join(t.TempDir(), "claude"), entrypoint: "cli"}
	for _, d := range []string{"sessions", "projects/-work-project"} {
		if err := os.MkdirAll(filepath.Join(s.dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *session) recordPath() string {
	return filepath.Join(s.dir, "sessions", fmt.Sprintf("%d.json", s.pid))
}

func (s *session) transcript() string {
	return filepath.Join(s.dir, "projects/-work-project", s.id+".jsonl")
}

func (s *session) status(status string, at int64) {
	s.t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"pid": s.pid, "sessionId": s.id, "entrypoint": s.entrypoint, "status": status, "statusUpdatedAt": at,
	})
	// As Claude Code does, so that no reader sees half a record.
	tmp := s.recordPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Rename(tmp, s.recordPath()); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) prompt(command string) map[string]any {
	b := promptBody(s.id, "Bash", command)
	b["transcript_path"] = s.transcript()
	return b
}

// ask sends the hook's request and returns where its answer will arrive.
func ask(t *testing.T, h *Handler, body map[string]any) <-chan *httptest.ResponseRecorder {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post(t, h.PermissionRequest, "/api/hooks/permission", body, true) }()
	return done
}

func startSleeper(t *testing.T) *os.Process {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd.Process
}

func waitForHeld(t *testing.T, h *Handler, sessionID string, want int) {
	t.Helper()
	for range 400 {
		if held, _ := pendingOf(t, h, sessionID); len(held) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	held, _ := pendingOf(t, h, sessionID)
	t.Fatalf("%d prompts held, want %d", len(held), want)
}

func wantNoDecision(t *testing.T, done <-chan *httptest.ResponseRecorder) {
	t.Helper()
	select {
	case rec := <-done:
		if got := decisionOf(t, rec); got != nil {
			t.Fatalf("decision = %v, want none", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still held")
	}
}

func TestAPromptIsHeldAsLongAsItStandsInTheTerminal(t *testing.T) {
	h := newBridgeHandler(t)
	s := newSession(t, "s1")
	s.status("waiting", 1)
	done := ask(t, h, s.prompt("make"))
	waitForHeld(t, h, "s1", 1)

	select {
	case <-done:
		t.Fatal("released while the prompt still stood")
	case <-time.After(3 * h.permissions.shortHold):
	}

	if err := os.WriteFile(s.recordPath(), []byte(`{"pid":`), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * h.permissions.pollEvery)
	waitForHeld(t, h, "s1", 1) // half a record says nothing

	s.status("busy", 2)
	wantNoDecision(t, done)
	waitForHeld(t, h, "s1", 0)
}

func TestAHoldEndsWithItsPrompt(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *Handler, *session){
		"the next prompt is already open": func(_ *testing.T, _ *Handler, s *session) { s.status("waiting", 2) },
		"the session exits":               func(t *testing.T, _ *Handler, s *session) { _ = os.Remove(s.recordPath()) },
		"the window starts a new session": func(_ *testing.T, _ *Handler, s *session) { s.id = "s2"; s.status("waiting", 1); s.id = "s1" },
		"the turn ends": func(t *testing.T, h *Handler, _ *session) {
			post(t, h.Event, "/api/hooks/event", map[string]any{"session_id": "s1", "hook_event_name": "Stop"}, true)
		},
		"the call has run": func(t *testing.T, h *Handler, s *session) {
			b := s.prompt("make")
			b["hook_event_name"] = "PostToolUse"
			post(t, h.Event, "/api/hooks/event", b, true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newBridgeHandler(t)
			s := newSession(t, "s1")
			s.status("waiting", 1)
			done := ask(t, h, s.prompt("make"))
			waitForHeld(t, h, "s1", 1)
			h.permissions.noteTerminalPrompt("s1")
			time.Sleep(10 * h.permissions.pollEvery) // seen waiting
			end(t, h, s)
			wantNoDecision(t, done)
			if _, atTerminal := pendingOf(t, h, "s1"); atTerminal {
				t.Fatal("an answered prompt is still reported at the terminal")
			}
		})
	}
}

func TestAHoldEndsWhenTheSessionIsKilled(t *testing.T) {
	h := newBridgeHandler(t)
	s := newSession(t, "s1")
	proc := startSleeper(t)
	s.pid = proc.Pid
	s.status("waiting", 1)
	done := ask(t, h, s.prompt("make"))
	waitForHeld(t, h, "s1", 1)
	_ = proc.Kill()
	_, _ = proc.Wait()
	wantNoDecision(t, done)
}

// Esc in the terminal ends the hook, and with it the connection.
func TestAHoldEndsWhenTheHookHangsUp(t *testing.T) {
	h := newBridgeHandler(t)
	s := newSession(t, "s1")
	s.status("waiting", 1)
	ctx, hangUp := context.WithCancel(context.Background())
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- postContext(t, ctx, h.PermissionRequest, "/api/hooks/permission", s.prompt("make"), true)
	}()
	waitForHeld(t, h, "s1", 1)
	hangUp()
	wantNoDecision(t, done)
	waitForHeld(t, h, "s1", 0)
}

func TestOnlyATerminalPromptIsHeldLong(t *testing.T) {
	for name, change := range map[string]func(*session, map[string]any){
		"a subagent":             func(_ *session, b map[string]any) { b["agent_id"] = "a1" },
		"no status record":       func(s *session, _ map[string]any) { _ = os.Remove(s.recordPath()) },
		"a CLI without a status": func(s *session, _ map[string]any) { s.status("", 0) },
		"an editor's own prompt": func(s *session, _ map[string]any) { s.entrypoint = "claude-vscode"; s.status("waiting", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newBridgeHandler(t)
			s := newSession(t, "s1")
			s.status("waiting", 1)
			body := s.prompt("make")
			change(s, body)
			start := time.Now()
			rec := <-ask(t, h, body)
			if got := decisionOf(t, rec); got != nil {
				t.Fatalf("decision = %v", got)
			}
			if held := time.Since(start); held < h.permissions.shortHold || held > 10*h.permissions.shortHold {
				t.Fatalf("held for %s, want the short hold", held)
			}
		})
	}
}

// `claude -p` treats an unanswered prompt as refused; holding it only stalls the
// run. An SDK host answers its own prompts.
func TestHeadlessAndForeignRequestsAreNeverHeld(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = time.Minute
	h.SetQuestions(heldquestion.New(nil))
	headless := newSession(t, "s1")
	headless.entrypoint = "sdk-cli"
	headless.status("busy", 1)
	asking := newSession(t, "s2")
	asking.status("waiting", 1)

	preTool := asking.prompt("make")
	preTool["hook_event_name"] = "PreToolUse"
	plan := asking.prompt("")
	plan["tool_name"] = "ExitPlanMode"

	for name, body := range map[string]map[string]any{
		"claude -p": headless.prompt("make"), "a PreToolUse hook of an older install": preTool, "ExitPlanMode": plan,
	} {
		select {
		case rec := <-ask(t, h, body):
			if got := decisionOf(t, rec); got != nil {
				t.Errorf("%s: decision = %v", name, got)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s: held", name)
		}
	}
}

// Two parallel calls open two prompts, and the status stays "waiting", unchanged,
// until the last one is answered (measured with Claude Code 2.1.358).
func TestOfSeveralPromptsOnlyTheAnsweredOneGoes(t *testing.T) {
	h := newBridgeHandler(t)
	s := newSession(t, "s1")
	s.status("waiting", 1)
	write := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(s.transcript(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	use := func(id, command string) string {
		return fmt.Sprintf(`{"timestamp":%q,"message":{"content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":%q}}]}}`, time.Now().Format(time.RFC3339Nano), id, command)
	}
	result := func(id string) string {
		return fmt.Sprintf(`{"timestamp":%q,"message":{"content":[{"type":"tool_result","tool_use_id":%q}]}}`, time.Now().Format(time.RFC3339Nano), id)
	}
	// The same command ran earlier: its old result answers nothing.
	write(`{"timestamp":"2026-01-01T00:00:00Z","message":{"content":"text"}}`, use("t0", "second"), result("t0"))
	write(use("t1", "first"), use("t2", "second"))

	first := ask(t, h, s.prompt("first"))
	second := ask(t, h, s.prompt("second"))
	waitForHeld(t, h, "s1", 2)
	time.Sleep(10 * h.permissions.pollEvery)
	waitForHeld(t, h, "s1", 2)

	write(result("t1"))
	wantNoDecision(t, first)
	waitForHeld(t, h, "s1", 1)
	held, _ := pendingOf(t, h, "s1")
	if *held[0].Pattern != "second" {
		t.Fatalf("still held: %q, want the unanswered call", *held[0].Pattern)
	}
	post(t, h.PermissionRespond, "/respond", map[string]string{"id": held[0].ID, "decision": "allow"}, false)
	if got := decisionOf(t, <-second); got["behavior"] != "allow" {
		t.Fatalf("decision = %v", got)
	}
}

// The main session's turn can end while a background subagent still asks.
func TestAnEventEndsOnlyTheHoldsItIsAbout(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = time.Second
	body := promptBody("s1", "Bash", "make")
	body["agent_id"] = "a1"
	done := ask(t, h, body)
	waitForHeld(t, h, "s1", 1)

	other := promptBody("s1", "Bash", "make other")
	other["agent_id"], other["hook_event_name"] = "a1", "PostToolUse"
	for _, event := range []map[string]any{
		{"session_id": "s1", "hook_event_name": "Stop"},
		{"session_id": "s2", "hook_event_name": "SessionEnd"},
		{"session_id": "s1", "hook_event_name": "PreToolUse", "agent_id": "a1"},
		other,
	} {
		post(t, h.Event, "/api/hooks/event", event, true)
	}
	time.Sleep(20 * time.Millisecond)
	waitForHeld(t, h, "s1", 1)

	post(t, h.Event, "/api/hooks/event", map[string]any{"session_id": "s1", "hook_event_name": "SessionEnd"}, true)
	wantNoDecision(t, done)
}

func TestAQuestionAnsweredInTheTerminalGoes(t *testing.T) {
	h := newBridgeHandler(t)
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	s := newSession(t, "s1")
	s.status("waiting", 1)
	body := askBody("s1")
	body["transcript_path"] = s.transcript()
	done := ask(t, h, body)
	heldFor(t, b, "s1")
	time.Sleep(10 * h.permissions.pollEvery)
	s.status("busy", 2)
	wantNoDecision(t, done)
	if q := b.ForSession("s1"); q != nil {
		t.Fatalf("still offered: %+v", q)
	}
}

func TestHoldsAreCappedOverAllSessions(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = time.Second
	for i := range maxHolds {
		ask(t, h, promptBody(fmt.Sprintf("s%d", i), "Bash", "make"))
	}
	for i := range maxHolds {
		waitForHeld(t, h, fmt.Sprintf("s%d", i), 1)
	}
	start := time.Now()
	<-ask(t, h, promptBody("one-more", "Bash", "make"))
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("the request past the cap was held for %s", took)
	}
}

// Without the pairing secret no answer could be delivered, so none is offered.
func TestNothingIsHeldWithoutThePairingSecret(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = time.Minute
	h.SetPairer(nil)
	wantNoDecision(t, ask(t, h, promptBody("s1", "Bash", "make")))
}

func TestTheCompleteCallIsShown(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	command := "cat <<'E'\n" + strings.Repeat("line ä\n", 100) + "E\u202e"
	zeta, _ := json.Marshal(command)
	body := promptBody("s1", "mcp__files__write", "")
	body["tool_input"] = json.RawMessage(fmt.Sprintf(`{"zeta":%s,"alpha":{"mode":[1,2]},"big":%q}`, zeta, strings.Repeat("ß", maxInputRunes+7)))
	ask(t, h, body)
	waitForHeld(t, h, "s1", 1)
	held, _ := pendingOf(t, h, "s1")
	in := held[0].Input
	if len(in) != 3 || in[0].Name != "zeta" || in[1].Name != "alpha" || in[2].Name != "big" {
		t.Fatalf("input = %+v, want the fields in their own order", in)
	}
	if in[0].Value != strings.Replace(command, "\u202e", `\u{202e}`, 1) || in[0].Elided != 0 {
		t.Fatalf("command = %q (%d elided)", in[0].Value, in[0].Elided)
	}
	if want := "{\n  \"mode\": [\n    1,\n    2\n  ]\n}"; in[1].Value != want {
		t.Fatalf("object = %q", in[1].Value)
	}
	if utf8.RuneCountInString(in[2].Value) != maxInputRunes || in[2].Elided != 7 {
		t.Fatalf("a long value must be cut and say so: %d runes, %d elided", utf8.RuneCountInString(in[2].Value), in[2].Elided)
	}
	if held[0].CWD != testCWD {
		t.Fatalf("cwd = %q", held[0].CWD)
	}
}

// An invisible character changes which half of a command runs, so whoever decides
// has to see it, in every part of the card.
func TestHiddenCharactersAreShown(t *testing.T) {
	for name, tc := range map[string]struct{ sent, shown string }{
		"zero-width joiner":  {"tru\u200de || x", `tru\u{200d}e || x`},
		"variation selector": {"true\ufe0f || x", `true\u{fe0f} || x`},
		"bidi override":      {"a\u202eb", `a\u{202e}b`},
		"zero-width space":   {"a\u200bb", `a\u{200b}b`},
		"tag character":      {"a\U000e0041b", `a\u{e0041}b`},
		"control character":  {"a\x08b\rc", `a\u{8}b\u{d}c`},
		"no-break space":     {"true\u00a0|| x", `true\u{a0}|| x`},
		"filler":             {"true\u3164|| x", `true\u{3164}|| x`},
	} {
		t.Run(name, func(t *testing.T) {
			h := newBridgeHandler(t)
			h.permissions.shortHold = 3 * time.Second
			body := promptBody("s1", "mcp__x__"+tc.sent, "")
			body["cwd"] = "/work/" + tc.sent
			input, _ := json.Marshal(map[string]any{"key" + tc.sent: tc.sent})
			body["tool_input"] = json.RawMessage(input)
			ask(t, h, body)
			waitForHeld(t, h, "s1", 1)
			held, _ := pendingOf(t, h, "s1")
			got := held[0]
			if got.Tool != "mcp__x__"+tc.shown || got.CWD != "/work/"+tc.shown ||
				got.Input[0].Name != "key"+tc.shown || got.Input[0].Value != tc.shown {
				t.Fatalf("tool %q, folder %q, field %q = %q; want %q in each", got.Tool, got.CWD, got.Input[0].Name, got.Input[0].Value, tc.shown)
			}
			if !got.Hidden {
				t.Fatal("the card is not told that the call contains hidden characters")
			}
		})
	}
}

// What cannot be shown whole is not offered.
func TestAnOversizedFolderOrToolNameIsLeftToTheTerminal(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	long := promptBody("s1", "Bash", "ls")
	long["cwd"] = "/" + strings.Repeat("d", maxNameRunes)
	tool := promptBody("s1", strings.Repeat("t", maxNameRunes+1), "ls")
	for _, body := range []map[string]any{long, tool} {
		select {
		case <-ask(t, h, body):
		case <-time.After(time.Second):
			t.Fatal("held")
		}
	}
}
