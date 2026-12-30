package notify

import (
	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/agentbroadcast"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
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
	// session marks an item seen in a scan of the sessions, which can miss one.
	session bool
	wait    wait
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
	RefineStatus          *string `json:"refineStatus"`
	WaitReason            string  `json:"waitReason"`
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
	case t.CurrentStage == "done" && t.NeedsUser:
		it.title = "Pull request needs you"
	case t.CurrentStage == "done":
		it.event, it.key, it.title = EventTaskFinished, "finished:"+t.ID, "Task finished"
	case status == "failed":
		it.event, it.key, it.title = EventTaskFailed, "failed:"+t.ID, "Task failed"
	case t.HasPendingPermissions:
		it.title = "Permission needed"
	case status == "awaiting_user" && t.CurrentStage == "plan_review":
		it.title = "Plan ready for review"
	case (status == "awaiting_user" || t.NeedsUser) && t.CurrentStage == "backlog":
		// The run waits all through the refinement; the assistant works in between.
		if t.RefineStatus != nil && *t.RefineStatus == "refining" {
			return item{}, false
		}
		it.title = "Refinement waits for you"
	case status == "awaiting_user" && t.WaitReason == mailapproval.WaitReason:
		it.title = "Mail waits for your approval"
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
			event: EventNeedsYou, key: "capability:" + d.ID,
			title: "Permission needed", body: name(d.Capability),
		}
	}
	return out
}

// dialogOpen stands in for the text of a dialog, which has none.
const dialogOpen = "\x00dialog"

func agentItem(a *sdk.Agent) (item, bool) {
	who := a.PipelineTaskTitle
	if who == "" {
		who = a.ProjectName
	}
	it := item{event: EventNeedsYou, key: "session:" + a.SessionID, body: name(who), session: true}
	if a.PipelineTaskID != "" {
		it.key = taskKey(a.PipelineTaskID)
	}
	running := a.Status != sdk.AgentStatusFinished
	switch {
	case a.HeldQuestion != nil, a.PendingQuestion != nil, a.PendingConfirm != nil, a.WaitingFor == sdk.AgentWaitReasonQuestion:
		it.title = "Question waiting"
	case running && len(a.HeldPermissions) > 0:
		it.title = "Permission needed"
		it.body += ": " + name(a.HeldPermissions[0].Tool)
	case running && a.AwaitingTerminalPermission:
		it.title = "Permission needed"
		// Any other open call may not be the one the prompt is about.
		if call := a.PendingToolUse; call != nil && call.ID == a.TerminalPermissionToolUseID {
			it.body += ": " + name(call.Tool)
		}
	case a.AwaitingTerminalDialog:
		it.title = "A dialog is open in a terminal"
	default:
		return item{}, false
	}
	it.wait = waitOf(a)
	return it, true
}

func waitOf(a *sdk.Agent) wait {
	w := wait{notice: a.TerminalPermissionAt}
	if a.WaitingFor != "" {
		w.notice, w.reported = a.WaitingSince, true
	}
	held := func(id, at string) {
		w.ids = append(w.ids, id)
		if w.asked == "" || at < w.asked {
			w.asked = at
		}
	}
	if q := a.HeldQuestion; q != nil {
		held(q.ID, q.RequestedAt)
		for _, item := range q.Questions {
			w.texts = append(w.texts, item.Question)
		}
	}
	for _, p := range a.HeldPermissions {
		held(p.ID, p.RequestedAt)
	}
	if q := a.PendingQuestion; q != nil {
		w.texts = append(w.texts, q.Question)
	} else if a.AwaitingTerminalDialog {
		w.texts = append(w.texts, dialogOpen)
	}
	if !w.reported && w.notice < w.asked {
		w.notice = "" // left over from an earlier prompt
	}
	return w
}

// name makes a title, project or tool name safe to show: agents choose them.
func name(s string) string {
	kept, dropped := sanitize.ForDisplayCapped(s, maxNameRunes)
	if dropped > 0 {
		kept += "…"
	}
	return kept
}
