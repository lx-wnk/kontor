package hooks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

func askBody(sessionID string) map[string]any {
	b := preToolBody(sessionID, askUserQuestionTool, "")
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

func TestQuestionOfAnArmedSessionIsAnsweredThroughUpdatedInput(t *testing.T) {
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
	var resp struct {
		Out struct {
			Decision string         `json:"permissionDecision"`
			Input    map[string]any `json:"updatedInput"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal((<-done).Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Out.Decision != "allow" {
		t.Fatalf("decision = %q", resp.Out.Decision)
	}
	if _, kept := resp.Out.Input["questions"]; !kept {
		t.Fatal("updatedInput dropped the questions the tool needs")
	}
	wantAnswers := map[string]any{"Which database?": "SQLite", "Which caches?": `Redis, "Valkey, \"maybe\""`}
	if !reflect.DeepEqual(resp.Out.Input["answers"], wantAnswers) {
		t.Fatalf("answers = %v, want %v", resp.Out.Input["answers"], wantAnswers)
	}
	wantNotes := map[string]any{"Which database?": map[string]any{"notes": "tests only"}}
	if !reflect.DeepEqual(resp.Out.Input["annotations"], wantNotes) {
		t.Fatalf("annotations = %v, want %v", resp.Out.Input["annotations"], wantNotes)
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
	var resp map[string]map[string]any
	_ = json.Unmarshal((<-done).Body.Bytes(), &resp)
	input, _ := resp["hookSpecificOutput"]["updatedInput"].(map[string]any)
	if got, _ := input["answers"].(map[string]any); got == nil || len(got) != 0 {
		t.Fatalf("answers = %v, want an empty object", input["answers"])
	}
}

func TestQuestionGoesToTheTerminalUnlessTheSessionIsArmed(t *testing.T) {
	h := newBridgeHandler(t)
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	rec := post(t, h.PermissionRequest, "/api/hooks/permission", askBody("unarmed"), true)
	if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
		t.Fatalf("unarmed: %d %q, want no decision", rec.Code, rec.Body.String())
	}
	h.SetQuestions(nil)
	rec = post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true)
	if rec.Body.String() != "{}\n" {
		t.Fatalf("no broker: %q, want no decision", rec.Body.String())
	}
}

func TestQuestionsOnlyBridgeNeverHoldsAToolCall(t *testing.T) {
	h := newBridgeHandler(t)
	b := heldquestion.New(nil)
	h.SetQuestions(b)
	h.SetQuestionsOnly(true)

	rec := post(t, h.PermissionRequest, "/api/hooks/permission", preToolBody("s1", "Bash", "rm -rf build"), true)
	if rec.Body.String() != "{}\n" {
		t.Fatalf("armed Bash under questions-only: %q, want no decision", rec.Body.String())
	}
	done := make(chan struct{})
	go func() { post(t, h.PermissionRequest, "/api/hooks/permission", askBody("s1"), true); close(done) }()
	q := heldFor(t, b, "s1")
	if err := b.Resolve(q.ID, heldquestion.Outcome{Action: heldquestion.ActionSkip}); err != nil {
		t.Fatal(err)
	}
	<-done
}
