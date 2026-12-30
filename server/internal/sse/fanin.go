package sse

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"reflect"
)

// Topic names on GET /api/stream: the SSE "event" field of every frame there.
// They MUST match SSE_TOPICS in src/composables/sseConnection.ts.
const (
	TopicAgents        = "agents"
	TopicAttention     = "attention"
	TopicTasks         = "tasks"
	TopicProjects      = "projects"
	TopicSpawners      = "spawners"
	TopicCloudSessions = "cloud-sessions"
	TopicPlanUsage     = "plan-usage"
	TopicSettings      = "settings"
)

// Topic is one broadcaster on the combined stream.
type Topic struct {
	Name   string
	Source interface {
		Subscribe() chan []byte
		Unsubscribe(ch chan []byte)
	}
	// Snapshot returns the frame a new subscriber gets first, nil for none. Optional.
	Snapshot func(ctx context.Context) []byte
}

// FanIn serves all topics on one connection, each data frame carrying its
// topic as the SSE event name. A browser allows six HTTP/1.1 connections per
// host, so one stream per topic starves every other request of the page.
//
// Each topic keeps its own subscriber buffer: a burst on one topic drops only
// that topic's frames when the client reads slowly. A topic's live frames wait
// for its own snapshot, never for another topic's.
func FanIn(topics []Topic) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}

		cases := make([]reflect.SelectCase, 0, len(topics)+1)
		live := make([]reflect.Value, 0, len(topics))
		for _, t := range topics {
			ch := t.Source.Subscribe()
			defer t.Source.Unsubscribe(ch)
			live = append(live, reflect.ValueOf(ch))
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: live[len(live)-1]})
		}
		cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(r.Context().Done())})

		// Headers go out only once every topic is subscribed: the client queries again
		// on every open, the first included, and nothing after that may be missed.
		WriteHeaders(w)
		flusher.Flush()

		for i, t := range topics {
			if t.Snapshot != nil {
				cases[i].Chan = reflect.ValueOf(startSnapshot(r.Context(), t))
			}
		}

		for {
			i, v, ok := reflect.Select(cases)
			if !ok { // client gone, or a broadcaster closed the subscription
				return
			}
			if frame := v.Bytes(); frame != nil {
				writeTopicFrame(w, topics[i].Name, frame)
				flusher.Flush()
			}
			cases[i].Chan = live[i] // the first frame may have been the snapshot
		}
	}
}

// startSnapshot takes t's snapshot in the background, because it can be a full
// process scan. The channel gets exactly one frame, nil when there is none.
func startSnapshot(ctx context.Context, t Topic) <-chan []byte {
	first := make(chan []byte, 1)
	go func() {
		var frame []byte
		defer func() {
			// The router's Recoverer does not cover this goroutine.
			if rec := recover(); rec != nil {
				slog.Error("sse: snapshot panicked", "topic", t.Name, "panic", rec)
			}
			first <- frame
		}()
		frame = t.Snapshot(ctx)
	}()
	return first
}

// writeTopicFrame names a data frame's topic; comment frames (heartbeats) pass unchanged.
func writeTopicFrame(w http.ResponseWriter, topic string, frame []byte) {
	if bytes.HasPrefix(frame, []byte("data:")) {
		w.Write([]byte("event: " + topic + "\n")) //nolint:errcheck
	}
	w.Write(frame) //nolint:errcheck
}

// DataFrame renders payload as an SSE data frame ("data: <payload>\n\n").
func DataFrame(payload []byte) []byte {
	frame := make([]byte, 0, len("data: ")+len(payload)+2)
	frame = append(frame, "data: "...)
	frame = append(frame, payload...)
	return append(frame, '\n', '\n')
}
