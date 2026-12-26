package history

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/parser"
)

// share is an estimated amount (USD or milliseconds) at a point in time.
type share struct {
	at     time.Time
	amount float64
}

// costMark is a cost-state line: the totals Claude reported once it had written
// everything up to at, the latest timestamp before the line (it has none itself).
type costMark struct {
	at    time.Time
	state *costState
}

// dayBook collects what one session used per local day.
type dayBook struct {
	days     map[string]*repo.AgentCostDay
	fallback time.Time // for lines without a timestamp
}

func (b *dayBook) day(at time.Time) *repo.AgentCostDay {
	if at.IsZero() {
		at = b.fallback
	}
	key := at.Local().Format(time.DateOnly)
	d, ok := b.days[key]
	if !ok {
		d = &repo.AgentCostDay{Day: key}
		b.days[key] = d
	}
	return d
}

// settle turns estimated shares into booked ones. A cost-state total is one
// number for the whole session, so the growth between two of them is spread over
// the shares in between in proportion to their estimates: a day then holds what
// Claude reported while it ran, and a later total never changes it. Shares after
// the last total stay estimates, unless complete says that it covers them too.
func settle(shares []share, marks []costMark, total func(*costState) float64, complete bool, book func(at time.Time, amount float64, by *costState)) {
	slices.SortStableFunc(shares, func(x, y share) int { return x.at.Compare(y.at) })
	var last float64
	for i, m := range marks {
		n := 0
		var sum float64
		for n < len(shares) && ((complete && i == len(marks)-1) || !shares[n].at.After(m.at)) {
			sum += shares[n].amount
			n++
		}
		span := shares[:n]
		shares = shares[n:]

		growth := total(m.state) - last
		if growth < 0 { // the counter started again
			growth = total(m.state)
		}
		last = total(m.state)
		if len(span) == 0 && growth != 0 {
			book(m.at, growth, m.state)
		}
		for _, s := range span {
			if sum > 0 {
				book(s.at, growth*s.amount/sum, m.state)
			} else {
				book(s.at, growth/float64(len(span)), m.state)
			}
		}
	}
	for _, s := range shares {
		book(s.at, s.amount, nil)
	}
}

// costDays splits a session into local days. responses are those of the session
// and its subagents; a line without a timestamp counts on the day of fallback.
func costDays(stats sessionStats, responses []parser.Response, fallback time.Time) []repo.AgentCostDay {
	b := dayBook{days: make(map[string]*repo.AgentCostDay), fallback: fallback}
	complete := !stats.CostStateStale
	costs := make([]share, 0, len(responses))
	for _, r := range responses {
		d := b.day(r.At)
		d.InputTokens += r.Usage.InputTokens
		d.OutputTokens += r.Usage.OutputTokens
		d.CacheReadTokens += r.Usage.CacheReadTokens
		d.CacheCreationTokens += r.Usage.CacheCreationTokens
		costs = append(costs, share{r.At, r.Cost.Total})
		reported := len(stats.marks) > 0 && (complete || !r.At.After(stats.marks[len(stats.marks)-1].at))
		d.CostUnknownModel = d.CostUnknownModel || r.Cost.Unknown && !reported
	}
	settle(costs, stats.marks, func(c *costState) float64 { return c.TotalCostUSD }, complete,
		func(at time.Time, usd float64, by *costState) {
			d := b.day(at)
			d.CostUSD += usd
			d.CostUnknownModel = d.CostUnknownModel || by != nil && by.UnknownModelCost
		})
	ms := make(map[string]float64)
	settle(stats.ticks, stats.marks, func(c *costState) float64 { return float64(c.APIDurationMs + c.ToolDurationMs) }, complete,
		func(at time.Time, amount float64, _ *costState) { ms[b.day(at).Day] += amount })

	days := make([]repo.AgentCostDay, 0, len(b.days))
	for _, d := range b.days {
		days = append(days, *d)
	}
	slices.SortFunc(days, func(x, y repo.AgentCostDay) int { return strings.Compare(x.Day, y.Day) })
	// Rounding the running sum keeps the days adding up to the total.
	var sum float64
	var booked int64
	for i := range days {
		sum += ms[days[i].Day]
		days[i].AgentMs = int64(math.Round(sum)) - booked
		booked += days[i].AgentMs
	}
	return days
}
