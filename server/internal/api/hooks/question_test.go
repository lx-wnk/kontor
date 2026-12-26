package hooks

import (
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

func askBody(sessionID string) map[string]any {
	b := promptBody(sessionID, askUserQuestionTool, "")
	b["tool_input"] = map[string]any{"questions": []any{
		map[string]any{"question": "Which database?", "header": "DB", "multiSelect": false, "options": []any{
			map[string]any{"label": "Postgres", "description": "server"}, map[string]any{"label": "SQLite"},
		}},
		map[string]any{"question": "Which caches?", "header": "Cache", "multiSelect": true, "options": []any{
			map[string]any{"label": "Redis"}, map[string]any{"label": "None"},
		}},
	}}
	return b
}

func heldFor(t *testing.T, b *heldquestion.Broker, sid string) *sdk.HeldQuestion {
	t.Helper()
	for range 400 {
		if q := b.ForSession(sid); q != nil {
			return q
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("question was never held")
	return nil
}

func TestAQuestionIsAnsweredThroughUpdatedInput(t *testing.T) {
	h := newBridgeHandler(t)
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true) }()

	q := heldFor(t, b, "s1")
	if q.Source != "hook" || len(q.Questions) != 2 || !q.Questions[1].MultiSelect || q.Questions[0].Options[0].Description != "server" {
		t.Fatalf("held = %+v", q)
	}
	if err := b.Resolve(q.ID, heldquestion.Outcome{Action: heldquestion.ActionAnswer, Answers: []heldquestion.Answer{
		{Picks: []string{"SQLite"}, Custom: "tests only"},
		{Picks: []string{"Redis"}, Custom: `Valkey, "maybe"`},
	}}); err != nil {
		t.Fatal(err)
	}
	decision := decisionOf(t, <-done)
	if decision["behavior"] != "allow" {
		t.Fatalf("decision = %v", decision)
	}
	input, _ := decision["updatedInput"].(map[string]any)
	if _, kept := input["questions"]; !kept {
		t.Fatal("updatedInput dropped the questions the tool needs")
	}
	wantAnswers := map[string]any{"Which database?": "SQLite", "Which caches?": `Redis, "Valkey, \"maybe\""`}
	if !reflect.DeepEqual(input["answers"], wantAnswers) {
		t.Fatalf("answers = %v, want %v", input["answers"], wantAnswers)
	}
	wantNotes := map[string]any{"Which database?": map[string]any{"notes": "tests only"}}
	if !reflect.DeepEqual(input["annotations"], wantNotes) {
		t.Fatalf("annotations = %v, want %v", input["annotations"], wantNotes)
	}
}

func TestQuestionSkippedInTheDashboardReachesTheToolUnanswered(t *testing.T) {
	h := newBridgeHandler(t)
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true) }()
	q := heldFor(t, b, "s1")
	if err := b.Resolve(q.ID, heldquestion.Outcome{Action: heldquestion.ActionSkip}); err != nil {
		t.Fatal(err)
	}
	input, _ := decisionOf(t, <-done)["updatedInput"].(map[string]any)
	if got, _ := input["answers"].(map[string]any); got == nil || len(got) != 0 {
		t.Fatalf("answers = %v, want an empty object", input["answers"])
	}
}

func TestAQuestionNobodyAnswersIsLeftToTheTerminal(t *testing.T) {
	h := newBridgeHandler(t)
	if got := decisionOf(t, post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true)); got != nil {
		t.Fatalf("without a broker: %v, want no decision", got)
	}
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	if got := decisionOf(t, post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true)); got != nil {
		t.Fatalf("unanswered: %v, want no decision", got)
	}
	if q := b.ForSession("s1"); q != nil {
		t.Fatalf("still held: %+v", q)
	}
}
