// Package agents provides HTTP handlers for the agent monitoring API.
package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

// Frames received from the broadcaster are fully-formed SSE frames
// (produced by Broadcaster.Broadcast / BroadcastComment).
// Handlers must write them raw — no additional "data: " prefix.

// GetAgentsFn is the function signature for retrieving the current agent list.
// Defined as a named type to allow substitution in tests.
type GetAgentsFn func(ctx context.Context) ([]sdk.Agent, error)

// Handler handles /api/agents HTTP requests.
type Handler struct {
	getAgents   GetAgentsFn
	broadcaster *sse.Broadcaster
}

// NewHandler creates a Handler with the given dependencies.
func NewHandler(getAgents GetAgentsFn, broadcaster *sse.Broadcaster) *Handler {
	return &Handler{getAgents: getAgents, broadcaster: broadcaster}
}

// List handles GET /api/agents — returns the current agent list as JSON.
// A nil slice is normalized to an empty slice so the frontend always receives [].
// Serves the broadcaster's last frame (PERF-LOW2) instead of a fresh scan when
// available, so a burst of requests costs one scan per broadcast tick rather
// than one per request. Falls back to a scan before the loop's first tick.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	agents, ok := h.agentsFromLastFrame()
	if !ok {
		var err error
		agents, err = h.getAgents(r.Context())
		if err != nil {
			return fmt.Errorf("get agents: %w", err)
		}
	}
	if agents == nil {
		agents = []sdk.Agent{}
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(agents)
}

// agentsFromLastFrame extracts the agent list from the broadcaster's last
// frame. Returns ok=false if no frame has been broadcast yet or the frame
// cannot be decoded, signalling the caller to fall back to a fresh scan.
func (h *Handler) agentsFromLastFrame() ([]sdk.Agent, bool) {
	frame := h.broadcaster.LastFrame()
	if frame == nil {
		return nil, false
	}
	var envelope struct {
		Agents []sdk.Agent `json:"agents"`
	}
	if err := json.Unmarshal(frame, &envelope); err != nil {
		return nil, false
	}
	return envelope.Agents, true
}

// snapshot is the frame that opens a stream, so a client doesn't wait for the
// first tick. PERF-LOW2: it reuses the broadcaster's last frame — already
// {agents, trend} shaped — instead of a fresh scan, and falls back to a scan
// before the first tick. Nil when that scan fails.
func (h *Handler) snapshot(ctx context.Context) []byte {
	if payload := h.broadcaster.LastFrame(); payload != nil {
		return sse.DataFrame(payload)
	}
	agents, err := h.getAgents(ctx)
	if err != nil {
		return nil
	}
	data, err := json.Marshal(map[string]any{"agents": agents, "trend": []any{}})
	if err != nil {
		return nil
	}
	return sse.DataFrame(data)
}

// Topic puts the agent list on the combined stream.
func (h *Handler) Topic() sse.Topic {
	return sse.Topic{Name: sse.TopicAgents, Source: h.broadcaster, Snapshot: h.snapshot}
}

// Stream handles GET /api/agents/stream — SSE endpoint.
// Sends the current agent list immediately, then on every broadcaster tick.
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	sse.WriteHeaders(w)

	if frame := h.snapshot(r.Context()); frame != nil {
		w.Write(frame) //nolint:errcheck
		flusher.Flush()
	}

	sub := h.broadcaster.Subscribe()
	defer h.broadcaster.Unsubscribe(sub)

	for {
		select {
		case data, ok := <-sub:
			if !ok {
				return
			}
			// data is a fully-formed SSE frame from the broadcaster — write raw.
			w.Write(data) //nolint:errcheck
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}
