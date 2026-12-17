package acp

import (
	"context"
	"log/slog"
	"regexp"
	"sort"
	"strconv"

	sdkacp "github.com/coder/acp-go-sdk"
	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

// QuestionFunc answers the AskUserQuestion calls of one ACP session. ok is
// false when no answer came.
type QuestionFunc func(ctx context.Context, sessionID string, questions []sdk.HeldQuestionItem) (out heldquestion.Outcome, ok bool)

// questionField is the key claude-agent-acp gives each question of an
// AskUserQuestion form (src/elicitation.ts); question_<n>_custom is its
// free-text "Other" box.
var questionField = regexp.MustCompile(`^question_(\d+)$`)

// UnstableCreateElicitation answers a form elicitation from the agent. Only the
// form claude-agent-acp builds for AskUserQuestion is understood; every other
// elicitation is declined, which the agent reports as the user skipping.
// shortcut: generic MCP forms and url mode are declined, render them once an MCP server needs them.
func (c *Client) UnstableCreateElicitation(ctx context.Context, params sdkacp.UnstableCreateElicitationRequest) (resp sdkacp.UnstableCreateElicitationResponse, err error) {
	decline := sdkacp.UnstableCreateElicitationResponse{Decline: &sdkacp.UnstableCreateElicitationDecline{Action: "decline"}}
	if params.Form == nil || c.OnQuestion == nil {
		return decline, nil
	}
	questions, ok := questionsFromForm(params.Form)
	if !ok {
		slog.Warn("acp: declining a form elicitation that is not AskUserQuestion", "message", params.Form.Message)
		return decline, nil
	}
	// A panicking callback must not take the process down from the SDK's
	// per-request goroutine; it has answered nothing.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("acp: OnQuestion panicked, declining", "panic", r)
			resp, err = decline, nil
		}
	}()
	out, ok := c.OnQuestion(ctx, questions)
	if !ok || out.Action != heldquestion.ActionAnswer {
		// No answer reads as a skip rather than a cancel: the agent carries on
		// instead of aborting the tool call, which an unattended stage needs.
		return decline, nil
	}
	return sdkacp.UnstableCreateElicitationResponse{Accept: &sdkacp.UnstableCreateElicitationAccept{
		Action:  "accept",
		Content: formContent(questions, out.Answers),
	}}, nil
}

// UnstableCompleteElicitation is the agent's notice that a url elicitation
// finished. This client never accepts one, so there is nothing to close.
func (c *Client) UnstableCompleteElicitation(context.Context, sdkacp.UnstableCompleteElicitationNotification) error {
	return nil
}

// questionsFromForm reads the questions back out of the adapter's form: each
// question_<n> property is a string with a oneOf enum (single select) or an
// array whose items carry an anyOf enum (multi select). Its title is the
// header; its description is the question, except for a lone question, whose
// text is the form message. The indices must run 0..n-1 so answers map back.
func questionsFromForm(form *sdkacp.UnstableCreateElicitationForm) ([]sdk.HeldQuestionItem, bool) {
	type indexed struct {
		n int
		q sdk.HeldQuestionItem
	}
	var found []indexed
	for key, raw := range form.RequestedSchema.Properties {
		m := questionField.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		prop, _ := raw.(map[string]any)
		q, ok := questionFromProperty(prop)
		if !ok {
			return nil, false
		}
		found = append(found, indexed{n, q})
	}
	if len(found) == 0 {
		return nil, false
	}
	sort.Slice(found, func(i, j int) bool { return found[i].n < found[j].n })
	out := make([]sdk.HeldQuestionItem, len(found))
	for i, f := range found {
		if f.n != i {
			return nil, false
		}
		if f.q.Question == "" {
			f.q.Question = form.Message
		}
		out[i] = f.q
	}
	return out, true
}

func questionFromProperty(prop map[string]any) (sdk.HeldQuestionItem, bool) {
	var q sdk.HeldQuestionItem
	q.Header, _ = prop["title"].(string)
	q.Question, _ = prop["description"].(string)
	var enum []any
	switch prop["type"] {
	case "string":
		enum, _ = prop["oneOf"].([]any)
	case "array":
		q.MultiSelect = true
		items, _ := prop["items"].(map[string]any)
		enum, _ = items["anyOf"].([]any)
	}
	for i, raw := range enum {
		o, _ := raw.(map[string]any)
		label, _ := o["const"].(string)
		if label == "" {
			return q, false
		}
		desc, _ := o["description"].(string)
		q.Options = append(q.Options, sdk.DetectedOption{Index: i + 1, Label: label, Description: desc})
	}
	return q, len(q.Options) > 0
}

// formContent writes answers into the adapter's field keys: a label (single
// select) or a list of labels (multi select) under question_<n>, typed text
// under question_<n>_custom. Unanswered fields are left out, which the adapter
// records as skipped.
func formContent(questions []sdk.HeldQuestionItem, answers []heldquestion.Answer) map[string]any {
	content := map[string]any{}
	for i, a := range answers {
		key := "question_" + strconv.Itoa(i)
		switch {
		case len(a.Picks) == 0:
		case questions[i].MultiSelect:
			picks := make([]any, len(a.Picks))
			for j, p := range a.Picks {
				picks[j] = p
			}
			content[key] = picks
		default:
			content[key] = a.Picks[0]
		}
		if a.Custom != "" {
			content[key+"_custom"] = a.Custom
		}
	}
	return content
}
