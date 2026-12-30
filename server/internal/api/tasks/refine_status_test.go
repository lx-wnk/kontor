package tasks

import (
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/taskcontrol"
)

type stubRefineReader struct {
	status, errMsg string
	at             time.Time
}

func (s stubRefineReader) State(string) (string, string) { return s.status, s.errMsg }
func (s stubRefineReader) ChangedAt(string) time.Time    { return s.at }

// The backlog stage run waits for the user all through the refinement; the user
// is needed only while the assistant is not working.
func TestApplyRefineStatus_BacklogNeedsTheUserOnlyBetweenRuns(t *testing.T) {
	awaiting, since, replied := "awaiting_user", time.Now().Add(-time.Hour), time.Now()
	task := func(stage string) *EnrichedTask {
		return &EnrichedTask{
			TaskResponse: TaskResponse{CurrentStage: stage}, LatestStageRunStatus: &awaiting,
			NeedsUser: true, NeedsUserSince: &since, WaitReason: "Refinement chat in progress",
		}
	}
	apply := func(e *EnrichedTask, status string) *EnrichedTask {
		(&Handler{refineReader: stubRefineReader{status: status, at: replied}}).applyRefineStatus(e, "t")
		return e
	}

	e := apply(task("backlog"), "refining")
	if e.NeedsUser || e.NeedsUserSince != nil || e.WaitReason != "" {
		t.Fatalf("a refining task needs nobody, got needsUser=%v since=%v reason=%q", e.NeedsUser, e.NeedsUserSince, e.WaitReason)
	}
	for _, status := range []string{"none", "draft_ready", "failed"} {
		e = apply(task("backlog"), status)
		if !e.NeedsUser || !e.NeedsUserSince.Equal(replied) || strings.Contains(e.WaitReason, "in progress") || e.WaitReason == "" {
			t.Fatalf("%s: got needsUser=%v since=%v reason=%q", status, e.NeedsUser, e.NeedsUserSince, e.WaitReason)
		}
	}
	if e = apply(task("implementation"), "refining"); !e.NeedsUser || !e.NeedsUserSince.Equal(since) {
		t.Fatal("the refine status says nothing about a later stage")
	}
	e = task("backlog")
	e.HasPendingPermissions = true
	if !apply(e, "refining").NeedsUser {
		t.Fatal("a pending permission still needs the user")
	}
}

// A task created in the UI has no stage run in the backlog. Its draft waits for the user all the same.
func TestApplyRefineStatus_BacklogWithoutARunNeedsTheUserOnceTheRefinementStopped(t *testing.T) {
	replied := time.Now()
	apply := func(status string) *EnrichedTask {
		e := &EnrichedTask{TaskResponse: TaskResponse{CurrentStage: "backlog"}}
		(&Handler{refineReader: stubRefineReader{status: status, at: replied}}).applyRefineStatus(e, "t")
		return e
	}
	for _, status := range []string{"none", "refining"} {
		if e := apply(status); e.NeedsUser || e.NeedsUserSince != nil || e.WaitReason != "" {
			t.Fatalf("%s: got needsUser=%v since=%v reason=%q", status, e.NeedsUser, e.NeedsUserSince, e.WaitReason)
		}
	}
	for _, status := range []string{"draft_ready", "failed"} {
		e := apply(status)
		if !e.NeedsUser || e.NeedsUserSince == nil || !e.NeedsUserSince.Equal(replied) || e.WaitReason == "" {
			t.Fatalf("%s: got needsUser=%v since=%v reason=%q", status, e.NeedsUser, e.NeedsUserSince, e.WaitReason)
		}
		if a := e.AvailableActions[0]; a.Action != taskcontrol.ActionApproveSpec || !a.Enabled {
			t.Fatalf("%s: the spec must stay approvable, got %+v", status, a)
		}
	}
}

func TestApplyRefineStatus_SetsFields(t *testing.T) {
	h := &Handler{refineReader: stubRefineReader{status: "refining"}}
	e := &EnrichedTask{}
	h.applyRefineStatus(e, "t")
	if e.RefineStatus == nil || *e.RefineStatus != "refining" {
		t.Fatalf("expected RefineStatus=refining, got %v", e.RefineStatus)
	}
	if e.RefineError != nil {
		t.Fatalf("expected RefineError=nil, got %v", e.RefineError)
	}
}

func TestApplyRefineStatus_SetsErrorField(t *testing.T) {
	h := &Handler{refineReader: stubRefineReader{status: "failed", errMsg: "context deadline exceeded"}}
	e := &EnrichedTask{}
	h.applyRefineStatus(e, "t")
	if e.RefineStatus == nil || *e.RefineStatus != "failed" {
		t.Fatalf("expected RefineStatus=failed, got %v", e.RefineStatus)
	}
	if e.RefineError == nil || *e.RefineError != "context deadline exceeded" {
		t.Fatalf("expected RefineError=context deadline exceeded, got %v", e.RefineError)
	}
}

func TestApplyRefineStatus_NilReaderNoPanic(t *testing.T) {
	h := &Handler{}
	h.applyRefineStatus(&EnrichedTask{}, "t")
	// must not panic
}

func TestApplyRefineStatus_NilTaskNoPanic(t *testing.T) {
	h := &Handler{refineReader: stubRefineReader{status: "none"}}
	h.applyRefineStatus(nil, "t")
	// must not panic
}

// Regression: applyRefineStatus recomputes AvailableActions and must preserve
// the pending-permission count enrichOne resolved. Previously the recompute
// assumed zero pending perms, flipping the primary action away from
// approve_all_pending and defeating the stall rescue for blocked tasks.
func TestApplyRefineStatus_PreservesPendingPermsPrimary(t *testing.T) {
	h := &Handler{refineReader: stubRefineReader{status: "none"}}
	awaiting := "awaiting_user"
	e := &EnrichedTask{
		TaskResponse:         TaskResponse{CurrentStage: "implementation"},
		LatestStageRunStatus: &awaiting,
		NeedsUser:            true,
		pendingPermsCount:    3,
	}
	e.RecomputeAvailableActions()

	h.applyRefineStatus(e, "t")

	var primary string
	for _, a := range e.AvailableActions {
		if a.Primary {
			primary = a.Action
		}
	}
	if primary != taskcontrol.ActionApproveAllPending {
		t.Fatalf("expected primary=%q after applyRefineStatus, got %q", taskcontrol.ActionApproveAllPending, primary)
	}
}
