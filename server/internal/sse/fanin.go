package sse

import (
	"bytes"
	"context"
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
// that topic's frames when the client reads slowly.
func FanIn(topics []Topic) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}

		cases := make([]reflect.SelectCase, 0, len(topics)+1)
		for _, t := range topics {
			ch := t.Source.Subscribe()
			defer t.Source.Unsubscribe(ch)
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ch)})
		}
		cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(r.Context().Done())})

		// Headers go out only once every topic is subscribed: the client refetches
		// when the connection opens, and nothing after that may be missed.
		WriteHeaders(w)
		flusher.Flush()

		for _, t := range topics {
			if t.Snapshot == nil {
				continue
			}
			if frame := t.Snapshot(r.Context()); frame != nil {
				writeTopicFrame(w, t.Name, frame)
				flusher.Flush()
			}
		}

		for {
			i, v, ok := reflect.Select(cases)
			if !ok { // client gone, or a broadcaster closed the subscription
				return
			}
			writeTopicFrame(w, topics[i].Name, v.Bytes())
			flusher.Flush()
		}
	}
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
