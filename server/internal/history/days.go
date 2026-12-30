package history

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

// share is an estimated amount (USD or milliseconds) at a point in time.
type share struct {
	at       time.Time
	amount   float64
	unpriced bool // the model has no known price, so amount is 0
	copied   bool // repeats the original of a forked session and is never booked
}

// costMark is a cost-state line: the totals Claude reported so far. The line has
// no timestamp itself, only the latest one before it (at) and the next one after
// it (until, zero while there is none).
type costMark struct {
	at, until time.Time
	state     *costState
}

// covers reports whether m includes usage at t. Reaching up to the next line takes
// in a subagent that ran on after the last line of the session.
func (m costMark) covers(t time.Time) bool { return !t.After(m.at) || t.Before(m.until) }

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

// spans cuts shares into those each mark reports first and, last, those after the
// final mark. complete says that the final mark covers these too.
func spans(shares []share, marks []costMark, complete bool) [][]share {
	slices.SortStableFunc(shares, func(x, y share) int { return x.at.Compare(y.at) })
	out := make([][]share, 0, len(marks)+1)
	for i, m := range marks {
		n := 0
		for n < len(shares) && (complete && i == len(marks)-1 || m.covers(shares[n].at)) {
			n++
		}
		out = append(out, shares[:n])
		shares = shares[n:]
	}
	return append(out, shares)
}

// settle turns estimated shares into booked ones. A cost-state total is one
// number for the whole session, so the growth between two of them is spread over
// the shares in between in proportion to their estimates: a day then holds what
// Claude reported while it ran, and a later total never changes it. Shares after
// the final mark stay estimates.
//
// The first total of a fork may or may not include its original (--fork-session
// goes on counting, /branch starts at 0), so growth over copied shares counts only
// up to the estimate of the others.
func settle(spans [][]share, marks []costMark, total func(*costState) float64, book func(at time.Time, amount float64)) {
	var last float64
	for i, m := range marks {
		span := spans[i]
		var sum float64
		copied := false
		for _, s := range span {
			if s.copied {
				copied = true
			} else {
				sum += s.amount
			}
		}
		growth := total(m.state) - last
		if growth < 0 { // the counter started again
			growth = total(m.state)
		}
		last = total(m.state)
		if copied {
			growth = min(growth, sum)
		}
		if len(span) == 0 && growth != 0 {
			book(m.at, growth)
		}
		for _, s := range span {
			if s.copied {
				continue
			}
			if sum > 0 {
				book(s.at, growth*s.amount/sum)
			} else {
				book(s.at, growth/float64(len(span)))
			}
		}
	}
	for _, s := range spans[len(marks)] {
		if !s.copied {
			book(s.at, s.amount)
		}
	}
}

// markUnknown flags the days whose cost is incomplete. Claude's flag stays set
// once a model without a price was used, so the unpriced responses name the days;
// where there is none (only Claude lacks the price), the span in which the flag
// came up does. Where a fork repeats its original, only the estimate counts and so
// only unpriced responses do.
func (b *dayBook) markUnknown(spans [][]share, marks []costMark) {
	flagged := false
	for i, span := range spans {
		cameUp := false
		copied := slices.ContainsFunc(span, func(s share) bool { return s.copied })
		if i < len(marks) {
			cameUp = marks[i].state.UnknownModelCost && !flagged && !copied
			flagged = marks[i].state.UnknownModelCost
			if !flagged && !copied {
				continue // Claude knew every price
			}
		}
		named := slices.ContainsFunc(span, func(s share) bool { return s.unpriced })
		for _, s := range span {
			if !s.copied && (s.unpriced || cameUp && !named) {
				b.day(s.at).CostUnknownModel = true
			}
		}
		if cameUp && len(span) == 0 {
			b.day(marks[i].at).CostUnknownModel = true
		}
	}
}

// costDays splits a session into local days. stats.responses are those of the
// session and its subagents; a line without a timestamp counts on the day of fallback.
func costDays(stats sessionStats, fallback time.Time) []repo.AgentCostDay {
	b := dayBook{days: make(map[string]*repo.AgentCostDay), fallback: fallback}
	complete := !stats.CostStateStale
	responses := stats.responses.All()
	costs := make([]share, 0, len(responses))
	var lastCopied time.Time
	for _, r := range responses {
		if stats.copied[r.ID] {
			if r.At.After(lastCopied) {
				lastCopied = r.At
			}
			costs = append(costs, share{at: r.At, copied: true})
			continue
		}
		d := b.day(r.At)
		d.InputTokens += r.Usage.InputTokens
		d.OutputTokens += r.Usage.OutputTokens
		d.CacheReadTokens += r.Usage.CacheReadTokens
		d.CacheCreationTokens += r.Usage.CacheCreationTokens
		costs = append(costs, share{at: r.At, amount: r.Cost.Total, unpriced: r.Cost.Unknown})
	}
	costSpans := spans(costs, stats.marks, complete)
	settle(costSpans, stats.marks, func(c *costState) float64 { return c.TotalCostUSD },
		func(at time.Time, usd float64) { b.day(at).CostUSD += usd })
	b.markUnknown(costSpans, stats.marks)
	for i := range stats.ticks {
		stats.ticks[i].copied = !stats.ticks[i].at.After(lastCopied)
	}
	ms := make(map[string]float64)
	settle(spans(stats.ticks, stats.marks, complete), stats.marks, func(c *costState) float64 { return float64(c.APIDurationMs + c.ToolDurationMs) },
		func(at time.Time, amount float64) { ms[b.day(at).Day] += amount })

	if len(b.days) == 0 {
		b.day(fallback) // a fork without a response of its own still is a session
	}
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
