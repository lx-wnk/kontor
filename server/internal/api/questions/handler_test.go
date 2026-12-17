package questions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
)

func post(h *Handler, id, body string) int {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/questions/{id}", h.Answer)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/questions/"+id, strings.NewReader(body)))
	return rec.Code
}

func TestAnswerStatusCodes(t *testing.T) {
	b := heldquestion.New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan heldquestion.Outcome, 1)
	go func() {
		out, _ := b.Ask(ctx, "s1", "hook", []sdk.HeldQuestionItem{{Question: "Which?", Options: []sdk.DetectedOption{{Label: "a"}, {Label: "b"}}}})
		got <- out
	}()
	var q *sdk.HeldQuestion
	for q == nil {
		time.Sleep(5 * time.Millisecond)
		q = b.ForSession("s1")
	}
	h := New(b)
	if c := post(h, q.ID, "{"); c != http.StatusBadRequest {
		t.Errorf("bad JSON: %d", c)
	}
	if c := post(h, q.ID, `{"action":"answer","answers":[{"picks":["c"]}]}`); c != http.StatusBadRequest {
		t.Errorf("unoffered label: %d", c)
	}
	if c := post(h, "nope", `{"action":"skip"}`); c != http.StatusConflict {
		t.Errorf("unknown id: %d", c)
	}
	if c := post(h, q.ID, `{"action":"answer","answers":[{"picks":["b"]}]}`); c != http.StatusOK {
		t.Fatalf("valid answer: %d", c)
	}
	if out := <-got; out.Answers[0].Picks[0] != "b" {
		t.Fatalf("delivered %+v", out)
	}
	if c := post(h, q.ID, `{"action":"skip"}`); c != http.StatusConflict {
		t.Errorf("second answer: %d", c)
	}
}
