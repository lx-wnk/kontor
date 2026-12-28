package hooks

import (
	"context"
	"encoding/json"
	"strings"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

// askUserQuestionTool is the tool whose prompt the bridge answers rather than
// approves: its answers travel back as updatedInput.
const askUserQuestionTool = "AskUserQuestion"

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

// questionRequest holds an AskUserQuestion call until it is answered in the
// dashboard, then allows it with the answers in updatedInput, which closes the
// tool's own dialog (measured with Claude Code 2.1.358). The dialog stands in the
// terminal meanwhile and can be answered there instead.
func (h *Handler) questionRequest(ctx context.Context, p permissionPayload) (map[string]any, bool) {
	if h.questions == nil {
		return nil, false
	}
	var in askInput
	var input map[string]any
	if json.Unmarshal(p.ToolInput, &in) != nil || json.Unmarshal(p.ToolInput, &input) != nil {
		return nil, false
	}
	items := make([]sdk.HeldQuestionItem, len(in.Questions))
	for i, q := range in.Questions {
		items[i] = sdk.HeldQuestionItem{Header: q.Header, Question: q.Question, MultiSelect: q.MultiSelect}
		for j, o := range q.Options {
			items[i].Options = append(items[i].Options, sdk.DetectedOption{Index: j + 1, Label: o.Label, Description: o.Description})
		}
	}
	ctx, hold, ok := h.permissions.openHold(ctx, p)
	if !ok {
		return nil, false
	}
	defer h.permissions.closeHold(ctx, hold)
	out, ok := h.questions.Ask(ctx, p.SessionID, "hook", items)
	if !ok {
		return nil, false
	}
	answers, annotations := toolAnswers(items, out)
	input["answers"] = answers
	if len(annotations) > 0 {
		input["annotations"] = annotations
	}
	return map[string]any{"behavior": "allow", "updatedInput": input}, true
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
