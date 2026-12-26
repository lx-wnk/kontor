package notify

import (
	"slices"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/agentbroadcast"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
)

// The events a user can switch on. Each one names what the webhook sends as "event".
const (
	EventNeedsYou     = "needs_you"
	EventTaskFailed   = "task_failed"
	EventTaskFinished = "task_finished"
)

// Events lists every event.
var Events = []string{EventNeedsYou, EventTaskFailed, EventTaskFinished}

const maxNameRunes = 120

// item is one thing worth a notification. Items follow the client's needs-you
// rule (rankNextThings in src/features/mission/composables/useNextThing.ts),
// with one key per task, so an agent's question and its task's stop are one item.
type item struct {
	event string
	key   string
	title string
	body  string
	// refs name the requests behind the item. An item whose refs all changed is a
	// new one, even when no frame showed the gap between the two.
	refs []string
}

// task is the part of an enriched task (api/tasks.EnrichedTask on the wire) the rule reads.
type task struct {
	ID                    string  `json:"id"`
	Title                 string  `json:"title"`
	CurrentStage          string  `json:"currentStage"`
	LatestStageRunStatus  *string `json:"latestStageRunStatus"`
	NeedsUser             bool    `json:"needsUser"`
	HasPendingPermissions bool    `json:"hasPendingPermissions"`
	IsUnsatisfiable       bool    `json:"isUnsatisfiable"`
}

func taskKey(id string) string { return "task:" + id }

func taskItem(t task) (item, bool) {
	status := ""
	if t.LatestStageRunStatus != nil {
		status = *t.LatestStageRunStatus
	}
	it := item{event: EventNeedsYou, key: taskKey(t.ID), body: name(t.Title)}
	switch {
	case t.CurrentStage == "cancelled":
		return item{}, false
	case t.CurrentStage == "done":
		it.event, it.key, it.title = EventTaskFinished, "finished:"+t.ID, "Task finished"
	case status == "failed":
		it.event, it.key, it.title = EventTaskFailed, "failed:"+t.ID, "Task failed"
	case t.HasPendingPermissions:
		it.title = "Permission needed"
	case status == "awaiting_user" && t.CurrentStage == "plan_review":
		it.title = "Plan ready for review"
	case status == "awaiting_user":
		it.title = "Task needs your input"
	case t.NeedsUser:
		it.title = "Task on hold"
	case t.IsUnsatisfiable:
		it.title = "Task cannot start: a task it depends on did not finish"
	default:
		return item{}, false
	}
	return it, true
}

func frameItems(f agentbroadcast.Frame) map[string]item {
	out := make(map[string]item)
	for i := range f.Agents {
		if it, ok := agentItem(&f.Agents[i]); ok {
			out[it.key] = it
		}
	}
	for _, d := range f.PendingCapabilityDecisions {
		out["capability:"+d.ID] = item{
			event: EventNeedsYou, key: "capability:" + d.ID, refs: []string{d.ID},
			title: "Permission needed", body: name(d.Capability),
		}
	}
	return out
}

func agentItem(a *sdk.Agent) (item, bool) {
	who := a.PipelineTaskTitle
	if who == "" {
		who = a.ProjectName
	}
	it := item{event: EventNeedsYou, body: name(who)}
	kind := ""
	switch {
	case a.HeldQuestion != nil:
		kind, it.title, it.refs = "question", "Question waiting", []string{a.HeldQuestion.ID}
	case a.PendingQuestion != nil, a.PendingConfirm != nil:
		kind, it.title = "question", "Question waiting"
	case a.Status != sdk.AgentStatusFinished && len(a.HeldPermissions) > 0:
		kind, it.title = "blocked", "Permission needed"
		it.body += ": " + name(a.HeldPermissions[0].Tool)
		for _, p := range a.HeldPermissions {
			it.refs = append(it.refs, p.ID)
		}
	case a.Status != sdk.AgentStatusFinished && a.AwaitingTerminalPermission:
		kind, it.title, it.refs = "blocked", "Permission needed", []string{a.TerminalPermissionAt}
		// Any other open call may not be the one the prompt is about.
		if call := a.PendingToolUse; call != nil && call.ID == a.TerminalPermissionToolUseID {
			it.body += ": " + name(call.Tool)
		}
	case a.AwaitingTerminalDialog:
		kind, it.title = "dialog", "A dialog is open in a terminal"
	default:
		return item{}, false
	}
	it.key = kind + ":" + a.SessionID
	if a.PipelineTaskID != "" {
		it.key = taskKey(a.PipelineTaskID)
	}
	return it, true
}

// name makes a title, project or tool name safe to show: agents choose them.
func name(s string) string {
	kept, dropped := sanitize.ForDisplayCapped(s, maxNameRunes)
	if dropped > 0 {
		kept += "…"
	}
	return kept
}

// sameRequest reports whether b can be the item a already was.
func sameRequest(a, b []string) bool {
	return len(a) == 0 || len(b) == 0 || slices.ContainsFunc(b, func(r string) bool { return slices.Contains(a, r) })
}
