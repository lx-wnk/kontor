package calendar

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
)

const (
	// zoneSlack is more than any two zones differ, so a comparison of wall
	// clocks with it never drops an event the window holds.
	zoneSlack = 48 * time.Hour
	// maxOccurrences ends the expansion of a rule that yields far more than a
	// daily event of a lifetime.
	maxOccurrences = 50_000
)

// moment is a date or a time as written in the file: a wall clock (kept as UTC)
// and the zone that turns it into an instant.
type moment struct {
	wall time.Time
	date bool
	tzid string
	zone zone
}

func (m moment) instant() time.Time       { return m.zone(m.wall) }
func (m moment) at(wall time.Time) moment { m.wall = wall; return m }
func (m moment) near(from, to time.Time) bool {
	return overlaps(m.wall, m.wall, from.Add(-zoneSlack), to.Add(zoneSlack))
}

type zone func(wall time.Time) time.Time

func in(loc *time.Location) zone {
	return func(w time.Time) time.Time {
		return time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), w.Second(), 0, loc)
	}
}

// zones resolves the TZID of a property. A name Go does not know, such as
// Outlook's "W. Europe Standard Time", is read from the file's own VTIMEZONE.
type zones struct {
	cal   *ical.Calendar
	local *time.Location
	known map[string]zone
}

func (z *zones) of(tzid string) zone {
	if tzid == "" {
		return in(z.local)
	}
	if known, ok := z.known[tzid]; ok {
		return known
	}
	found := in(z.local)
	if loc, err := time.LoadLocation(tzid); err == nil {
		found = in(loc)
	} else {
		for _, c := range z.cal.Children {
			if id := c.Props.Get(ical.PropTimezoneID); c.Name == ical.CompTimezone && id != nil && id.Value == tzid {
				found = fromRules(c)
			}
		}
	}
	z.known[tzid] = found
	return found
}

// fromRules uses the offset of the latest change at or before the wall clock.
func fromRules(tz *ical.Component) zone {
	type change struct {
		first  time.Time
		rule   *rrule.RRule
		offset int
	}
	var changes []change
	for _, c := range tz.Children {
		first, err := c.Props.DateTime(ical.PropDateTimeStart, time.UTC)
		to := c.Props.Get(ical.PropTimezoneOffsetTo)
		if err != nil || first.IsZero() || to == nil {
			continue
		}
		offset, err := time.Parse("-0700", strings.TrimSpace(to.Value))
		if err != nil {
			continue
		}
		_, seconds := offset.Zone()
		ch := change{first: first, offset: seconds}
		if opt, err := c.Props.RecurrenceRule(); err == nil && opt != nil && opt.Freq == rrule.YEARLY {
			// Outlook starts its rules in 1601.
			opt.Dtstart = first.AddDate(max(0, 1990-first.Year()), 0, 0)
			ch.rule, _ = rrule.NewRRule(*opt)
		}
		changes = append(changes, ch)
	}
	return func(wall time.Time) time.Time {
		var latest time.Time
		var offset int
		for _, c := range changes {
			on := c.first
			if c.rule != nil {
				on = c.rule.Before(wall, true)
			}
			if !on.IsZero() && !on.After(wall) && on.After(latest) {
				latest, offset = on, c.offset
			}
		}
		return wall.Add(-time.Duration(offset) * time.Second)
	}
}

// parseMoments reads the comma-separated dates and times of a property.
func (z *zones) parseMoments(p *ical.Prop) ([]moment, error) {
	var out []moment
	for v := range strings.SplitSeq(p.Value, ",") {
		v = strings.TrimSpace(v)
		if len(v) == len("20060102") {
			wall, err := time.Parse("20060102", v)
			if err != nil {
				return nil, err
			}
			out = append(out, moment{wall: wall, date: true, zone: in(z.local)})
			continue
		}
		tzid := p.Params.Get(ical.PropTimezoneID)
		if utc, ok := strings.CutSuffix(v, "Z"); ok {
			v, tzid = utc, "UTC"
		}
		wall, err := time.Parse("20060102T150405", v)
		if err != nil {
			return nil, err
		}
		out = append(out, moment{wall: wall, tzid: tzid, zone: z.of(tzid)})
	}
	return out, nil
}

func (z *zones) moment(c *ical.Component, name string) (moment, bool) {
	p := c.Props.Get(name)
	if p == nil {
		return moment{}, false
	}
	all, err := z.parseMoments(p)
	return append(all, moment{})[0], err == nil
}

// expandable leaves out rules by the hour and shorter: no calendar app offers
// them, and one that never matches would be searched for minutes.
func expandable(f rrule.Frequency) bool { return f <= rrule.DAILY }

// icalEvents returns what of cal lies between from and to. Times without a zone and
// whole days are read in local.
func icalEvents(cal *ical.Calendar, id, name string, from, to time.Time, local *time.Location) []Event {
	z := &zones{cal: cal, local: local, known: map[string]zone{}}

	// An occurrence that was moved or cancelled is an event of its own that
	// names the original start.
	type occurrence struct {
		uid string
		at  int64
	}
	replaced := map[occurrence]bool{}
	for _, c := range cal.Children {
		if original, ok := z.moment(c, ical.PropRecurrenceID); ok && c.Name == ical.CompEvent {
			replaced[occurrence{text(c, ical.PropUID), original.instant().Unix()}] = true
		}
	}

	out := []Event{}
	for _, c := range cal.Children {
		if c.Name != ical.CompEvent || strings.EqualFold(text(c, ical.PropStatus), string(ical.EventCancelled)) {
			continue
		}
		start, ok := z.moment(c, ical.PropDateTimeStart)
		if !ok {
			continue
		}
		length, byWall := z.length(c, start)
		uid := text(c, ical.PropUID)
		_, override := z.moment(c, ical.PropRecurrenceID)
		title := text(c, ical.PropSummary)
		if title == "" {
			title = "Untitled"
		}
		skip := z.excluded(c)
		for _, at := range z.starts(c, start, from.Add(-length), to) {
			begin := at.instant()
			finish := begin.Add(length)
			if byWall {
				finish = at.at(at.wall.Add(length)).instant() // a day is not always 24 hours
			}
			key := begin.Unix()
			if skip[key] || !overlaps(begin, finish, from, to) || (!override && replaced[occurrence{uid, key}]) {
				continue
			}
			skip[key] = true // an extra date can repeat one of the rule
			out = append(out, Event{
				ID: fmt.Sprintf("%s:%s:%d", id, uid, key), Title: title, Calendar: name,
				Start: begin.In(local), End: finish.In(local), AllDay: at.date,
				Location: place(text(c, ical.PropLocation)),
				JoinURL: joinURL(text(c, "X-GOOGLE-CONFERENCE"), text(c, "X-MICROSOFT-SKYPETEAMSMEETINGURL"),
					text(c, ical.PropLocation), text(c, ical.PropURL), text(c, ical.PropDescription)),
			})
		}
	}
	return out
}

// length returns how long the event is, and whether that is by the wall clock.
func (z *zones) length(c *ical.Component, start moment) (d time.Duration, byWall bool) {
	if end, ok := z.moment(c, ical.PropDateTimeEnd); ok {
		if start.date || start.tzid == end.tzid {
			return max(0, end.wall.Sub(start.wall)), true
		}
		return max(0, end.instant().Sub(start.instant())), false
	}
	if p := c.Props.Get(ical.PropDuration); p != nil {
		if d, err := p.Duration(); err == nil {
			return max(0, d), start.date
		}
	}
	if start.date {
		return 24 * time.Hour, true
	}
	return 0, false
}

// starts lists the starts of c near the window: its own, those of its rule and its extra dates.
func (z *zones) starts(c *ical.Component, start moment, from, to time.Time) []moment {
	all := []moment{start}
	if opt, err := c.Props.RecurrenceRule(); err == nil && opt != nil && expandable(opt.Freq) {
		until := opt.Until
		if !until.IsZero() {
			opt.Until = until.Add(zoneSlack) // compared exactly below, in the event's zone
		}
		opt.Dtstart = start.wall
		if rule, err := rrule.NewRRule(*opt); err == nil {
			next := rule.Iterator()
			for range maxOccurrences {
				wall, ok := next()
				if !ok || wall.After(to.Add(zoneSlack)) {
					break
				}
				at := start.at(wall)
				if at.near(from, to) && (until.IsZero() || !pastUntil(at, until, c)) {
					all = append(all, at)
				}
			}
		}
	}
	for _, p := range c.Props.Values(ical.PropRecurrenceDates) {
		if extra, err := z.parseMoments(&p); err == nil {
			all = append(all, extra...)
		}
	}
	return slices.DeleteFunc(all, func(m moment) bool { return !m.near(from, to) })
}

// excluded holds the starts that EXDATE takes out of the rule.
func (z *zones) excluded(c *ical.Component) map[int64]bool {
	out := map[int64]bool{}
	for _, p := range c.Props.Values(ical.PropExceptionDates) {
		dates, _ := z.parseMoments(&p)
		for _, d := range dates {
			out[d.instant().Unix()] = true
		}
	}
	return out
}

// pastUntil: UNTIL is an instant when it ends in Z, else a wall clock like the start.
func pastUntil(at moment, until time.Time, c *ical.Component) bool {
	_, value, _ := strings.Cut(strings.ToUpper(c.Props.Get(ical.PropRecurrenceRule).Value), "UNTIL=")
	value, _, _ = strings.Cut(value, ";")
	if strings.HasSuffix(value, "Z") && !at.date {
		return at.instant().After(until)
	}
	return at.wall.After(until)
}

func text(c *ical.Component, name string) string {
	p := c.Props.Get(name)
	if p == nil {
		return ""
	}
	if parts, err := p.TextList(); err == nil {
		return strings.TrimSpace(strings.Join(parts, ",")) // some apps do not escape a comma
	}
	return p.Value
}
