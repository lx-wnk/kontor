package notify

import (
	"slices"
	"strings"
)

// wait identifies what a session waits for. The same prompt can show up as a
// request held for an answer, as the terminal's own prompt, or as both, and
// each of them can come and go before the other. Times are RFC 3339 in UTC, as
// the agent fields carry them. Those of requests and hook notices have whole seconds
// and compare as strings; a reported notice has milliseconds and is only tested for equality.
type wait struct {
	ids    []string // held requests
	asked  string   // when the oldest of them came in
	texts  []string // question texts, compared only and never sent
	notice string   // when the terminal said that it asks
	// reported marks a notice the session itself gives: it changes with every
	// prompt, while a hook's notice can outlive the prompt it was about.
	reported bool
}

func (w wait) empty() bool { return len(w.ids) == 0 && len(w.texts) == 0 && w.notice == "" }

// continues reports whether next is what old already waited for.
//
// shortcut: an unheld prompt whose hook notice comes within goneGrace after a held one
// was answered counts as that one lapsing, upgrade when the notice names its call.
func (old wait) continues(next wait) bool {
	switch {
	case next.empty():
		return true
	case old.empty():
		return false
	case len(old.ids) > 0 && len(next.ids) > 0:
		return overlap(old.ids, next.ids, func(a, b string) bool { return a == b })
	case next.reported && next.notice == old.notice, overlap(old.texts, next.texts, sameText):
		return true
	case len(next.ids) > 0: // the terminal's notice follows the request it is about
		return old.notice != "" && old.notice >= next.asked
	case next.notice == "" || len(next.texts) > 0:
		return false
	default:
		return next.notice == old.notice || (old.notice == "" && len(old.ids) > 0)
	}
}

// merge returns next with what only old knows about the same prompt.
func (old wait) merge(next wait) wait {
	switch {
	case next.empty():
		return old
	case len(next.ids) == 0 && len(old.ids) > 0:
		next.ids, next.asked, next.texts = old.ids, old.asked, old.texts
	case len(next.texts) == 0:
		next.texts = old.texts
	}
	return next
}

func overlap(a, b []string, same func(a, b string) bool) bool {
	return slices.ContainsFunc(a, func(x string) bool {
		return slices.ContainsFunc(b, func(y string) bool { return same(x, y) })
	})
}

// sameText compares a question with one read off a terminal, which keeps only
// the last line of a wrapped one.
func sameText(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	return a != "" && b != "" && (strings.HasSuffix(a, b) || strings.HasSuffix(b, a))
}
