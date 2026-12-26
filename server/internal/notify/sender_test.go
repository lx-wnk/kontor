package notify

import (
	"context"
	"encoding/json"
	"errors"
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
		assert.Equal(t, []Message{{Event: EventNeedsYou, Key: "blocked:s1", Title: "Permission needed", Body: "kontor: Bash"}}, f.taken())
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

func TestABurstBecomesOneSummary(t *testing.T) {
	run(t, nil, Events, func(f *fixture) {
		for _, id := range []string{"a", "b", "c"} {
			f.taskEvent(taskWith(id, "implementation", "failed", "needsUser"))
			f.pass(200 * time.Millisecond) // the events of one burst are never simultaneous
		}
		f.taskEvent(taskWith("d", "done", "done"))
		f.pass(longEnough)
		assert.Equal(t, []Message{{Event: EventSummary, Key: EventSummary, Title: "3 failed, 1 finished", Body: "Task a, Task b, Task c and 1 more"}}, f.taken())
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
		"terminal prompt":           {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalPermission: true, PendingToolUse: call}, "blocked:s|p"},
		"terminal prompt, its call": {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalPermission: true, PendingToolUse: call, TerminalPermissionToolUseID: "t1"}, "blocked:s|p: Write"},
		"question on screen":        {sdk.Agent{SessionID: "s", ProjectName: "p", PendingQuestion: &sdk.DetectedQuestion{Question: "Use the token abc?"}, AwaitingTerminalPermission: true}, "question:s|p"},
		"dialog":                    {sdk.Agent{SessionID: "s", ProjectName: "p", AwaitingTerminalDialog: true}, "dialog:s|p"},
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

func TestEventsCoverEveryItem(t *testing.T) {
	for _, stage := range []string{"done", "on_hold", "implementation"} {
		it, ok := taskItem(task{ID: "a", CurrentStage: stage, NeedsUser: true})
		require.True(t, ok)
		assert.True(t, slices.Contains(Events, it.event))
	}
}
