// Package notify tells the user about things that wait for them, a failed task
// or a finished one, whether or not a browser tab is open.
package notify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lx-wnk/kontor/server/internal/agentbroadcast"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

const (
	// waitBeforeSend is how long an item must stay before it is worth a
	// notification, and the shortest time between two batches. Longer than a
	// background scan, which else could not show in time that it was answered.
	waitBeforeSend = agentbroadcast.BackgroundInterval + 5*time.Second
	// gather is how long a batch stays open for items that came just after its first one.
	gather = time.Second
	// goneGrace is how long a session's prompt may be missing and still be the
	// same one: longer than a background scan that failed, and than the terminal
	// takes to show a prompt that was held until it lapsed.
	goneGrace = agentbroadcast.BackgroundInterval + 5*time.Second
	// maxSingle is how many items of one batch get a notification each; more become one summary.
	maxSingle = 3
)

// EventSummary is the event of a notification that stands for a whole batch.
const EventSummary = "summary"

// EventTest is the event of "Send a test".
const EventTest = "test"

// Message is one notification. Its text holds titles, project names and tool
// names, never a prompt, a command line, a path or file contents.
type Message struct {
	Event string
	Key   string
	Title string
	Body  string
}

// Path is the page a click on the notification opens. Key names the task or
// session; src/utils/openTarget.ts reads it.
func (m Message) Path() string {
	if m.Key == "" || m.Event == EventSummary || m.Event == EventTest {
		return "/"
	}
	return "/?" + url.Values{"open": {m.Key}}.Encode()
}

// Channel is one way to reach the user.
type Channel struct {
	Name string
	// Unavailable says why the channel cannot work on this machine, "" when it can. Optional.
	Unavailable func() string
	Enabled     func(ctx context.Context) bool
	Send        func(ctx context.Context, m Message) error
}

// Result is the outcome of the last delivery on a channel.
type Result struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
}

// Options configures New.
type Options struct {
	Agents *sse.Broadcaster
	Tasks  *sse.TaskBroadcaster
	// TaskSnapshot returns all tasks as a JSON array of what a task event carries as payload.
	TaskSnapshot func(ctx context.Context) ([]byte, error)
	Enabled      func(event string) bool
	Channels     []Channel
}

// Sender watches the agent and task broadcasters and sends one notification per
// new item. It never scans on its own; it subscribes only while something is
// switched on, which is what keeps the agent scan going without a browser.
type Sender struct {
	opts    Options
	refresh chan struct{}
	sends   sync.WaitGroup

	mu   sync.Mutex
	last map[string]Result
}

// New builds a Sender; Run starts it.
func New(opts Options) *Sender {
	return &Sender{opts: opts, refresh: make(chan struct{}, 1), last: map[string]Result{}}
}

// Refresh makes the sender read its settings again.
func (s *Sender) Refresh() {
	select {
	case s.refresh <- struct{}{}:
	default: // one is already waiting
	}
}

// Run watches until ctx is done.
func (s *Sender) Run(ctx context.Context) {
	w := &watcher{s: s, known: map[string]*entry{}, tasks: map[string]item{}, agents: map[string]item{}}
	defer func() {
		w.stopTasks()
		w.stopAgents()
		s.sends.Wait()
	}()
	w.configure(ctx)
	for {
		var due <-chan time.Time
		if at, ok := w.nextDue(); ok {
			due = time.After(time.Until(at))
		}
		select {
		case <-ctx.Done():
			return
		case <-s.refresh:
			w.configure(ctx)
		case frame := <-w.taskFrames:
			w.onTaskFrame(ctx, frame)
		case frame := <-w.agentFrames:
			w.onAgentFrame(frame)
		case <-due:
			s.dispatch(ctx, w.flush())
		}
	}
}

// entry is an item the watcher has seen and that has not gone away.
type entry struct {
	item
	since time.Time
	// settled items need no notification (any more): sent, there before the
	// watch began, or their event is off.
	settled bool
	// goneAt is when a session's settled item went missing, zero while it is there.
	goneAt time.Time
}

// watcher is the state of one Run; only its goroutine touches it.
type watcher struct {
	s     *Sender
	known map[string]*entry

	tasks      map[string]item // by task ID
	taskFrames chan []byte
	tasksReady bool // the tasks that were already there are known

	agents      map[string]item // by item key
	agentFrames chan []byte
	agentsReady bool

	lastFlush time.Time
}

func (w *watcher) configure(ctx context.Context) {
	on := slices.ContainsFunc(Events, w.s.opts.Enabled) &&
		slices.ContainsFunc(w.s.opts.Channels, func(c Channel) bool { return c.Enabled(ctx) })

	switch {
	case on && w.taskFrames == nil:
		w.taskFrames = w.s.opts.Tasks.Subscribe() // before the snapshot, so nothing falls in between
		w.loadTasks(ctx)
	case !on:
		w.stopTasks()
	}

	agentsOn := on && w.s.opts.Enabled(EventNeedsYou)
	switch {
	case agentsOn && w.agentFrames == nil:
		w.agentFrames = w.s.opts.Agents.SubscribeBackground()
		// With a client connected the last frame is current, and an unchanged one
		// is not sent again. Without one it can be hours old: the next frame counts.
		if last := w.s.opts.Agents.LastFrame(); last != nil && w.s.opts.Agents.SubscriberCount() > 0 {
			w.onAgentFrame(sse.DataFrame(last))
		}
	case !agentsOn:
		w.stopAgents()
	}
}

func (w *watcher) stopTasks() {
	if w.taskFrames == nil {
		return
	}
	w.s.opts.Tasks.Unsubscribe(w.taskFrames)
	w.taskFrames, w.tasksReady = nil, false
	clear(w.tasks)
	w.sync(false)
}

func (w *watcher) stopAgents() {
	if w.agentFrames == nil {
		return
	}
	w.s.opts.Agents.Unsubscribe(w.agentFrames)
	w.agentFrames, w.agentsReady = nil, false
	clear(w.agents)
	w.sync(false)
}

func (w *watcher) loadTasks(ctx context.Context) {
	raw, err := w.s.opts.TaskSnapshot(ctx)
	var all []task
	if err == nil {
		err = json.Unmarshal(raw, &all)
	}
	if err != nil {
		slog.Warn("notify: reading the tasks failed, trying again on the next task event", "err", err)
		return
	}
	for _, t := range all {
		w.setTask(t)
	}
	w.tasksReady = true
	w.sync(true)
}

func (w *watcher) setTask(t task) {
	if it, ok := taskItem(t); ok {
		w.tasks[t.ID] = it
	} else {
		delete(w.tasks, t.ID)
	}
}

func (w *watcher) onTaskFrame(ctx context.Context, frame []byte) {
	if !w.tasksReady {
		w.loadTasks(ctx)
		return
	}
	data, ok := payloadOf(frame)
	if !ok {
		return
	}
	var ev struct {
		Type    string          `json:"type"`
		TaskID  string          `json:"taskId"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &ev); err != nil || ev.TaskID == "" {
		return
	}
	if ev.Type == "task_deleted" {
		delete(w.tasks, ev.TaskID)
		w.sync(false)
		return
	}
	// Other events on this stream (a schedule, a checkpoint) carry no task.
	var t task
	if json.Unmarshal(ev.Payload, &t) != nil || t.ID != ev.TaskID || t.CurrentStage == "" {
		return
	}
	w.setTask(t)
	w.sync(false)
}

func (w *watcher) onAgentFrame(frame []byte) {
	data, ok := payloadOf(frame)
	if !ok {
		return
	}
	var f agentbroadcast.Frame
	if err := json.Unmarshal(data, &f); err != nil {
		slog.Warn("notify: agent frame unreadable", "err", err)
		return
	}
	w.agents = frameItems(f)
	baseline := !w.agentsReady
	w.agentsReady = true
	w.sync(baseline)
}

// payloadOf strips the SSE framing; comment frames (heartbeats) carry none.
func payloadOf(frame []byte) ([]byte, bool) {
	return bytes.CutPrefix(bytes.TrimSpace(frame), []byte("data:"))
}

// sync compares the current items with the known ones. With baseline set, what
// is new was there before the watch began.
func (w *watcher) sync(baseline bool) {
	now := make(map[string]item, len(w.tasks)+len(w.agents))
	for _, it := range w.tasks {
		now[it.key] = it
	}
	maps.Copy(now, w.agents) // knows what the session waits for, so it wins over its task

	for key, old := range w.known {
		_, there := now[key]
		switch {
		case !there && old.session && old.settled && old.goneAt.IsZero():
			old.goneAt = time.Now()
		case !there && !old.session, !there && !old.settled, !old.goneAt.IsZero() && time.Since(old.goneAt) > goneGrace:
			delete(w.known, key)
		}
	}
	for key, it := range now {
		old, ok := w.known[key]
		if ok && (old.goneAt.IsZero() || it.session) && (!old.session || !it.session || old.wait.continues(it.wait)) {
			it.wait = old.wait.merge(it.wait)
			old.item, old.goneAt = it, time.Time{}
			continue
		}
		w.known[key] = &entry{item: it, since: time.Now(), settled: baseline || !w.s.opts.Enabled(it.event)}
	}
}

// nextDue is when the next batch goes out, false while nothing waits.
func (w *watcher) nextDue() (time.Time, bool) {
	var first time.Time
	for _, e := range w.known {
		if !e.settled && (first.IsZero() || e.since.Before(first)) {
			first = e.since
		}
	}
	if first.IsZero() {
		return first, false
	}
	if first.Before(w.lastFlush) {
		first = w.lastFlush
	}
	return first.Add(waitBeforeSend + gather), true
}

// flush settles every item that has waited long enough and returns what to send.
func (w *watcher) flush() []Message {
	var due []*entry
	for _, e := range w.known {
		if e.settled || time.Since(e.since) < waitBeforeSend {
			continue
		}
		e.settled = true
		if w.s.opts.Enabled(e.event) {
			due = append(due, e)
		}
	}
	slices.SortFunc(due, func(a, b *entry) int {
		return cmp.Or(a.since.Compare(b.since), cmp.Compare(a.key, b.key))
	})
	if len(due) > 0 {
		w.lastFlush = time.Now()
	}
	if len(due) > maxSingle {
		return []Message{summary(due)}
	}
	out := make([]Message, len(due))
	for i, e := range due {
		out[i] = Message{Event: e.event, Key: e.key, Title: e.title, Body: e.body}
	}
	return out
}

func summary(due []*entry) Message {
	count := map[string]int{}
	names := make([]string, 0, maxSingle)
	for _, e := range due {
		count[e.event]++
		if len(names) < maxSingle {
			names = append(names, e.body)
		}
	}
	var parts []string
	for _, p := range []struct{ event, words string }{
		{EventNeedsYou, "waiting for you"}, {EventTaskFailed, "failed"}, {EventTaskFinished, "finished"},
	} {
		if n := count[p.event]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, p.words))
		}
	}
	return Message{
		// Its own key: a browser replaces a notification with the same tag.
		Event: EventSummary, Key: fmt.Sprintf("%s:%d", EventSummary, time.Now().UnixMilli()),
		Title: strings.Join(parts, ", "),
		Body:  fmt.Sprintf("%s and %d more", strings.Join(names, ", "), len(due)-maxSingle),
	}
}

// dispatch hands msgs to every enabled channel. Each channel works on its own,
// so a slow or broken one holds up neither the others nor the watch.
func (s *Sender) dispatch(ctx context.Context, msgs []Message) {
	if len(msgs) == 0 {
		return
	}
	for _, c := range s.opts.Channels {
		s.sends.Go(func() {
			if !c.Enabled(ctx) {
				return
			}
			for _, m := range msgs {
				if r := s.send(ctx, c, m); !r.OK {
					slog.Warn("notify: delivery failed", "channel", c.Name, "err", r.Error)
				}
			}
		})
	}
}

func (s *Sender) send(ctx context.Context, c Channel, m Message) Result {
	r := Result{OK: true}
	if err := c.Send(ctx, m); err != nil {
		r.OK, r.Error = false, err.Error()
	}
	r.At = time.Now().UTC()
	s.mu.Lock()
	s.last[c.Name] = r
	s.mu.Unlock()
	return r
}

// Test sends a test notification on the named channel, switched on or not;
// false means there is no such channel.
func (s *Sender) Test(ctx context.Context, channel string) (Result, bool) {
	i := slices.IndexFunc(s.opts.Channels, func(c Channel) bool { return c.Name == channel })
	if i < 0 {
		return Result{}, false
	}
	return s.send(ctx, s.opts.Channels[i], Message{
		Event: EventTest, Key: EventTest, Title: "Test notification", Body: "Kontor can reach you here.",
	}), true
}

// Status is what Settings shows for one channel.
type Status struct {
	Channel     string `json:"channel"`
	Unavailable string `json:"unavailable,omitempty"`
	// SettingsURL opens the system setting that lifts Unavailable, where there is one.
	SettingsURL string  `json:"settingsUrl,omitempty"`
	Last        *Result `json:"last,omitempty"`
}

// Status lists every channel.
func (s *Sender) Status() []Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Status, len(s.opts.Channels))
	for i, c := range s.opts.Channels {
		out[i].Channel = c.Name
		if c.Unavailable != nil {
			out[i].Unavailable = c.Unavailable()
		}
		refused := out[i].Unavailable == notAllowed
		if refused {
			out[i].SettingsURL = settingsURL
		}
		// A refusal the user has lifted since is no longer worth showing.
		if r, ok := s.last[c.Name]; ok && (refused || r.Error != notAllowed) {
			out[i].Last = &r
		}
	}
	return out
}
