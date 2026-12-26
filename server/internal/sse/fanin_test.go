package sse

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// openFanIn connects to a FanIn server and returns a reader of its frames.
func openFanIn(t *testing.T, topics []Topic) (next func() string, disconnect func()) {
	t.Helper()
	srv := httptest.NewServer(FanIn(topics))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	res, err := srv.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	require.Equal(t, "text/event-stream; charset=utf-8", res.Header.Get("Content-Type"))

	body := bufio.NewReader(res.Body)
	return func() string {
		var frame strings.Builder
		for {
			line, err := body.ReadString('\n')
			require.NoError(t, err)
			if line == "\n" {
				return frame.String()
			}
			frame.WriteString(line)
		}
	}, cancel
}

func TestFanIn_NamesEachTopicAndSendsSnapshotsFirst(t *testing.T) {
	agents, tasks := NewBroadcaster(), NewBroadcaster()
	next, _ := openFanIn(t, []Topic{
		{Name: "agents", Source: agents, Snapshot: func(context.Context) []byte { return DataFrame([]byte("snap")) }},
		{Name: "tasks", Source: tasks},
		{Name: "empty", Source: NewBroadcaster(), Snapshot: func(context.Context) []byte { return nil }},
	})

	require.Equal(t, "event: agents\ndata: snap\n", next())

	tasks.Broadcast([]byte("t1"))
	require.Equal(t, "event: tasks\ndata: t1\n", next())
	agents.Broadcast([]byte("a1"))
	require.Equal(t, "event: agents\ndata: a1\n", next())
	agents.BroadcastComment(HeartbeatComment)
	require.Equal(t, ": heartbeat\n", next())
}

func TestFanIn_SubscribesBeforeTheHeadersArrive(t *testing.T) {
	tasks := NewBroadcaster()
	next, _ := openFanIn(t, []Topic{{Name: "tasks", Source: tasks}})
	// openFanIn returned, so the client has seen the connection open.
	tasks.Broadcast([]byte("t1"))
	require.Equal(t, "event: tasks\ndata: t1\n", next())
}

// Before the first tick the agents snapshot is a full process scan.
func TestFanIn_SlowSnapshotHoldsBackOnlyItsOwnTopic(t *testing.T) {
	agents, tasks := NewBroadcaster(), NewBroadcaster()
	scan := make(chan struct{})
	next, _ := openFanIn(t, []Topic{
		{Name: "agents", Source: agents, Snapshot: func(ctx context.Context) []byte {
			select {
			case <-scan:
			case <-ctx.Done():
			}
			return DataFrame([]byte("snap"))
		}},
		{Name: "tasks", Source: tasks},
	})

	agents.Broadcast([]byte("a1"))
	for range 2 * subscriberBufferSize {
		tasks.Broadcast([]byte("t"))
		require.Equal(t, "event: tasks\ndata: t\n", next())
	}
	close(scan)
	require.Equal(t, "event: agents\ndata: snap\n", next())
	require.Equal(t, "event: agents\ndata: a1\n", next())
}

func TestFanIn_SnapshotPanicLeavesTheStreamRunning(t *testing.T) {
	agents := NewBroadcaster()
	next, _ := openFanIn(t, []Topic{
		{Name: "agents", Source: agents, Snapshot: func(context.Context) []byte { panic("scan") }},
	})
	agents.Broadcast([]byte("a1"))
	require.Equal(t, "event: agents\ndata: a1\n", next())
}

func TestFanIn_DisconnectReleasesEveryTopic(t *testing.T) {
	before := runtime.NumGoroutine()
	topics := []Topic{}
	sources := []*Broadcaster{}
	for _, name := range []string{"agents", "tasks", "projects"} {
		b := NewBroadcaster()
		sources = append(sources, b)
		topics = append(topics, Topic{Name: name, Source: b})
	}
	topics[0].Snapshot = func(ctx context.Context) []byte { <-ctx.Done(); return nil }
	// Its own server, so closing it takes every HTTP goroutine down as well.
	srv := httptest.NewServer(FanIn(topics))
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	res, err := srv.Client().Do(req)
	require.NoError(t, err)
	for _, b := range sources {
		require.Equal(t, 1, b.SubscriberCount())
	}

	cancel()
	_ = res.Body.Close()
	for _, b := range sources {
		require.Eventually(t, func() bool { return b.SubscriberCount() == 0 }, 2*time.Second, 5*time.Millisecond)
	}
	srv.Close()
	// Polled by hand: require.Eventually runs its condition in a goroutine of its own.
	for i := 0; i < 200 && runtime.NumGoroutine() > before; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	require.LessOrEqual(t, runtime.NumGoroutine(), before)
}

// blockingWriter stalls its first body write until released, like a client that stopped reading.
type blockingWriter struct {
	*httptest.ResponseRecorder
	stalled chan struct{}
	release chan struct{}
	first   bool
}

func (b *blockingWriter) Write(p []byte) (int, error) {
	if !b.first {
		b.first = true
		close(b.stalled)
		<-b.release
	}
	return b.ResponseRecorder.Write(p)
}

func TestFanIn_FloodedTopicDoesNotDropFramesOfAnother(t *testing.T) {
	agents, tasks := NewBroadcaster(), NewBroadcaster()
	w := &blockingWriter{ResponseRecorder: httptest.NewRecorder(), stalled: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		FanIn([]Topic{{Name: "agents", Source: agents}, {Name: "tasks", Source: tasks}})(
			w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
	}()
	require.Eventually(t, func() bool { return tasks.SubscriberCount() == 1 }, 2*time.Second, time.Millisecond)

	agents.Broadcast([]byte("stall"))
	<-w.stalled
	for range 5 * subscriberBufferSize {
		agents.Broadcast([]byte("flood"))
	}
	for range subscriberBufferSize {
		tasks.Broadcast([]byte("task"))
	}
	close(w.release)

	// The recorder is not safe to read while the handler writes, so wait for both buffers to drain first.
	require.Eventually(t, func() bool { return buffered(agents) == 0 && buffered(tasks) == 0 }, 2*time.Second, time.Millisecond)
	cancel()
	<-done
	require.Equal(t, subscriberBufferSize, strings.Count(w.Body.String(), "event: tasks\ndata: task\n\n"))
}

func buffered(b *Broadcaster) int {
	n := 0
	for _, s := range b.snapshot() {
		n += len(s.ch)
	}
	return n
}
