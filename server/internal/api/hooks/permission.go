package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/askgate"
	"github.com/lx-wnk/kontor/server/internal/capability"
	"github.com/lx-wnk/kontor/server/internal/claudesettings"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
)

const (
	// permissionNoticeTTL bounds how long a "the terminal is asking" notice
	// survives without a refresh. The Notification hook fires once when the
	// prompt opens and never again when it is answered, so a notice whose prompt
	// was not held to the end has to age out.
	//
	// Sized for the situation it reports: someone stepped away from a prompt.
	// Two minutes dropped the agent out of the band while it was still blocked,
	// which is the one case the terminal fallback exists for. A stale notice
	// costs a label that is out of date -- it no longer offers a standing grant
	// on its own, which needs the correlation below.
	permissionNoticeTTL = 15 * time.Minute

	// lapseCorrelationWindow is how long after a hold lapses its tool call still
	// explains an incoming terminal-prompt notice. A prompt that waited for the
	// hook opens then, and its Notification follows about six seconds later.
	lapseCorrelationWindow = 10 * time.Second

	maxPermissionBodyBytes = 64 * 1024
	// maxPromptBodyBytes bounds a permission prompt's payload, which carries the
	// whole file for a Write. A larger one is left to the terminal.
	maxPromptBodyBytes = 1024 * 1024
	// maxPatternRunes bounds the tool argument taken from the hook payload. The
	// value is agent-authored and is displayed next to an approve control, so it
	// is bounded for the eye rather than for the wire.
	maxPatternRunes = 400
	// maxInputRunes bounds each argument of the complete call shown in the
	// browser. What is cut is counted and said.
	maxInputRunes = 20_000
	// maxNameRunes bounds the folder and the tool name. No real one is longer, and
	// a prompt that cannot be shown whole is left to the terminal.
	maxNameRunes = 4096
	// maxInputFields is how many arguments are shown one by one.
	maxInputFields = 32
	// maxFieldNameRunes is how long the name of such an argument may be.
	maxFieldNameRunes = 100
)

// heldPermission is the metadata askgate.Store carries for one permission
// prompt held open while a human decides.
type heldPermission struct {
	perm      sdk.PendingPermission
	sessionID string
	// seq orders holds within one session. RequestedAt has second precision, so
	// two calls from the same batch would otherwise sort arbitrarily and the
	// card could answer a different request than the one it rendered.
	seq uint64
}

// permissionNotice records that a session's terminal is showing its own
// permission prompt.
//
// tool and argument name the call the prompt is about, when a hold for this
// session lapsed on it. The Notification payload itself names none, so they are
// empty for a session the bridge never held. They are what lets the client offer
// a standing grant for that call and no other: the trail's own pending tool use
// is derived independently from the transcript and can name a different call
// entirely, so a notice that outlives its prompt would otherwise put a grant
// button next to a tool nobody asked about.
type permissionNotice struct {
	at             time.Time
	tool, argument string
}

// lapse records a hold that ended without a decision, so an incoming notice can
// be attributed to the call that caused it.
type lapse struct {
	at             time.Time
	tool, argument string
}

// HookEnforcer holds Claude Code's permission prompts open so they can be
// answered in the dashboard as well as in the session's terminal.
//
// Claude Code calls the PermissionRequest hook when it is about to ask, after
// its own rules decided nothing, and shows its prompt at the same time:
// whichever side answers first wins. So holding costs the session nothing. A
// background subagent is the exception, its prompt waits for the hook, which is
// why that hold is short.
//
// A Notification with notification_type "permission_prompt" says the terminal
// is asking. While the same prompt is held it adds nothing; without a hold it is
// evidence that someone must go look.
type HookEnforcer struct {
	mu      sync.Mutex
	notices map[string]permissionNotice // session id -> terminal is asking
	lapsed  map[string]lapse            // session id -> last hold that timed out
	holds   map[*promptHold]struct{}
	// seq orders holds within a session; see heldPermission.seq.
	seq   atomic.Uint64
	nowFn func() time.Time
	// The timings of a hold, fields so that tests can shorten them.
	shortHold, longHold, pollEvery time.Duration
	noticeFn                       func() // called when the pending set changes, to nudge a rescan
	// deny reads the permission rules the user configured for Claude Code
	// itself. A held call those rules forbid is offered without an Allow.
	deny  *claudesettings.Reader
	store *askgate.Store[heldPermission]
}

// NewHookEnforcer builds a hook enforcer. onChange may be nil; when set it is
// called whenever the pending set changes so the caller can push a fresh
// snapshot to connected clients instead of waiting for the next scan tick.
func NewHookEnforcer(onChange func()) *HookEnforcer {
	b := &HookEnforcer{
		notices:   map[string]permissionNotice{},
		lapsed:    map[string]lapse{},
		holds:     map[*promptHold]struct{}{},
		nowFn:     time.Now,
		shortHold: shortHold,
		longHold:  longHold,
		pollEvery: promptPollInterval,
		noticeFn:  onChange,
	}
	// The hold's own context ends the wait; the store's limit only backs it up.
	b.store = askgate.New[heldPermission](longHold+time.Minute, b.changed)
	return b
}

// Point identifies this enforcement point.
//
// Unlike ServerEnforcer and SpawnEnforcer, this one fails OPEN on timeout, by
// design: no answer means no decision, and the session's own terminal prompt
// stands, so a dashboard outage leaves a session exactly as it is without the
// hook. HookEnforcer does not read a capability's EnforceableBy at all — it
// holds every prompt that reaches it. Which calls prompt is decided by Claude
// Code's own rules, not by this type.
//
// Its one guarantee is about a call the user's own deny rules forbid (deniedBy):
// it is offered without an Allow, and resolve refuses to turn it into one even
// if asked (errDeniedByRule).
func (b *HookEnforcer) Point() string { return capability.EnforcerHook }

// SetOnChange installs the callback fired whenever the pending set changes.
// The bridge is built in the DI container, before the debounced rescan the
// router owns exists, so the callback arrives afterwards rather than at
// construction.
func (b *HookEnforcer) SetOnChange(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.noticeFn = fn
}

// SetDenyReader installs the source of the user's own permission rules. Until
// one is set the bridge offers every held call for approval, which is the
// behaviour a machine without a settings file has anyway.
func (b *HookEnforcer) SetDenyReader(r *claudesettings.Reader) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deny = r
}

func (b *HookEnforcer) changed() {
	b.mu.Lock()
	fn := b.noticeFn
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// permissionRequestEvent is the only hook event the bridge answers.
const permissionRequestEvent = "PermissionRequest"

// exitPlanModeTool is left to the terminal: Claude Code ignores a plain allow
// for it (measured with 2.1.358) because its dialog also asks how to go on, with
// auto mode or with manual approval, and that choice widens what runs unasked.
const exitPlanModeTool = "ExitPlanMode"

// nonceHeader carries the hook script's nonce, which the signed answer repeats.
const nonceHeader = "X-Kontor-Nonce"

// permissionPayload is the subset of Claude Code's PermissionRequest payload the
// bridge uses. It carries no tool_use_id.
type permissionPayload struct {
	SessionID      string          `json:"session_id"`
	TranscriptPath string          `json:"transcript_path"`
	CWD            string          `json:"cwd"`
	Event          string          `json:"hook_event_name"`
	ToolName       string          `json:"tool_name"`
	ToolInput      json.RawMessage `json:"tool_input"`
	AgentID        string          `json:"agent_id"` // set for a subagent
}

// notificationPayload is the subset of Claude Code's Notification payload the
// bridge uses. NotificationType is a typed field rather than prose, which is
// what makes this usable as a signal at all.
type notificationPayload struct {
	SessionID        string `json:"session_id"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
}

// permissionPromptNotification is the notification_type Claude Code sends when
// it draws its own permission prompt.
const permissionPromptNotification = "permission_prompt"

// PermissionRequest handles POST /api/hooks/permission — the PermissionRequest hook.
//
// It answers with a decision signed for this request, which the hook script
// verifies and prints, or with an empty object, "no decision": the script prints
// nothing and the terminal prompt stands. Every failure path answers that way,
// so a dashboard that is down, slow or unreachable degrades to exactly the
// behaviour a session has without the hook installed.
func (h *Handler) PermissionRequest(w http.ResponseWriter, r *http.Request) {
	if !h.requireSecret(w, r) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPromptBodyBytes))
	if err != nil {
		writeNoDecision(w)
		return
	}
	var body permissionPayload
	nonce := r.Header.Get(nonceHeader)
	// A script from before 0.4.0-rc.4 sends no nonce and could not print a
	// decision; a session that still runs it as a PreToolUse hook is not asking.
	if json.Unmarshal(raw, &body) != nil || body.Event != permissionRequestEvent || nonce == "" ||
		body.SessionID == "" || body.ToolName == "" || body.ToolName == exitPlanModeTool ||
		utf8.RuneCountInString(body.ToolName) > maxNameRunes || utf8.RuneCountInString(body.CWD) > maxNameRunes {
		writeNoDecision(w)
		return
	}
	// Never offer a prompt whose answer could not be delivered.
	if _, err := h.pairer.SignDecision(nonce, raw, nil); err != nil {
		slog.Warn("permission prompt left to the terminal: no pairing secret", "error", err)
		writeNoDecision(w)
		return
	}

	var decision map[string]any
	var ok bool
	if body.ToolName == askUserQuestionTool {
		decision, ok = h.questionRequest(r.Context(), body)
	} else {
		decision, ok = h.permissions.hold(r.Context(), body)
	}
	if !ok {
		writeNoDecision(w)
		return
	}
	h.writeDecision(w, nonce, raw, decision)
}

// PermissionNotify handles POST /api/hooks/notification — the Notification hook.
// It records that a session's own terminal prompt is up.
func (h *Handler) PermissionNotify(w http.ResponseWriter, r *http.Request) {
	if !h.requireSecret(w, r) {
		return
	}
	var body notificationPayload
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPermissionBodyBytes)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if body.NotificationType == permissionPromptNotification && body.SessionID != "" {
		h.permissions.noteTerminalPrompt(body.SessionID)
	}
	w.WriteHeader(http.StatusNoContent)
}

// PermissionRespond handles POST /api/hooks/permission/respond — the browser.
//
// The hooks bearer secret means nothing here. router.go mounts this behind
// pairing.Handler.Require: a login, or without one a paired browser.
func (h *Handler) PermissionRespond(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Decision string `json:"decision"` // "allow" | "deny"
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPermissionBodyBytes)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if body.Decision != "allow" && body.Decision != "deny" {
		writeJSONError(w, http.StatusBadRequest, `decision must be "allow" or "deny"`)
		return
	}
	switch err := h.permissions.resolve(body.ID, body.Decision); {
	case errors.Is(err, errDeniedByRule):
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	case err != nil:
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// hold registers the prompt and blocks until a decision arrives, the prompt is
// gone, the hold lapses, or the hook hangs up. The bool reports whether a
// decision was made.
func (b *HookEnforcer) hold(ctx context.Context, p permissionPayload) (map[string]any, bool) {
	raw := argumentOf(p)
	pattern, patternElided := displayPattern(raw)
	deniedBy, deniedByElided := b.deniedBy(p, raw)
	tool, hiddenTool := sanitize.Reveal(p.ToolName, false)
	cwd, hiddenCWD := sanitize.Reveal(p.CWD, false)
	input, hiddenInput := inputFields(p.ToolInput)
	id := uuid.New().String()
	meta := heldPermission{
		perm: sdk.PendingPermission{
			ID:             id,
			Tool:           tool,
			Pattern:        pattern,
			PatternElided:  patternElided,
			DeniedBy:       deniedBy,
			DeniedByElided: deniedByElided,
			RequestedAt:    b.nowFn().UTC().Format(time.RFC3339),
			Input:          input,
			CWD:            cwd,
			Hidden:         hiddenTool || hiddenCWD || hiddenInput,
		},
		sessionID: p.SessionID,
		seq:       b.seq.Add(1),
	}

	ctx, h, ok := b.openHold(ctx, p)
	if !ok {
		return nil, false
	}
	defer b.closeHold(ctx, h)
	decision, ok := b.store.Ask(ctx, id, meta)
	if !ok {
		return nil, false
	}
	if decision == "deny" {
		return map[string]any{"behavior": "deny", "message": "Denied in Kontor."}, true
	}
	return map[string]any{"behavior": "allow"}, true
}

// errNotPending means the request lapsed into the terminal prompt, or someone
// else already answered it.
var errNotPending = errors.New("this request is no longer waiting for a decision")

// errDeniedByRule means the call is covered by the user's own permissions.deny.
// Claude Code applies those rules before it asks, so this is a second line of
// defence. The client hides Allow for such a request, but the client is not the
// gate.
var errDeniedByRule = errors.New("your own permission rules deny this call")

// resolve delivers a decision to a held call. The deniedBy veto and the
// store's own look-up/removal run as one critical section (see
// askgate.Store.Resolve): a hold that lapses in that same window must not
// see a decision delivered out from under it.
func (b *HookEnforcer) resolve(id, decision string) error {
	err := b.store.Resolve(id, func(meta heldPermission) (string, error) {
		if decision == "allow" && meta.perm.DeniedBy != nil {
			// Left pending on purpose: Deny is still a valid answer for it.
			return "", errDeniedByRule
		}
		return decision, nil
	})
	if errors.Is(err, askgate.ErrNotPending) {
		return errNotPending
	}
	return err
}

// deniedBy names the first configured rule forbidding this call, or nil.
//
// The RAW argument is matched, never the display copy: sanitizing collapses
// whitespace, so "rm  -rf /" would stop matching a `Bash(rm:*)` prefix that the
// session's own evaluation still applies.
func (b *HookEnforcer) deniedBy(p permissionPayload, raw string) (*string, int) {
	b.mu.Lock()
	reader := b.deny
	b.mu.Unlock()
	if reader == nil {
		return nil, 0
	}
	rule := claudesettings.FirstMatch(reader.DenyRules(p.CWD), p.ToolName, raw)
	if rule == nil {
		return nil, 0
	}
	// The rule text is the user's own, from their own settings file — but it is
	// rendered next to a decision, and the same display contract applies.
	shown, elided := sanitize.ForDisplayCapped(rule.Raw, maxPatternRunes)
	if shown == "" {
		return nil, 0
	}
	return &shown, elided
}

func (b *HookEnforcer) noteTerminalPrompt(sessionID string) {
	b.mu.Lock()
	now := b.nowFn()
	notice := permissionNotice{at: now}
	if l, ok := b.lapsed[sessionID]; ok {
		delete(b.lapsed, sessionID)
		if now.Sub(l.at) <= lapseCorrelationWindow {
			notice.tool, notice.argument = l.tool, l.argument
		}
	}
	b.notices[sessionID] = notice
	b.mu.Unlock()
	b.changed()
}

// StateForSession returns the prompts answerable right now in arrival order, when
// the session's terminal opened one (zero: none is known), and the call that one
// is about when a lapsed hold names it.
//
// It is a pure read: it never mutates the bridge. Expiry is done by
// SweepExpired, called from the same tick that scans agents -- driving it from a
// getter made it observation-driven, so a session that raised a prompt and then
// exited kept its notice for the life of the process.
func (b *HookEnforcer) StateForSession(sessionID string) (held []sdk.PendingPermission, atTerminal time.Time, tool, argument string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	type ordered struct {
		perm sdk.PendingPermission
		seq  uint64
	}
	var hs []ordered
	for _, e := range b.store.List() {
		if e.Meta.sessionID == sessionID {
			hs = append(hs, ordered{perm: e.Meta.perm, seq: e.Meta.seq})
		}
	}
	// By arrival, not by RequestedAt: that has second precision, so a batch of
	// parallel tool calls would sort arbitrarily and the card could answer a
	// different request than the one it rendered.
	sort.Slice(hs, func(i, j int) bool { return hs[i].seq < hs[j].seq })
	out := make([]sdk.PendingPermission, len(hs))
	for i, h := range hs {
		out[i] = h.perm
	}

	notice, hasNotice := b.notices[sessionID]
	fresh := hasNotice && b.nowFn().Sub(notice.at) <= permissionNoticeTTL
	if !fresh {
		return out, time.Time{}, "", ""
	}
	return out, notice.at, notice.tool, notice.argument
}

// SweepExpired drops terminal notices that have aged out. It is the only place
// they shrink on a timer, so it must be called
// periodically -- the agent scan tick does.
func (b *HookEnforcer) SweepExpired() {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.nowFn()
	for id, n := range b.notices {
		if now.Sub(n.at) > permissionNoticeTTL {
			delete(b.notices, id)
		}
	}
	// A lapse nothing followed up on explains nothing.
	for id, l := range b.lapsed {
		if now.Sub(l.at) > lapseCorrelationWindow {
			delete(b.lapsed, id)
		}
	}
}

// argumentOf extracts the tool's own argument from the hook payload: the Bash
// command, the file path for a tool that names one, or the URL. This is the same
// value the parser derives from the transcript, but taken from the producer
// instead of reconstructed — so it is the argument the session is actually
// asking about.
//
// It is returned verbatim. Two consumers want opposite things from it: the deny
// matcher needs the exact bytes Claude Code will itself evaluate, and the card
// needs something safe to render. displayPattern is the second half.
func argumentOf(p permissionPayload) string {
	var in struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		URL      string `json:"url"`
	}
	if json.Unmarshal(p.ToolInput, &in) != nil {
		return ""
	}
	if in.Command != "" {
		return in.Command
	}
	if in.FilePath != "" {
		return in.FilePath
	}
	return in.URL
}

// displayPattern is the render-safe form of a tool argument.
//
// It is sanitized, unlike the parser's PendingToolUse.Pattern. That one is the
// grant identity, matched against a stored preset by exact equality, so
// normalising it would fold two distinct commands onto one rule. This one is
// display-only: the client posts {id, decision} and never sends the pattern
// anywhere. Leaving it raw put agent-authored text with a possible bidi override
// straight into the title of the Allow button — the same gap this project
// closed for the transcript path one layer up.
func displayPattern(raw string) (*string, int) {
	if raw == "" {
		return nil, 0
	}
	// Rune-capped by the sanitizer, not sliced by bytes: a cut through a
	// multi-byte character yields U+FFFD on the wire.
	raw, _ = sanitize.Reveal(raw, true)
	display, elided := sanitize.ForDisplayCapped(raw, maxPatternRunes)
	if display == "" {
		return nil, 0
	}
	return &display, elided
}

// inputFields lists a tool call's arguments in the order Claude Code sent them,
// each with its line breaks and with hidden characters written out. The bool
// reports whether there were any.
func inputFields(input json.RawMessage) ([]sdk.ToolInputField, bool) {
	whole := func() ([]sdk.ToolInputField, bool) {
		f, hidden := inputField("input", input)
		return []sdk.ToolInputField{f}, hidden
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return whole()
	}
	var out []sdk.ToolInputField
	anyHidden := false
	for dec.More() {
		name, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil || len(out) == maxInputFields {
			// Too many to list, or not what a tool call looks like: show it as it is.
			return whole()
		}
		key, _ := name.(string)
		if utf8.RuneCountInString(key) > maxFieldNameRunes {
			return whole()
		}
		f, hidden := inputField(key, value)
		out = append(out, f)
		anyHidden = anyHidden || hidden
	}
	return out, anyHidden
}

func inputField(name string, value json.RawMessage) (sdk.ToolInputField, bool) {
	var text string
	if json.Unmarshal(value, &text) != nil {
		var indented bytes.Buffer
		if json.Indent(&indented, value, "", "  ") != nil {
			indented.Reset()
			indented.Write(value)
		}
		text = indented.String()
	}
	name, hiddenName := sanitize.Reveal(name, false)
	f := sdk.ToolInputField{Name: name}
	// Cut before anything is written out, so that the count is in the call's own
	// characters.
	if runes := []rune(text); len(runes) > maxInputRunes {
		text, f.Elided = string(runes[:maxInputRunes]), len(runes)-maxInputRunes
	}
	var hiddenValue bool
	f.Value, hiddenValue = sanitize.Reveal(text, true)
	return f, hiddenName || hiddenValue
}

func writeNoDecision(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	// An empty object, not an error status: the hook prints whatever it gets and
	// an empty object is Claude Code's "carry on as usual".
	_, _ = w.Write([]byte("{}\n"))
}

// writeDecision answers "<signature>\n<decision>". The script prints the second
// line only if the first one proves that this Kontor made it for this request.
func (h *Handler) writeDecision(w http.ResponseWriter, nonce string, request []byte, decision map[string]any) {
	out, err := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName": permissionRequestEvent,
			"decision":      decision,
		},
	})
	if err != nil {
		writeNoDecision(w)
		return
	}
	signature, err := h.pairer.SignDecision(nonce, request, out)
	if err != nil {
		slog.Error("permission decision dropped: it cannot be signed", "error", err)
		writeNoDecision(w)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, signature+"\n"+string(out)) //nolint:gosec // G705: plain text for the hook script, never rendered
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
