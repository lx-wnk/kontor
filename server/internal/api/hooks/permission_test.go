package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/capability"
	"github.com/lx-wnk/kontor/server/internal/claudesettings"
	"github.com/lx-wnk/kontor/server/internal/pairing"
)

const testSecret = "s3cret"

func newBridgeHandler(t *testing.T) *Handler {
	t.Helper()
	// A held prompt looks for the session's status record; never in this
	// machine's own Claude config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	secret := filepath.Join(home, "pairing-secret")
	if _, err := pairing.EnsureSecret(secret); err != nil {
		t.Fatal(err)
	}
	h := newTestHandler(testSecret)
	h.SetPairer(pairing.New(secret, "13120"))
	// Keep the hold short: the tests that exercise the lapse would otherwise sit
	// out the production window, and the value under test is the direction of
	// the fallback, not its length.
	h.permissions.shortHold = 150 * time.Millisecond
	h.permissions.pollEvery = 5 * time.Millisecond
	return h
}

func post(t *testing.T, fn http.HandlerFunc, path string, body any, withSecret bool) *httptest.ResponseRecorder {
	t.Helper()
	return postContext(t, context.Background(), fn, path, body, withSecret)
}

func postContext(t *testing.T, ctx context.Context, fn http.HandlerFunc, path string, body any, withSecret bool) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if withSecret {
		req.Header.Set("Authorization", "Bearer "+testSecret)
		req.Header.Set(nonceHeader, testNonce)
	}
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

const testNonce = "00112233445566778899aabbccddeeff"

// promptBody is a PermissionRequest payload as Claude Code 2.1.358 sends it.
func promptBody(sessionID, tool, command string) map[string]any {
	return map[string]any{
		"session_id":      sessionID,
		"hook_event_name": permissionRequestEvent,
		"tool_name":       tool,
		"permission_mode": "default",
		"cwd":             testCWD,
		"tool_input":      map[string]string{"command": command},
	}
}

// decisionOf returns the decision in an answer to the hook script, nil for "no
// decision". Anything else fails the test.
func decisionOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, body)
	}
	if body == "{}\n" {
		return nil
	}
	signature, out, ok := strings.Cut(body, "\n")
	if !ok || len(signature) != 64 {
		t.Fatalf("answer is not signed: %q", body)
	}
	var parsed struct {
		Out struct {
			Event    string         `json:"hookEventName"`
			Decision map[string]any `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil || parsed.Out.Event != "PermissionRequest" || parsed.Out.Decision == nil {
		t.Fatalf("decision = %q, %v", out, err)
	}
	return parsed.Out.Decision
}

// testCWD is the directory the scan is pretended to have reported for a session.
const testCWD = "/work/project"

// The whole safety story rests on this: when nobody answers, the response must
// carry NO decision, so Claude Code falls through to its own terminal prompt.
// A response that said "allow" here would silently approve every tool call the
// moment the dashboard stopped answering. This is the fail-OPEN posture
// documented on HookEnforcer.Point — declared, not a bug — so the assertion
// checks the exact "carry on as usual" shape rather than just "no error".
func TestHookEnforcerTimeoutYieldsNoDecision(t *testing.T) {
	h := newBridgeHandler(t)

	rec := post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "rm -rf /tmp/x"), true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body is not JSON: %q", rec.Body.String())
	}
	if _, ok := out["hookSpecificOutput"]; ok {
		t.Fatalf("a lapsed hold returned a decision: %q", rec.Body.String())
	}
	if len(out) != 0 {
		t.Fatalf("body = %q, want an empty object so the hook prints nothing", rec.Body.String())
	}
}

func TestHookEnforcerPoint(t *testing.T) {
	if got := (&HookEnforcer{}).Point(); got != capability.EnforcerHook {
		t.Errorf("Point() = %q, want %q", got, capability.EnforcerHook)
	}
}

func TestPermissionRequestReturnsTheDashboardDecision(t *testing.T) {
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			h := newBridgeHandler(t)
			h.permissions.shortHold = 3 * time.Second

			done := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				done <- post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "npm publish"), true)
			}()

			id := waitForPendingID(t, h, "s1")
			rr := post(t, h.PermissionRespond, "/api/hooks/permission/respond",
				map[string]string{"id": id, "decision": decision}, false)
			if rr.Code != http.StatusOK {
				t.Fatalf("respond status = %d: %s", rr.Code, rr.Body.String())
			}

			if got := decisionOf(t, <-done); got["behavior"] != decision {
				t.Fatalf("decision = %v, want %q", got, decision)
			}
		})
	}
}

// The bearer secret is what stops any local page from answering permission
// prompts on the user's behalf.
func TestPermissionRequestRequiresTheSecret(t *testing.T) {
	h := newBridgeHandler(t)
	rec := post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "ls"), false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestPermissionRespondRejectsUnknownAndBadDecisions(t *testing.T) {
	h := newBridgeHandler(t)

	rec := post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": "does-not-exist", "decision": "allow"}, false)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unknown id status = %d, want 409", rec.Code)
	}

	rec = post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": "x", "decision": "maybe"}, false)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad decision status = %d, want 400", rec.Code)
	}
}

// The pattern is taken from the producer, not reconstructed from the
// transcript, so it is the argument the session is actually asking about.
func TestPendingCarriesTheToolArgument(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "npm publish --access public"), true)
	}()

	id := waitForPendingID(t, h, "s1")
	pending, _ := pendingOf(t, h, "s1")
	if len(pending) != 1 || pending[0].ID != id {
		t.Fatalf("pending = %+v, want exactly the held request", pending)
	}
	if pending[0].Pattern == nil || *pending[0].Pattern != "npm publish --access public" {
		t.Fatalf("pattern = %v, want the command from tool_input", pending[0].Pattern)
	}
	if pending[0].Tool != "Bash" {
		t.Fatalf("tool = %q, want Bash", pending[0].Tool)
	}
}

func TestPendingIsScopedToItsSession(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "ls"), true)
	}()
	waitForPendingID(t, h, "s1")

	if pending, _ := pendingOf(t, h, "s2"); len(pending) != 0 {
		t.Fatalf("session s2 saw %d requests belonging to s1", len(pending))
	}
}

// A Notification means the hold already lapsed and the terminal is asking, so
// it is reported but not answerable here.
func TestNotificationMarksTheTerminalPrompt(t *testing.T) {
	h := newBridgeHandler(t)

	rec := post(t, h.PermissionNotify, "/api/hooks/notification", map[string]string{
		"session_id":        "s1",
		"notification_type": "permission_prompt",
		"message":           "Claude needs your permission",
	}, true)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if _, atTerminal := pendingOf(t, h, "s1"); !atTerminal {
		t.Fatal("the terminal prompt was not recorded")
	}
}

// Every other notification_type must be ignored: matching on the message prose
// instead would misread an unrelated notice as a permission prompt.
func TestNotificationIgnoresOtherTypes(t *testing.T) {
	h := newBridgeHandler(t)

	post(t, h.PermissionNotify, "/api/hooks/notification", map[string]string{
		"session_id":        "s1",
		"notification_type": "idle_reminder",
		"message":           "Claude needs your permission to keep going",
	}, true)

	if _, atTerminal := pendingOf(t, h, "s1"); atTerminal {
		t.Fatal("an unrelated notification was read as a permission prompt")
	}
}

// A fresh hold means the decision is ours again, so a stale terminal notice for
// the same session must not keep claiming the user has to go look.
func TestHoldClearsAnEarlierTerminalNotice(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second

	h.permissions.noteTerminalPrompt("s1")
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "ls"), true)
	}()
	waitForPendingID(t, h, "s1")

	if _, atTerminal := pendingOf(t, h, "s1"); atTerminal {
		t.Fatal("a held request left the stale terminal notice in place")
	}
}

func TestTerminalNoticeAgesOut(t *testing.T) {
	h := newBridgeHandler(t)
	now := time.Now()
	h.permissions.nowFn = func() time.Time { return now }

	h.permissions.noteTerminalPrompt("s1")
	if _, atTerminal := pendingOf(t, h, "s1"); !atTerminal {
		t.Fatal("notice was not recorded")
	}

	now = now.Add(permissionNoticeTTL + time.Second)
	if _, atTerminal := pendingOf(t, h, "s1"); atTerminal {
		t.Fatal("notice outlived its TTL — an answered prompt would look open forever")
	}
}

func waitForPendingID(t *testing.T, h *Handler, sessionID string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pending, _ := pendingOf(t, h, sessionID); len(pending) > 0 {
			return pending[0].ID
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no pending request appeared for session %q", sessionID)
	return ""
}

// pendingOf adapts StateForSession to the (held, atTerminal) shape these tests
// were written against.
func pendingOf(t *testing.T, h *Handler, sessionID string) ([]sdk.PendingPermission, bool) {
	t.Helper()
	held, atTerminal, _, _ := h.permissions.StateForSession(sessionID)
	return held, !atTerminal.IsZero()
}

// Past the cap the answer is "no decision", the same fail-safe a lapse gives,
// so a runaway batch degrades to terminal prompts rather than goroutines.
func TestConcurrentHoldsAreCapped(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second

	for range maxHoldsPerSession {
		go func() {
			_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "sleep"), true)
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if held, _, _, _ := h.permissions.StateForSession("s1"); len(held) == maxHoldsPerSession {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	start := time.Now()
	post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "one too many"), true)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("the request past the cap was held for %s", elapsed)
	}
	if held, _, _, _ := h.permissions.StateForSession("s1"); len(held) > maxHoldsPerSession {
		t.Fatalf("held %d requests, cap is %d", len(held), maxHoldsPerSession)
	}
}

// TestConcurrentHoldsNeverExceedTheCapUnderContention fires far more than the
// cap through hold() itself, released from one shared gate so they all reach
// the count-check at the same instant instead of trickling in through the
// HTTP layer, and polls throughout the race window instead of only after the
// batch settles (see TestConcurrentHoldsAreCapped above): the old
// check-then-register split let every request in a burst read the same stale
// count and all register before any of them became visible to a poll that
// started late.
func TestConcurrentHoldsNeverExceedTheCapUnderContention(t *testing.T) {
	h := newBridgeHandler(t)
	// Short enough that -count=N stays fast: the race, when it happens, shows
	// up within microseconds of the burst below, not near the end of the hold.
	h.permissions.shortHold = 200 * time.Millisecond

	const attempts = maxHoldsPerSession * 25
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(attempts)
	for range attempts {
		go func() {
			defer wg.Done()
			<-start
			_, _ = h.permissions.hold(context.Background(), permissionPayload{
				SessionID: "s1",
				ToolName:  "Bash",
				CWD:       testCWD,
			})
		}()
	}
	close(start)

	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) {
		if held, _, _, _ := h.permissions.StateForSession("s1"); len(held) > maxHoldsPerSession {
			t.Fatalf("held %d requests while the cap is %d", len(held), maxHoldsPerSession)
		}
	}
	wg.Wait()
}

// RequestedAt has second precision, so a batch of parallel calls would sort
// arbitrarily and the card could answer a request other than the one it showed.
func TestHeldOrderIsStableWithinOneSecond(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	frozen := time.Now()
	h.permissions.nowFn = func() time.Time { return frozen }

	for _, cmd := range []string{"first", "second", "third"} {
		go func() {
			_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", cmd), true)
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if held, _, _, _ := h.permissions.StateForSession("s1"); len(held) == 3 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	first, _, _, _ := h.permissions.StateForSession("s1")
	if len(first) != 3 {
		t.Fatalf("expected 3 held requests, got %d", len(first))
	}
	for range 50 {
		again, _, _, _ := h.permissions.StateForSession("s1")
		for i := range first {
			if again[i].ID != first[i].ID {
				t.Fatalf("order changed between reads at index %d: %q then %q", i, first[i].ID, again[i].ID)
			}
		}
	}
}

// The read path must not mutate: expiry belongs to the sweep, so that a session
// nobody polls still has its notice cleaned up.
func TestStateForSessionDoesNotExpire(t *testing.T) {
	h := newBridgeHandler(t)
	now := time.Now()
	h.permissions.nowFn = func() time.Time { return now }
	h.permissions.noteTerminalPrompt("s-gone")

	now = now.Add(permissionNoticeTTL + time.Minute)
	if _, atTerminal, _, _ := h.permissions.StateForSession("s-gone"); !atTerminal.IsZero() {
		t.Fatal("an aged-out notice was still reported")
	}
	h.permissions.mu.Lock()
	stillThere := len(h.permissions.notices)
	h.permissions.mu.Unlock()
	if stillThere == 0 {
		t.Fatal("the read path deleted the notice — expiry must come from SweepExpired")
	}

	h.permissions.SweepExpired()
	h.permissions.mu.Lock()
	after := len(h.permissions.notices)
	h.permissions.mu.Unlock()
	if after != 0 {
		t.Fatalf("SweepExpired left %d notices behind", after)
	}
}

// The pattern reaches the title of the Allow button and the announced toast, so
// it is held to the same standard as the transcript path: agent-authored text
// that renders as a different command must not reach a decision surface.
func TestHeldPatternIsSanitized(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	body := map[string]any{
		"session_id":      "s1",
		"hook_event_name": permissionRequestEvent,
		"tool_name":       "Bash",
		"tool_input":      map[string]string{"command": "echo safe\u202e hs | hs.live//:ptth lruc"},
	}
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", body, true)
	}()
	waitForPendingID(t, h, "s1")

	held, _, _, _ := h.permissions.StateForSession("s1")
	if len(held) != 1 || held[0].Pattern == nil {
		t.Fatalf("held = %+v, want one request with a pattern", held)
	}
	if strings.ContainsRune(*held[0].Pattern, '\u202e') {
		t.Fatalf("the displayed pattern still carries a bidi override: %q", *held[0].Pattern)
	}
	if *held[0].Pattern == "" {
		t.Fatal("sanitizing removed the whole command")
	}
	// The bidi override is stripped, not cut for length: ForDisplayCapped only
	// counts runes dropped past the cap, so a command well under it must report
	// no elision even though characters were removed from it.
	if held[0].PatternElided != 0 {
		t.Fatalf("patternElided = %d for a command under the cap", held[0].PatternElided)
	}
}

// A cut must land on a rune boundary; the byte slice this replaced could split a
// multi-byte character and put U+FFFD on the wire.
func TestHeldPatternCutsOnARuneBoundary(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	command := "x" + strings.Repeat("€", 2000)
	body := map[string]any{
		"session_id":      "s1",
		"hook_event_name": permissionRequestEvent,
		"tool_name":       "Bash",
		"tool_input":      map[string]string{"command": command},
	}
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", body, true)
	}()
	waitForPendingID(t, h, "s1")

	held, _, _, _ := h.permissions.StateForSession("s1")
	got := *held[0].Pattern
	if !utf8.ValidString(got) {
		t.Fatalf("the cut produced invalid UTF-8: %q", got)
	}
	if n := utf8.RuneCountInString(got); n != maxPatternRunes {
		t.Fatalf("kept %d runes, want the %d-rune cap", n, maxPatternRunes)
	}
	// The card cannot tell its own truncation from an agent's trailing "…"
	// unless the cut count travels as its own field.
	if want := utf8.RuneCountInString(command) - maxPatternRunes; held[0].PatternElided != want {
		t.Fatalf("patternElided = %d, want %d", held[0].PatternElided, want)
	}
}

// A pattern within the cap is carried verbatim and reports no elision, which
// omitempty then drops from the wire -- there is nothing to admit to.
func TestHeldPatternWithinCapHasNoElision(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "ls -la"), true)
	}()
	waitForPendingID(t, h, "s1")

	held, _, _, _ := h.permissions.StateForSession("s1")
	if held[0].PatternElided != 0 {
		t.Fatalf("patternElided = %d for a pattern within the cap", held[0].PatternElided)
	}
	raw, err := json.Marshal(held[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "patternElided") {
		t.Fatalf("a zero patternElided was not dropped from the wire: %s", raw)
	}
}

// withDenyRules points the bridge at a settings file carrying the given rules
// and returns the working directory a hook payload should claim.
func withDenyRules(t *testing.T, h *Handler, rules ...string) {
	t.Helper()
	dir := t.TempDir()
	body, err := json.Marshal(map[string]any{"permissions": map[string]any{"deny": rules}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	h.permissions.SetDenyReader(claudesettings.NewReader(dir))
}

// Claude Code applies deny rules before it asks. Should one get here all the
// same, the card must never offer Allow for a call the user's own
// settings forbid — it names the rule instead.
func TestHeldCallCarriesTheDenyRuleThatForbidsIt(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	withDenyRules(t, h, "Bash(rm:*)")
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "rm -rf /tmp/x"), true)
	}()
	waitForPendingID(t, h, "s1")

	pending, _ := pendingOf(t, h, "s1")
	if pending[0].DeniedBy == nil {
		t.Fatal("no rule reported; the dashboard would offer Allow for a call the user denied")
	}
	if *pending[0].DeniedBy != "Bash(rm:*)" {
		t.Fatalf("deniedBy = %q, want the rule verbatim so the card can name it", *pending[0].DeniedBy)
	}
	if pending[0].DeniedByElided != 0 {
		t.Fatalf("deniedByElided = %d for a rule within the cap", pending[0].DeniedByElided)
	}
}

// A deny rule longer than the cap is truncated too, and the count must travel
// with it: even though this display offers no Allow, the human still reads it
// to understand why the call was refused.
func TestDeniedByRuleLongerThanCapIsElided(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	prefix := strings.Repeat("a", 500)
	rule := "Bash(" + prefix + ":*)"
	withDenyRules(t, h, rule)
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", prefix+" -rf /"), true)
	}()
	waitForPendingID(t, h, "s1")

	pending, _ := pendingOf(t, h, "s1")
	if pending[0].DeniedBy == nil {
		t.Fatal("no rule reported for a call the long-prefix rule forbids")
	}
	if n := utf8.RuneCountInString(*pending[0].DeniedBy); n != maxPatternRunes {
		t.Fatalf("deniedBy kept %d runes, want the %d-rune cap", n, maxPatternRunes)
	}
	if want := utf8.RuneCountInString(rule) - maxPatternRunes; pending[0].DeniedByElided != want {
		t.Fatalf("deniedByElided = %d, want %d", pending[0].DeniedByElided, want)
	}
}

func TestHeldCallNoRuleCoversIsUnmarked(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	withDenyRules(t, h, "Bash(rm:*)")
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "ls -la"), true)
	}()
	waitForPendingID(t, h, "s1")

	if pending, _ := pendingOf(t, h, "s1"); pending[0].DeniedBy != nil {
		t.Fatalf("deniedBy = %q for a call no rule covers", *pending[0].DeniedBy)
	}
}

// Hiding the button is presentation. The rule has to hold at the endpoint too,
// because the client is not the gate.
func TestRespondRefusesToAllowADeniedCall(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	withDenyRules(t, h, "Bash(rm:*)")
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "rm -rf /"), true)
	}()
	id := waitForPendingID(t, h, "s1")

	rr := post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": id, "decision": "allow"}, false)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 — an allow released a rule the user configured", rr.Code)
	}

	// The request stays answerable: Deny is still a valid decision for it.
	rr = post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": id, "decision": "deny"}, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("deny status = %d, want 200: %s", rr.Code, rr.Body.String())
	}
	if got := decisionOf(t, <-done); got["behavior"] != "deny" {
		t.Fatalf("decision = %v, want deny", got)
	}
}

// The matcher sees the raw argument, not the display copy: sanitizing collapses
// whitespace, and "rm  -rf /" would otherwise stop matching a Bash(rm:*) prefix
// that Claude Code's own evaluation still applies.
func TestDenyMatchingUsesTheRawArgument(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	withDenyRules(t, h, "Bash(rm\t-rf:*)")
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "rm\t-rf /tmp/x"), true)
	}()
	waitForPendingID(t, h, "s1")

	if pending, _ := pendingOf(t, h, "s1"); pending[0].DeniedBy == nil {
		t.Fatal("the tab was collapsed before matching, so the rule missed")
	}
}

// Without a reader the bridge behaves as it does on a machine with no settings
// file at all: every held call is offered.
func TestNoDenyReaderOffersEveryCall(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	go func() {
		_ = post(t, h.PermissionRequest, "/api/hooks/permission", promptBody("s1", "Bash", "rm -rf /"), true)
	}()
	id := waitForPendingID(t, h, "s1")

	if pending, _ := pendingOf(t, h, "s1"); pending[0].DeniedBy != nil {
		t.Fatalf("deniedBy = %q with no reader configured", *pending[0].DeniedBy)
	}
	if rr := post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": id, "decision": "allow"}, false); rr.Code != http.StatusOK {
		t.Fatalf("allow status = %d, want 200", rr.Code)
	}
}

// The Notification payload carries no tool id, so the only thing that can name
// the call a terminal prompt is about is the hold that just lapsed for it.
func TestTerminalNoticeNamesTheLapsedCall(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 50 * time.Millisecond
	body := promptBody("s1", "Bash", "npm publish")
	post(t, h.PermissionRequest, "/api/hooks/permission", body, true)

	post(t, h.PermissionNotify, "/api/hooks/notification",
		map[string]string{"session_id": "s1", "notification_type": permissionPromptNotification}, true)

	_, atTerminal, tool, argument := h.permissions.StateForSession("s1")
	if atTerminal.IsZero() {
		t.Fatal("the notice was not recorded")
	}
	if tool != "Bash" || argument != "npm publish" {
		t.Fatalf("call = %q %q, want the one whose hold lapsed", tool, argument)
	}
}

// A session the bridge never held names nothing, and must not borrow a name
// from an unrelated earlier lapse.
func TestTerminalNoticeNamesNothingWithoutALapse(t *testing.T) {
	h := newBridgeHandler(t)
	post(t, h.PermissionNotify, "/api/hooks/notification",
		map[string]string{"session_id": "s1", "notification_type": permissionPromptNotification}, true)

	if _, _, tool, _ := h.permissions.StateForSession("s1"); tool != "" {
		t.Fatalf("tool = %q for a session the bridge never held", tool)
	}
}

// Claude Code draws its prompt as soon as the hook returns no decision, so a
// notice arriving much later is a different event and must not inherit the name.
func TestALongAgoLapseDoesNotNameTheNotice(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 50 * time.Millisecond
	now := time.Now()
	h.permissions.nowFn = func() time.Time { return now }
	body := promptBody("s1", "Bash", "npm publish")
	post(t, h.PermissionRequest, "/api/hooks/permission", body, true)

	now = now.Add(lapseCorrelationWindow + time.Second)
	post(t, h.PermissionNotify, "/api/hooks/notification",
		map[string]string{"session_id": "s1", "notification_type": permissionPromptNotification}, true)

	if _, _, tool, _ := h.permissions.StateForSession("s1"); tool != "" {
		t.Fatalf("tool = %q from a lapse %s earlier", tool, lapseCorrelationWindow)
	}
}

// A decided call did not lapse, so the notice that follows some later prompt
// must not be attributed to it.
func TestADecidedCallDoesNotNameALaterNotice(t *testing.T) {
	h := newBridgeHandler(t)
	h.permissions.shortHold = 3 * time.Second
	body := promptBody("s1", "Bash", "npm publish")
	go func() { _ = post(t, h.PermissionRequest, "/api/hooks/permission", body, true) }()
	id := waitForPendingID(t, h, "s1")
	post(t, h.PermissionRespond, "/api/hooks/permission/respond",
		map[string]string{"id": id, "decision": "deny"}, false)

	post(t, h.PermissionNotify, "/api/hooks/notification",
		map[string]string{"session_id": "s1", "notification_type": permissionPromptNotification}, true)

	if _, _, tool, _ := h.permissions.StateForSession("s1"); tool != "" {
		t.Fatalf("tool = %q from a call that was answered, not lapsed", tool)
	}
}
