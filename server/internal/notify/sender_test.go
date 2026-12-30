package notify

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/agentbroadcast"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

// fixture runs a Sender inside a synctest bubble, so the wait costs no real time.
type fixture struct {
	t      *testing.T
	sender *Sender
	agents *sse.Broadcaster
	tasks  *sse.TaskBroadcaster

	mu    sync.Mutex
	on    map[string]bool
	sent  []Message
	saved []map[string]any
}

// run starts a sender with every event on; saved are the tasks that exist before it starts.
func run(t *testing.T, saved []map[string]any, events []string, body func(f *fixture), more ...Channel) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := &fixture{t: t, agents: sse.NewBroadcaster(), tasks: sse.NewTaskBroadcaster(sse.NewBroadcaster()), on: map[string]bool{}, saved: saved}
		for _, e := range events {
			f.on[e] = true
		}
		f.sender = New(Options{
			Agents: f.agents, Tasks: f.tasks,
			TaskSnapshot: func(context.Context) ([]byte, error) { return json.Marshal(f.saved) },
			Enabled: func(e string) bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				return f.on[e]
			},
			Channels: append([]Channel{{
				Name:    "recorder",
				Enabled: func(context.Context) bool { return true },
				Send: func(_ context.Context, m Message) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					f.sent = append(f.sent, m)
					return nil
				},
			}}, more...),
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); f.sender.Run(ctx) }()
		synctest.Wait()
		body(f)
		cancel()
		<-done
	})
}

func (f *fixture) agentFrame(agents ...sdk.Agent) {
	f.t.Helper()
	data, err := agentbroadcast.MarshalFrame(agents, nil)
	require.NoError(f.t, err)
	f.agents.Broadcast(data)
	synctest.Wait()
}

func (f *fixture) taskEvent(payload map[string]any) {
	f.tasks.Broadcast(sse.TaskEvent{Type: "task_updated", TaskID: payload["id"].(string), Payload: payload})
	synctest.Wait()
}

func (f *fixture) toggle(event string, on bool) {
	f.mu.Lock()
	f.on[event] = on
	f.mu.Unlock()
	f.sender.Refresh()
	synctest.Wait()
}

func (f *fixture) pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// taken returns what was sent since the last call.
func (f *fixture) taken() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func titles(msgs []Message) []string {
	out := []string{}
	for _, m := range msgs {
		out = append(out, m.Title)
	}
	return out
}

func taskWith(id, stage, status string, more ...string) map[string]any {
	m := map[string]any{"id": id, "title": "Task " + id, "currentStage": stage, "latestStageRunStatus": status}
	for _, k := range more {
		m[k] = true
	}
	return m
}

func question(session, id string) sdk.Agent {
	return sdk.Agent{SessionID: session, ProjectName: "kontor", HeldQuestion: &sdk.HeldQuestion{ID: id}}
}

func held(session string, ids ...string) sdk.Agent {
	a := sdk.Agent{SessionID: session, ProjectName: "kontor"}
	for _, id := range ids {
		secret := "rm -rf /home/me"
		a.HeldPermissions = append(a.HeldPermissions, sdk.PendingPermission{ID: id, Tool: "Bash", Pattern: &secret})
	}
	return a
}

// at is a time within one hour, in the form the agent fields carry.
func at(minute, second int) string {
	return time.Date(2026, 1, 1, 10, minute, second, 0, time.UTC).Format(time.RFC3339)
}

// asked is a session with one held permission per ID, all requested at the given time.
func asked(when string, ids ...string) sdk.Agent {
	a := held("s1", ids...)
	for i := range a.HeldPermissions {
		a.HeldPermissions[i].RequestedAt = when
	}
	return a
}

// prompting adds the notice that the session's terminal asks for a permission.
func prompting(a sdk.Agent, when string) sdk.Agent {
	a.AwaitingTerminalPermission, a.TerminalPermissionAt = true, when
	return a
}

func onScreen(question string) sdk.Agent {
	return sdk.Agent{SessionID: "s1", ProjectName: "kontor", PendingQuestion: &sdk.DetectedQuestion{Question: question}}
}

func heldQuestion(id, when string, questions ...string) sdk.Agent {
	a := question("s1", id)
	a.HeldQuestion.RequestedAt = when
	for _, q := range questions {
		a.HeldQuestion.Questions = append(a.HeldQuestion.Questions, sdk.HeldQuestionItem{Question: q})
	}
	return a
}

const longEnough = waitBeforeSend + gather + time.Second

func TestWhatWasThereAtTheStartSendsNothing(t *testing.T) {
	saved := []map[string]any{
		taskWith("a", "implementation", "awaiting_user", "needsUser"),
		taskWith("b", "implementation", "failed", "needsUser"),
		taskWith("c", "done", "done"),
	}
	run(t, saved, Events, func(f *fixture) {
		f.agentFrame(question("s1", "q1"))
		f.taskEvent(saved[0]) // the same state reported again
		f.pass(time.Minute)
		assert.Empty(t, f.taken())
	})
}

func TestANewItemSendsOnceAfterTheWait(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		f.agentFrame()
		f.agentFrame(held("s1", "p1"))
		f.pass(waitBeforeSend - time.Second)
		assert.Empty(t, f.taken(), "still inside the wait")
		f.pass(gather + 2*time.Second)
		assert.Equal(t, []Message{{Event: EventNeedsYou, Key: "session:s1", Title: "Permission needed", Body: "kontor: Bash"}}, f.taken())
		f.agentFrame(held("s1", "p1"))
		f.pass(time.Minute)
		assert.Empty(t, f.taken(), "the same item again")
	})
}

func TestAnItemAnsweredWithinTheWaitSendsNothing(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		f.agentFrame()
		f.agentFrame(question("s1", "q1"))
		f.pass(3 * time.Second)
		f.agentFrame(sdk.Agent{SessionID: "s1"})
		f.pass(time.Minute)
		assert.Empty(t, f.taken())
	})
}

func TestAnItemThatComesBackSendsAgain(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		for range 2 {
			f.taskEvent(taskWith("a", "on_hold", "on_hold", "needsUser"))
			f.pass(longEnough)
			assert.Equal(t, []string{"Task on hold"}, titles(f.taken()))
			f.taskEvent(taskWith("a", "implementation", "running"))
		}
	})
}

// The run of a backlog task waits for the user all the time, and a task made in the UI has none;
// the refinement says whose turn it is.
func TestARefinementNotifiesOnlyWhenTheAssistantStopped(t *testing.T) {
	for _, withRun := range []bool{true, false} {
		refinement := func(status string) map[string]any {
			task := taskWith("a", "backlog", "awaiting_user", "needsUser")
			task["refineStatus"] = status
			if !withRun {
				task["latestStageRunStatus"], task["needsUser"] = nil, status == "draft_ready"
			}
			return task
		}
		notifiesOnceTheAssistantStopped(t, refinement)
	}
}

func notifiesOnceTheAssistantStopped(t *testing.T, refinement func(status string) map[string]any) {
	t.Helper()
	run(t, []map[string]any{refinement("refining")}, Events, func(f *fixture) {
		for range 2 {
			f.taskEvent(refinement("refining"))
			f.pass(time.Minute)
			assert.Empty(t, f.taken(), "nobody has to do anything while it works")
			f.taskEvent(refinement("draft_ready"))
			f.pass(longEnough)
			assert.Equal(t, []string{"Refinement waits for you"}, titles(f.taken()))
		}
	})
}

func TestAClickOpensWhatTheMessageIsAbout(t *testing.T) {
	assert.Equal(t, "/?open=task%3Aa", Message{Event: EventNeedsYou, Key: "task:a"}.Path())
	assert.Equal(t, "/", Message{Event: EventSummary, Key: "summary:1"}.Path())
	assert.Equal(t, "/", Message{Event: EventTest, Key: EventTest}.Path())
}

// With no browser open the agents are scanned every BackgroundInterval.
func TestAPromptGoneAtTheNextBackgroundScanSendsNothing(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		idle := sdk.Agent{SessionID: "s1", ProjectName: "kontor"}
		f.agentFrame()
		f.agentFrame(prompting(idle, at(0, 6)))
		f.pass(agentbroadcast.BackgroundInterval + 3*time.Second) // the loop's own tick can add up to 3 s
		f.agentFrame(idle)
		f.pass(time.Minute)
		assert.Empty(t, f.taken())
	})
}

func TestTheNextRequestIsNewEvenWhenNoFrameShowedTheGap(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		f.agentFrame()
		f.agentFrame(held("s1", "p1", "p2"))
		f.pass(longEnough)
		assert.Len(t, f.taken(), 1)
		f.agentFrame(held("s1", "p2")) // p2 was already waiting
		f.pass(longEnough)
		assert.Empty(t, f.taken())
		f.agentFrame(held("s1", "p3"))
		f.pass(longEnough)
		assert.Len(t, f.taken(), 1)
	})
}

// One waiting prompt is one notification, whichever fields carry it and in
// whichever order they come and go; a new prompt of the same session is another.
func TestOneWaitingPromptIsOneNotification(t *testing.T) {
	idle := sdk.Agent{SessionID: "s1", ProjectName: "kontor"}
	p1, p2 := asked(at(0, 0), "p1"), asked(at(1, 0), "p2")
	for name, tc := range map[string]struct {
		frames []sdk.Agent
		want   int
	}{
		"held, then only in the terminal":     {[]sdk.Agent{p1, prompting(idle, at(0, 25))}, 1},
		"held, gap, then in the terminal":     {[]sdk.Agent{p1, idle, prompting(idle, at(0, 25))}, 1},
		"held and in the terminal at once":    {[]sdk.Agent{p1, prompting(p1, at(0, 6)), p1, prompting(idle, at(0, 6))}, 1},
		"in the terminal, then held too":      {[]sdk.Agent{prompting(idle, at(0, 6)), prompting(p1, at(0, 6)), p1}, 1},
		"in the terminal, then only held":     {[]sdk.Agent{prompting(idle, at(0, 6)), p1}, 1},
		"answered, the notice stays":          {[]sdk.Agent{prompting(p1, at(0, 6)), prompting(idle, at(0, 6)), idle}, 1},
		"the next one held, old notice stays": {[]sdk.Agent{prompting(p1, at(0, 6)), prompting(p2, at(0, 6)), prompting(p2, at(1, 6)), prompting(idle, at(1, 6))}, 2},
		"terminal, then a later one held":     {[]sdk.Agent{prompting(idle, at(0, 6)), prompting(p2, at(0, 6))}, 2},
		"the next one held at once":           {[]sdk.Agent{p1, p2}, 2},
		"the next one held after a gap":       {[]sdk.Agent{p1, idle, p2}, 2},
		"two terminal prompts":                {[]sdk.Agent{prompting(idle, at(0, 6)), prompting(idle, at(1, 6))}, 2},
		"two terminal prompts, gap":           {[]sdk.Agent{prompting(idle, at(0, 6)), idle, prompting(idle, at(1, 6))}, 2},

		"question held, then on screen":         {[]sdk.Agent{heldQuestion("q1", at(0, 0), "Which  one,\nA or B?", "Sure?"), onScreen("A or B?"), onScreen("Sure?")}, 1},
		"question held, then a terminal notice": {[]sdk.Agent{heldQuestion("q1", at(0, 0), "A?"), prompting(idle, at(0, 6))}, 1},
		"question answered, the notice stays":   {[]sdk.Agent{prompting(onScreen("A?"), at(0, 6)), prompting(idle, at(0, 6))}, 1},
		"another question on screen":            {[]sdk.Agent{onScreen("A?"), onScreen("B?")}, 2},
		"the same question asked again":         {[]sdk.Agent{heldQuestion("q1", at(0, 0), "A?"), heldQuestion("q2", at(1, 0), "A?")}, 2},
		"a question after a permission":         {[]sdk.Agent{prompting(p1, at(0, 6)), prompting(onScreen("A?"), at(0, 6))}, 2},
		"a permission after a dialog":           {[]sdk.Agent{{SessionID: "s1", AwaitingTerminalDialog: true}, prompting(idle, at(0, 6))}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, nil, Events, func(f *fixture) {
				f.agentFrame()
				sent := 0
				for _, a := range tc.frames {
					f.agentFrame(a)
					if reflect.DeepEqual(a, idle) { // the gap: one scan without the prompt
						f.pass(agentbroadcast.BackgroundInterval)
					} else {
						f.pass(longEnough)
					}
					sent += len(f.taken())
				}
				assert.Equal(t, tc.want, sent)
			})
		})
	}
}

func TestAScanThatMissesTheSessionsSendsNothingAgain(t *testing.T) {
	dialog := sdk.Agent{SessionID: "s1", AwaitingTerminalDialog: true}
	for name, a := range map[string]sdk.Agent{"permission": held("s1", "p1"), "question": onScreen("A?"), "dialog": dialog} {
		t.Run(name, func(t *testing.T) {
			run(t, nil, Events, func(f *fixture) {
				f.agentFrame()
				f.agentFrame(a)
				f.pass(longEnough)
				require.Len(t, f.taken(), 1)

				f.agentFrame() // e.g. lsof failed because one of the processes had just ended
				f.pass(agentbroadcast.BackgroundInterval)
				f.agentFrame(a)
				f.pass(longEnough)
				assert.Empty(t, f.taken())

				f.agentFrame()
				f.pass(time.Minute)
				f.agentFrame(a)
				f.pass(longEnough)
				assert.Len(t, f.taken(), 1, "gone for a minute, so it was answered")
			})
		})
	}
}

func TestATaskThatStopsAgainAfterASessionPromptIsNew(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		f.agentFrame()
		a := held("s1", "p1")
		a.PipelineTaskID = "a"
		f.agentFrame(a)
		f.pass(longEnough)
		require.Len(t, f.taken(), 1)
		f.agentFrame()
		f.taskEvent(taskWith("a", "on_hold", "on_hold", "needsUser"))
		f.pass(longEnough)
		assert.Equal(t, []string{"Task on hold"}, titles(f.taken()))
	})
}

func TestABurstBecomesOneSummary(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		for _, id := range []string{"a", "b", "c"} {
			f.taskEvent(taskWith(id, "implementation", "failed", "needsUser"))
			f.pass(200 * time.Millisecond) // the events of one burst are never simultaneous
		}
		f.taskEvent(taskWith("d", "done", "done"))
		f.pass(longEnough)
		first := f.taken()
		require.Len(t, first, 1)
		assert.Equal(t, Message{Event: EventSummary, Key: first[0].Key, Title: "3 failed, 1 finished", Body: "Task a, Task b, Task c and 1 more"}, first[0])

		for _, id := range []string{"e", "f", "g", "h"} {
			f.taskEvent(taskWith(id, "done", "done"))
		}
		f.pass(longEnough)
		second := f.taken()
		require.Len(t, second, 1)
		assert.NotEqual(t, first[0].Key, second[0].Key, "a browser replaces a notification with the same tag")
	})
}

func TestATaskAndItsSessionAreOneItem(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		f.agentFrame()
		a := question("s1", "q1")
		a.PipelineTaskID, a.PipelineTaskTitle = "a", "Task a"
		f.agentFrame(a)
		f.taskEvent(taskWith("a", "implementation", "awaiting_user", "needsUser"))
		f.pass(longEnough)
		assert.Equal(t, []Message{{Event: EventNeedsYou, Key: "task:a", Title: "Question waiting", Body: "Task a"}}, f.taken())
	})
}

func TestEachEventHasItsOwnSwitch(t *testing.T) {
	for event, want := range map[string]string{
		EventNeedsYou: "Plan ready for review", EventTaskFailed: "Task failed", EventTaskFinished: "Task finished",
	} {
		t.Run(event, func(t *testing.T) {
			run(t, nil, []string{event}, func(f *fixture) {
				f.taskEvent(taskWith("a", "plan_review", "awaiting_user", "needsUser"))
				f.taskEvent(taskWith("b", "finalization", "failed", "needsUser"))
				f.taskEvent(taskWith("c", "done", "done"))
				f.taskEvent(taskWith("d", "cancelled", "failed", "needsUser"))
				f.pass(longEnough)
				assert.Equal(t, []string{want}, titles(f.taken()))
			})
		})
	}
}

func TestSwitchingOnSendsNothingForWhatIsThere(t *testing.T) {
	run(t, nil, nil, func(f *fixture) {
		viewer := f.agents.Subscribe()
		defer f.agents.Unsubscribe(viewer)
		f.agentFrame(question("s1", "q1")) // unchanged, so no further frame would come
		assert.False(t, f.agents.HasBackground(), "nothing is on, so nothing keeps the scan going")

		f.saved = []map[string]any{taskWith("a", "implementation", "failed", "needsUser")}
		f.toggle(EventNeedsYou, true)
		assert.True(t, f.agents.HasBackground())
		f.toggle(EventTaskFailed, true)
		f.pass(time.Minute)
		assert.Empty(t, f.taken())

		f.agentFrame(question("s1", "q1"), question("s2", "q2"))
		f.pass(longEnough)
		assert.Len(t, f.taken(), 1, "only what came later")

		f.toggle(EventNeedsYou, false)
		assert.False(t, f.agents.HasBackground())
	})
}

func TestABrokenOrSlowChannelDoesNotAffectTheOthers(t *testing.T) {
	broken := Channel{
		Name: "broken", Enabled: func(context.Context) bool { return true },
		Send: func(context.Context, Message) error { return errors.New("no route") },
	}
	stuck := Channel{
		Name: "stuck", Enabled: func(context.Context) bool { return true },
		Send: func(ctx context.Context, _ Message) error { <-ctx.Done(); return ctx.Err() },
	}
	off := Channel{
		Name: "off", Enabled: func(context.Context) bool { return false },
		Send: func(context.Context, Message) error { t.Error("sent on a channel that is off"); return nil },
	}
	run(t, nil, Events, func(f *fixture) {
		for _, id := range []string{"a", "b"} {
			f.taskEvent(taskWith(id, "done", "done"))
			f.pass(longEnough)
			assert.Len(t, f.taken(), 1)
		}
		byName := map[string]*Result{}
		for _, s := range f.sender.Status() {
			byName[s.Channel] = s.Last
		}
		assert.True(t, byName["recorder"].OK)
		assert.Equal(t, "no route", byName["broken"].Error)
		assert.Nil(t, byName["stuck"])
		assert.Nil(t, byName["off"])
	}, broken, stuck, off)
}

func TestATestGoesToOneChannelEvenWhenItIsOff(t *testing.T) {
	var got []Message
	s := New(Options{Channels: []Channel{{
		Name: "webhook", Enabled: func(context.Context) bool { return false },
		Send: func(_ context.Context, m Message) error { got = append(got, m); return nil },
	}}})
	r, ok := s.Test(t.Context(), "webhook")
	require.True(t, ok)
	assert.True(t, r.OK)
	require.Len(t, got, 1)
	assert.Equal(t, EventTest, got[0].Event)
	_, ok = s.Test(t.Context(), "email")
	assert.False(t, ok)
}

func TestAgentItems(t *testing.T) {
	call := &sdk.PendingToolUse{ID: "t1", Tool: "Write", Pattern: "/home/me/secret"}
	for title, tc := range map[string]struct {
		agent sdk.Agent
		want  string
	}{
		"terminal prompt":           {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalPermission: true, PendingToolUse: call}, "session:s|p"},
		"terminal prompt, its call": {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalPermission: true, PendingToolUse: call, TerminalPermissionToolUseID: "t1"}, "session:s|p: Write"},
		"question on screen":        {sdk.Agent{SessionID: "s", ProjectName: "p", PendingQuestion: &sdk.DetectedQuestion{Question: "Use the token abc?"}, AwaitingTerminalPermission: true}, "session:s|p"},
		"dialog":                    {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalDialog: true}, "session:s|p"},
		"ended session":             {sdk.Agent{SessionID: "s", ProjectName: "p", Status: sdk.AgentStatusFinished, AwaitingTerminalPermission: true}, "|"},
		"working":                   {sdk.Agent{SessionID: "s", ProjectName: "p", PendingToolUse: call}, "|"},
	} {
		t.Run(title, func(t *testing.T) {
			it, _ := agentItem(&tc.agent)
			assert.Equal(t, tc.want, it.key+"|"+it.body)
		})
	}
}

func TestNamesAreOneSafeShortLine(t *testing.T) {
	assert.Equal(t, "a b", name("a\n\u202eb\x1b"))
	long := name(strings.Repeat("x", 500))
	assert.LessOrEqual(t, len([]rune(long)), maxNameRunes+1)
}

func TestFinishedTaskNeedsYouOnlyForItsPullRequest(t *testing.T) {
	it, _ := taskItem(task{ID: "a", CurrentStage: "done"})
	assert.Equal(t, EventTaskFinished, it.event)
	it, _ = taskItem(task{ID: "a", CurrentStage: "done", NeedsUser: true})
	assert.Equal(t, EventNeedsYou+" Pull request needs you", it.event+" "+it.title)
}

func TestEventsCoverEveryItem(t *testing.T) {
	for _, stage := range []string{"done", "on_hold", "implementation"} {
		it, ok := taskItem(task{ID: "a", CurrentStage: stage, NeedsUser: true})
		require.True(t, ok)
		assert.True(t, slices.Contains(Events, it.event))
	}
}

// A session that reports what it waits for gives each prompt a time of its own.
func TestReportedWaits(t *testing.T) {
	asks := func(reason sdk.AgentWaitReason, since string, change func(*sdk.Agent)) *sdk.Agent {
		a := &sdk.Agent{SessionID: "s", ProjectName: "p", Status: sdk.AgentStatusWaiting, StatusReported: true, WaitingFor: reason, WaitingSince: since}
		if reason == sdk.AgentWaitReasonPermission {
			a.AwaitingTerminalPermission, a.TerminalPermissionAt = true, since
		}
		if change != nil {
			change(a)
		}
		return a
	}
	const t1, t2 = "2026-12-26T18:00:01Z", "2026-12-26T18:00:05Z"
	question := func(text string) func(*sdk.Agent) {
		return func(a *sdk.Agent) { a.PendingQuestion = &sdk.DetectedQuestion{Question: text} }
	}
	held := func(a *sdk.Agent) {
		a.HeldQuestion = &sdk.HeldQuestion{ID: "q", RequestedAt: t1, Questions: []sdk.HeldQuestionItem{{Question: "Which?"}}}
	}
	cases := []struct {
		name      string
		old, next *sdk.Agent
		same      bool
	}{
		{"question read later off the terminal", asks(sdk.AgentWaitReasonQuestion, t1, nil), asks(sdk.AgentWaitReasonQuestion, t1, question("Which?")), true},
		{"second question of one form", asks(sdk.AgentWaitReasonQuestion, t1, question("Which?")), asks(sdk.AgentWaitReasonQuestion, t1, question("How many?")), true},
		{"held question lapses", asks(sdk.AgentWaitReasonQuestion, t1, held), asks(sdk.AgentWaitReasonQuestion, t1, nil), true},
		{"prompt in the second after a held one was answered", asks(sdk.AgentWaitReasonQuestion, "2026-12-26T18:00:01.2Z", held), asks(sdk.AgentWaitReasonPermission, "2026-12-26T18:00:01.8Z", nil), false},
		{"held question and its report in one second", asks(sdk.AgentWaitReasonQuestion, "2026-12-26T18:00:01.4Z", held), asks(sdk.AgentWaitReasonQuestion, "2026-12-26T18:00:01.4Z", nil), true},
		{"next question", asks(sdk.AgentWaitReasonQuestion, t1, nil), asks(sdk.AgentWaitReasonQuestion, t2, nil), false},
		{"permission after a question", asks(sdk.AgentWaitReasonQuestion, t1, nil), asks(sdk.AgentWaitReasonPermission, t2, nil), false},
		{"question after a permission", asks(sdk.AgentWaitReasonPermission, t1, nil), asks(sdk.AgentWaitReasonQuestion, t2, question("Which?")), false},
		{"prompt after an unidentified confirm screen", &sdk.Agent{SessionID: "s", PendingConfirm: &sdk.DetectedConfirm{}}, asks(sdk.AgentWaitReasonPermission, t2, nil), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old, ok1 := agentItem(c.old)
			next, ok2 := agentItem(c.next)
			if !ok1 || !ok2 {
				t.Fatalf("no item: %v %v", ok1, ok2)
			}
			if got := old.wait.continues(next.wait); got != c.same {
				t.Fatalf("continues = %v, want %v (%+v → %+v)", got, c.same, old.wait, next.wait)
			}
		})
	}
}

func TestATaskWaitingWithAMailSaysSo(t *testing.T) {
	status := "awaiting_user"
	it, _ := taskItem(task{ID: "a", CurrentStage: "job", NeedsUser: true, LatestStageRunStatus: &status, WaitReason: mailapproval.WaitReason})
	assert.Equal(t, "Mail waits for your approval", it.title)
}
