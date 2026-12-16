package hooks

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

// askUserQuestionTool is the tool whose PreToolUse call the bridge answers
// rather than approves: its answers travel back as updatedInput.
const askUserQuestionTool = "AskUserQuestion"

// questionHoldTimeout is how long an armed session's question waits for an
// answer here before Claude Code shows it in the terminal instead. It stays
// under the hook script's curl --max-time (590s), which stays under the hook
// `timeout` written into settings (600s, internal/hookinstall/hookinstall.go).
const questionHoldTimeout = 580 * time.Second

// SetQuestions installs the broker that holds AskUserQuestion calls. Without
// one, the tool goes to the terminal as before.
func (h *Handler) SetQuestions(b *heldquestion.Broker) { h.questions = b }

// askInput is the AskUserQuestion tool input, as Claude Code sends it.
type askInput struct {
	Questions []struct {
		Question    string `json:"question"`
		Header      string `json:"header"`
		MultiSelect bool   `json:"multiSelect"`
		Options     []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	} `json:"questions"`
}

// questionRequest holds an AskUserQuestion call of an armed session until it
// is answered in the dashboard, then allows it with the answers in
// updatedInput, which the tool reads instead of drawing its own dialog
// (verified against Claude Code 2.1.348). Like a permission, it is held only
// for an armed session, and no answer means "no decision": the terminal asks.
func (h *Handler) questionRequest(ctx context.Context, w http.ResponseWriter, p preToolPayload) {
	if h.questions == nil || !h.permissions.armedFor(p.SessionID, p.CWD) {
		writeNoDecision(w)
		return
	}
	var in askInput
	var input map[string]any
	if json.Unmarshal(p.ToolInput, &in) != nil || json.Unmarshal(p.ToolInput, &input) != nil {
		writeNoDecision(w)
		return
	}
	items := make([]sdk.HeldQuestionItem, len(in.Questions))
	for i, q := range in.Questions {
		items[i] = sdk.HeldQuestionItem{Header: q.Header, Question: q.Question, MultiSelect: q.MultiSelect}
		for j, o := range q.Options {
			items[i].Options = append(items[i].Options, sdk.DetectedOption{Index: j + 1, Label: o.Label, Description: o.Description})
		}
	}
	ctx, cancel := context.WithTimeout(ctx, questionHoldTimeout)
	defer cancel()
	out, ok := h.questions.Ask(ctx, p.SessionID, "hook", items)
	if !ok {
		writeNoDecision(w)
		return
	}
	answers, annotations := toolAnswers(items, out)
	input["answers"] = answers
	if len(annotations) > 0 {
		input["annotations"] = annotations
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "allow",
			"permissionDecisionReason": "answered in the agent dashboard",
			"updatedInput":             input,
		},
	})
}

// toolAnswers writes an outcome the way the tool records it, keyed by question
// text: a single select's label, with typed text as its note, or the typed
// text alone; a multi select's labels and typed text joined by ", ", an item
// holding the separator or a quote JSON-quoted (the CLI's own rule, ported
// from claude-agent-acp's joinMultiSelectAnswer). A skip, or a question left
// blank, is absent, which the model reads as not answered.
func toolAnswers(qs []sdk.HeldQuestionItem, out heldquestion.Outcome) (map[string]string, map[string]any) {
	answers := map[string]string{}
	annotations := map[string]any{}
	if out.Action != heldquestion.ActionAnswer {
		return answers, annotations
	}
	for i, a := range out.Answers {
		q := qs[i].Question
		if qs[i].MultiSelect {
			items := append([]string{}, a.Picks...)
			if a.Custom != "" {
				items = append(items, a.Custom)
			}
			for j, it := range items {
				if strings.Contains(it, ", ") || strings.Contains(it, `"`) {
					quoted, _ := json.Marshal(it)
					items[j] = string(quoted)
				}
			}
			if len(items) > 0 {
				answers[q] = strings.Join(items, ", ")
			}
			continue
		}
		switch {
		case len(a.Picks) > 0:
			answers[q] = a.Picks[0]
			if a.Custom != "" {
				annotations[q] = map[string]string{"notes": a.Custom}
			}
		case a.Custom != "":
			answers[q] = a.Custom
		}
	}
	return answers, annotations
}
