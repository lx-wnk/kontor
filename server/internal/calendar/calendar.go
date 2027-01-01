// Package calendar reads the user's appointments from the calendar of macOS and
// from iCal links. It only reads, and it stores no event.
package calendar

import (
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Event is one appointment, or one occurrence of a recurring one.
type Event struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Calendar string    `json:"calendar"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"allDay"`
	Location string    `json:"location,omitempty"`
	JoinURL  string    `json:"joinUrl,omitempty"`
}

// place is a location on one line. Calendars put the link of a video call there
// too, which the event carries as JoinURL.
func place(location string) string {
	if strings.Contains(location, "://") {
		return ""
	}
	lines := strings.FieldsFunc(location, func(r rune) bool { return r == '\n' || r == '\r' })
	return strings.Join(lines, ", ")
}

// overlaps also takes an event without a length that lies in the window.
func overlaps(start, end, from, to time.Time) bool {
	return start.Before(to) && (end.After(from) || !start.Before(from))
}

var urlRE = regexp.MustCompile(`https://[^\s<>"'\\]+`)

// meetingHosts are the services whose links the card offers as "Join"; a
// subdomain counts too.
var meetingHosts = []string{"zoom.us", "teams.microsoft.com", "teams.live.com", "meet.google.com", "webex.com", "whereby.com", "meet.jit.si"}

// joinURL finds the first video call link in the texts of an event.
func joinURL(texts ...string) string {
	for _, text := range texts {
		for _, raw := range urlRE.FindAllString(text, -1) {
			raw = strings.TrimRight(raw, ".,;:)]")
			u, err := url.Parse(raw)
			if err != nil || u.User != nil {
				continue
			}
			for _, host := range meetingHosts {
				if h := strings.ToLower(u.Hostname()); h == host || strings.HasSuffix(h, "."+host) {
					return raw
				}
			}
		}
	}
	return ""
}
