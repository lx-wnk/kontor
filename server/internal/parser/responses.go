package parser

import (
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/pricing"
)

// MessageUsage is the `usage` object of an assistant message, the one shape every
// JSONL reader decodes it into.
type MessageUsage struct {
	InputTokens         int `json:"input_tokens"`
	OutputTokens        int `json:"output_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
	CacheCreation       struct {
		OneHour int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

// Response is one answer of the model: a single billed request.
type Response struct {
	At    time.Time // of its first line, so a response never moves to a later day
	Usage sdk.TokenUsage
	Cost  pricing.Cost
	ID    string // message.id; empty when the line has none
}

// Responses collects the responses of a session. Claude Code writes an
// answer with several content blocks as several lines that repeat the message.id
// and the usage, so everything that counts tokens or cost counts through here: a
// repeated id replaces its usage instead of adding to it. A line without an id is
// a response of its own.
type Responses struct {
	list []Response
	byID map[string]int
}

// Add books one assistant line; a line without usage is ignored.
func (r *Responses) Add(id string, at time.Time, model string, u *MessageUsage) {
	if u == nil {
		return
	}
	usage := sdk.TokenUsage{
		InputTokens:         u.InputTokens,
		OutputTokens:        u.OutputTokens,
		CacheCreationTokens: u.CacheCreationTokens,
		CacheReadTokens:     u.CacheReadTokens,
	}
	resp := Response{ID: id, At: at, Usage: usage, Cost: pricing.ResponseCost(usage, u.CacheCreation.OneHour, model)}
	if i, seen := r.byID[id]; seen {
		resp.At = r.list[i].At
		r.list[i] = resp
		return
	}
	r.append(resp)
}

func (r *Responses) append(resp Response) {
	if resp.ID != "" {
		if r.byID == nil {
			r.byID = make(map[string]int)
		}
		r.byID[resp.ID] = len(r.list)
	}
	r.list = append(r.list, resp)
}

// Merge adds the responses of another file. A subagent log can repeat responses of
// its parent and a forked session those of its original, so an id that is already
// there is skipped.
func (r *Responses) Merge(other *Responses) {
	for _, resp := range other.list {
		if _, seen := r.byID[resp.ID]; !seen {
			r.append(resp)
		}
	}
}

// All returns the responses in file order.
func (r *Responses) All() []Response { return r.list }

// Total sums the usage and the cost of the responses from since on; the zero time
// means all of them. A response without a timestamp always counts.
func (r *Responses) Total(since time.Time) (usage sdk.TokenUsage, cost pricing.Cost) {
	for _, resp := range r.list {
		if !resp.At.IsZero() && resp.At.Before(since) {
			continue
		}
		usage.InputTokens += resp.Usage.InputTokens
		usage.OutputTokens += resp.Usage.OutputTokens
		usage.CacheCreationTokens += resp.Usage.CacheCreationTokens
		usage.CacheReadTokens += resp.Usage.CacheReadTokens
		cost.Add(resp.Cost)
	}
	return usage, cost
}
