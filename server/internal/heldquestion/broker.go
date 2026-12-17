// Package heldquestion holds an agent's AskUserQuestion call open until a human
// answers it from the dashboard. Two callers raise one: the ACP client, when
// the adapter turns the tool into a form elicitation, and the PreToolUse hook
// of a session started by hand. Both key it by the Claude session ID, which is
// how the agent enricher finds it again.
package heldquestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/askgate"
)

const (
	// holdTimeout is the longest any caller waits. Callers bound it further with
	// their own context: the hook by its settings timeout, ACP by its turn.
	holdTimeout = 30 * time.Minute

	// The tool itself asks 1-4 questions of 2-4 options. The caps are looser so
	// a future widening still works, but bound what an agent can put on screen.
	maxQuestions = 8
	maxOptions   = 16
	// maxCustomRunes bounds the free-text answer a human types.
	maxCustomRunes = 4000
)

// Actions an Outcome can carry.
const (
	ActionAnswer = "answer"
	ActionSkip   = "skip"
)

// Answer is the reply to one question: the picked option labels, and free text
// typed into its "Other" box. Either may be empty.
type Answer struct {
	Picks  []string `json:"picks,omitempty"`
	Custom string   `json:"custom,omitempty"`
}

// Outcome is a human's reply to a held question. Answers has one entry per
// question, in order, when Action is ActionAnswer.
type Outcome struct {
	Action  string   `json:"action"`
	Answers []Answer `json:"answers,omitempty"`
}

type pending struct {
	sessionID string
	q         sdk.HeldQuestion
}

// Broker is the store of held questions. The zero value is not usable.
type Broker struct {
	store *askgate.Store[pending]
}

// New returns a Broker. onChange, which may be nil, fires whenever the held
// set changes.
func New(onChange func()) *Broker {
	return &Broker{store: askgate.New[pending](holdTimeout, onChange)}
}

// ErrInvalid means a question or an answer does not have the shape the tool
// accepts.
var ErrInvalid = errors.New("heldquestion: invalid")

// Ask holds questions for sessionID until a human answers, the hold times out
// or ctx ends. ok is false for every way of getting no answer, including
// questions too malformed to show; the caller decides what that means.
func (b *Broker) Ask(ctx context.Context, sessionID, source string, questions []sdk.HeldQuestionItem) (Outcome, bool) {
	if b == nil || sessionID == "" || validQuestions(questions) != nil {
		return Outcome{}, false
	}
	id := uuid.New().String()
	raw, ok := b.store.Ask(ctx, id, pending{sessionID: sessionID, q: sdk.HeldQuestion{
		ID:          id,
		Source:      source,
		Questions:   questions,
		RequestedAt: time.Now().UTC().Format(time.RFC3339),
	}})
	if !ok {
		return Outcome{}, false
	}
	out, err := decode(raw)
	return out, err == nil
}

// Resolve delivers a human's outcome to the question named by id, after
// checking it against that question: picks must be offered labels, a
// single-select question takes at most one.
func (b *Broker) Resolve(id string, out Outcome) error {
	return b.store.Resolve(id, func(p pending) (string, error) {
		if err := validOutcome(p.q.Questions, out); err != nil {
			return "", err
		}
		return encode(out)
	})
}

// ForSession returns the oldest question held for sessionID, or nil.
func (b *Broker) ForSession(sessionID string) *sdk.HeldQuestion {
	if b == nil || sessionID == "" {
		return nil
	}
	var oldest *sdk.HeldQuestion
	for _, e := range b.store.List() {
		if e.Meta.sessionID != sessionID {
			continue
		}
		if oldest == nil || e.Meta.q.RequestedAt < oldest.RequestedAt {
			q := e.Meta.q
			oldest = &q
		}
	}
	return oldest
}

// SetOnChange installs the change callback; the broker is built before the
// router whose rescan it calls.
func (b *Broker) SetOnChange(fn func()) {
	b.store.SetOnChange(fn)
}

func validQuestions(qs []sdk.HeldQuestionItem) error {
	if len(qs) == 0 || len(qs) > maxQuestions {
		return fmt.Errorf("%w: %d questions", ErrInvalid, len(qs))
	}
	for i, q := range qs {
		if q.Question == "" || len(q.Options) == 0 || len(q.Options) > maxOptions {
			return fmt.Errorf("%w: question %d", ErrInvalid, i)
		}
	}
	return nil
}

func validOutcome(qs []sdk.HeldQuestionItem, out Outcome) error {
	switch out.Action {
	case ActionSkip:
		if len(out.Answers) != 0 {
			return fmt.Errorf("%w: a skip carries no answers", ErrInvalid)
		}
		return nil
	case ActionAnswer:
	default:
		return fmt.Errorf("%w: action %q", ErrInvalid, out.Action)
	}
	if len(out.Answers) != len(qs) {
		return fmt.Errorf("%w: %d answers for %d questions", ErrInvalid, len(out.Answers), len(qs))
	}
	for i, a := range out.Answers {
		q := qs[i]
		if !q.MultiSelect && len(a.Picks) > 1 {
			return fmt.Errorf("%w: question %d takes one pick", ErrInvalid, i)
		}
		for _, p := range a.Picks {
			if !slices.ContainsFunc(q.Options, func(o sdk.DetectedOption) bool { return o.Label == p }) {
				return fmt.Errorf("%w: question %d has no option %q", ErrInvalid, i, p)
			}
		}
		if utf8.RuneCountInString(a.Custom) > maxCustomRunes {
			return fmt.Errorf("%w: question %d answer is over %d characters", ErrInvalid, i, maxCustomRunes)
		}
	}
	return nil
}

// askgate delivers a decision as a string, so the outcome travels as JSON.
func encode(out Outcome) (string, error) {
	b, err := json.Marshal(out)
	return string(b), err
}

func decode(raw string) (Outcome, error) {
	var out Outcome
	err := json.Unmarshal([]byte(raw), &out)
	return out, err
}
