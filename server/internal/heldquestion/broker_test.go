package heldquestion

import (
	"context"
	"errors"
	"testing"
	"time"

	sdk "github.com/lx-wnk/kontor/sdk"
)

func dbQuestion(multi bool) sdk.HeldQuestionItem {
	return sdk.HeldQuestionItem{Header: "DB", Question: "Which database?", MultiSelect: multi, Options: []sdk.DetectedOption{
		{Index: 1, Label: "Postgres"}, {Index: 2, Label: "SQLite"},
	}}
}

// waitHeld returns the question once Ask has registered it.
func waitHeld(t *testing.T, b *Broker, sid string) *sdk.HeldQuestion {
	t.Helper()
	for range 200 {
		if q := b.ForSession(sid); q != nil {
			return q
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("question was never held")
	return nil
}

func TestAskDeliversAValidAnswer(t *testing.T) {
	b := New(nil)
	done := make(chan Outcome, 1)
	go func() {
		out, ok := b.Ask(context.Background(), "s1", "hook", []sdk.HeldQuestionItem{dbQuestion(false)})
		if !ok {
			t.Error("no answer")
		}
		done <- out
	}()
	q := waitHeld(t, b, "s1")
	if q.Source != "hook" || len(q.Questions) != 1 {
		t.Fatalf("held = %+v", q)
	}
	if b.ForSession("other") != nil {
		t.Fatal("question leaked to another session")
	}
	want := Outcome{Action: ActionAnswer, Answers: []Answer{{Picks: []string{"SQLite"}, Custom: "file is enough"}}}
	if err := b.Resolve(q.ID, want); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.Action != ActionAnswer || got.Answers[0].Picks[0] != "SQLite" || got.Answers[0].Custom != "file is enough" {
		t.Fatalf("got %+v", got)
	}
	if b.ForSession("s1") != nil {
		t.Fatal("answered question still held")
	}
}

func TestResolveRejectsAnswersTheQuestionDoesNotOffer(t *testing.T) {
	b := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go b.Ask(ctx, "s1", "acp", []sdk.HeldQuestionItem{dbQuestion(false)})
	q := waitHeld(t, b, "s1")
	for name, out := range map[string]Outcome{
		"unknown action":   {Action: "allow"},
		"too few answers":  {Action: ActionAnswer},
		"label not offer":  {Action: ActionAnswer, Answers: []Answer{{Picks: []string{"MySQL"}}}},
		"two picks single": {Action: ActionAnswer, Answers: []Answer{{Picks: []string{"Postgres", "SQLite"}}}},
		"skip with answer": {Action: ActionSkip, Answers: []Answer{{}}},
	} {
		if err := b.Resolve(q.ID, out); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if b.ForSession("s1") == nil {
		t.Fatal("a rejected answer released the question")
	}
}

func TestAskRefusesQuestionsItCannotShow(t *testing.T) {
	b := New(nil)
	for name, qs := range map[string][]sdk.HeldQuestionItem{
		"none":       nil,
		"no options": {{Question: "Why?"}},
		"no text":    {{Options: []sdk.DetectedOption{{Label: "a"}}}},
	} {
		if _, ok := b.Ask(context.Background(), "s1", "hook", qs); ok {
			t.Errorf("%s: Ask returned an answer", name)
		}
	}
}

func TestAskEndsWithItsContext(t *testing.T) {
	b := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, ok := b.Ask(ctx, "s1", "hook", []sdk.HeldQuestionItem{dbQuestion(true)}); ok {
		t.Fatal("expired ask returned an answer")
	}
	if b.ForSession("s1") != nil {
		t.Fatal("expired question still held")
	}
}
