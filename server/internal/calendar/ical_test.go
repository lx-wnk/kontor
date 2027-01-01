package calendar

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outlookZone is how Outlook describes Berlin, under a name Go does not know.
const outlookZone = `BEGIN:VTIMEZONE
TZID:W. Europe Standard Time
BEGIN:STANDARD
DTSTART:16010101T030000
TZOFFSETFROM:+0200
TZOFFSETTO:+0100
RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=10
END:STANDARD
BEGIN:DAYLIGHT
DTSTART:16010101T020000
TZOFFSETFROM:+0100
TZOFFSETTO:+0200
RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=3
END:DAYLIGHT
END:VTIMEZONE
`

func berlin(t testing.TB) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	return loc
}

func decode(t testing.TB, body string) *ical.Calendar {
	t.Helper()
	cal, err := ical.NewDecoder(strings.NewReader("BEGIN:VCALENDAR\n" + body + "END:VCALENDAR\n")).Decode()
	require.NoError(t, err)
	return cal
}

func TestICalEvents(t *testing.T) {
	loc := berlin(t)
	event := func(lines string) string { return "BEGIN:VEVENT\nUID:u\nSUMMARY:S\n" + lines + "\nEND:VEVENT\n" }
	for _, tc := range []struct {
		name, body, day string
		want            []string // start–end by the clock in Berlin
	}{
		{"UTC", event("DTSTART:20261229T090000Z\nDTEND:20261229T093000Z"), "2026-12-29", []string{"29 10:00–29 10:30"}},
		{"zone Go knows", event("DTSTART;TZID=America/New_York:20261229T090000\nDTEND;TZID=America/New_York:20261229T100000"), "2026-12-29", []string{"29 15:00–29 16:00"}},
		{"Outlook zone in winter", outlookZone + event("DTSTART;TZID=W. Europe Standard Time:20261229T090000\nDTEND;TZID=W. Europe Standard Time:20261229T100000"), "2026-12-29", []string{"29 09:00–29 10:00"}},
		{"Outlook zone in summer", outlookZone + event("DTSTART;TZID=\"W. Europe Standard Time\":20260701T090000\nDURATION:PT45M"), "2026-07-01", []string{"01 09:00–01 09:45"}},
		{"no zone", event("DTSTART:20261229T090000"), "2026-12-29", []string{"29 09:00–29 09:00"}},
		{"weekly keeps its clock over a clock change", event("DTSTART;TZID=Europe/Berlin:20260706T090000\nDTEND;TZID=Europe/Berlin:20260706T100000\nRRULE:FREQ=WEEKLY;BYDAY=MO"), "2026-12-28", []string{"28 09:00–28 10:00"}},
		{"weekly in an Outlook zone", outlookZone + event("DTSTART;TZID=W. Europe Standard Time:20260706T090000\nDTEND;TZID=W. Europe Standard Time:20260706T100000\nRRULE:FREQ=WEEKLY;BYDAY=MO"), "2026-12-28", []string{"28 09:00–28 10:00"}},
		{"UNTIL includes the last one", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY;UNTIL=20261229T080000Z"), "2026-12-29", []string{"29 09:00–29 09:00"}},
		{"UNTIL ends the rule", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY;UNTIL=20261229T075959Z"), "2026-12-29", nil},
		{"COUNT ends the rule", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY;COUNT=28"), "2026-12-29", nil},
		{"EXDATE", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY\nEXDATE:20261229T080000Z"), "2026-12-29", nil},
		{"RDATE, repeated by the rule", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY\nRDATE;TZID=Europe/Berlin:20261229T090000,20261229T170000"), "2026-12-29", []string{"29 09:00–29 09:00", "29 17:00–29 17:00"}},
		{"moved occurrence", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY") + event("RECURRENCE-ID;TZID=Europe/Berlin:20261229T090000\nDTSTART;TZID=Europe/Berlin:20261229T140000"), "2026-12-29", []string{"29 14:00–29 14:00"}},
		{"cancelled occurrence", event("DTSTART;TZID=Europe/Berlin:20261201T090000\nRRULE:FREQ=DAILY") + event("RECURRENCE-ID:20261229T080000Z\nDTSTART:20261229T080000Z\nSTATUS:CANCELLED"), "2026-12-29", nil},
		{"whole day", event("DTSTART;VALUE=DATE:20261229"), "2026-12-29", []string{"29 00:00–30 00:00"}},
		{"whole day ends before the next", event("DTSTART;VALUE=DATE:20261228\nDTEND;VALUE=DATE:20261229"), "2026-12-29", nil},
		{"over several days", event("DTSTART;VALUE=DATE:20261224\nDTEND;VALUE=DATE:20261231"), "2026-12-29", []string{"24 00:00–31 00:00"}},
		{"birthday", event("DTSTART;VALUE=DATE:19801229\nRRULE:FREQ=YEARLY"), "2026-12-29", []string{"29 00:00–30 00:00"}},
		{"started the evening before", event("DTSTART;TZID=Europe/Berlin:20261201T220000\nDTEND;TZID=Europe/Berlin:20261202T020000\nRRULE:FREQ=DAILY;UNTIL=20261228T230000Z"), "2026-12-29", []string{"28 22:00–29 02:00"}},
		{"rule by the second is not searched", event("DTSTART:20261201T090000Z\nRRULE:FREQ=SECONDLY;BYMONTH=2;BYMONTHDAY=30"), "2026-12-29", nil},
		{"broken date", event("DTSTART:soon"), "2026-12-29", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, err := time.ParseInLocation(time.DateOnly, tc.day, loc)
			require.NoError(t, err)
			var got []string
			for _, e := range icalEvents(decode(t, tc.body), "f", "Work", from, from.AddDate(0, 0, 1), loc) {
				got = append(got, e.Start.Format("02 15:04")+"–"+e.End.Format("02 15:04"))
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestICalEventFields(t *testing.T) {
	loc := berlin(t)
	from := time.Date(2026, 12, 29, 0, 0, 0, 0, loc)
	got := icalEvents(decode(t, "BEGIN:VEVENT\nUID:u\nSUMMARY:Plan\\, review, ship\nLOCATION:Room 1\nDESCRIPTION:Join: https://teams.microsoft.com/l/meetup-join/1?a=b\\n\\nBye\nDTSTART:20261229T080000Z\nEND:VEVENT\n"), "f", "Work", from, from.AddDate(0, 0, 1), loc)
	require.Len(t, got, 1)
	assert.Equal(t, "Plan, review, ship", got[0].Title)
	assert.Equal(t, "Work", got[0].Calendar)
	assert.False(t, got[0].AllDay)
	assert.Equal(t, "https://teams.microsoft.com/l/meetup-join/1?a=b", got[0].JoinURL)
	assert.Equal(t, "Room 1", got[0].Location)
}

func TestPlace(t *testing.T) {
	assert.Equal(t, "Café, Main St 1, 12345 Berlin", place("Café\nMain St 1\r\n12345 Berlin\n"))
	assert.Empty(t, place("https://acme.zoom.us/j/1"))
}

func TestJoinURL(t *testing.T) {
	assert.Equal(t, "https://acme.zoom.us/j/1", joinURL("", "agenda https://example.com/x, call (https://acme.zoom.us/j/1)."))
	for _, text := range []string{"https://zoom.us.example.com/j/1", "https://zoom.us@example.com/j/1", "https://notzoom.us/j/1", "http://zoom.us/j/1", "javascript:alert(1)"} {
		assert.Empty(t, joinURL(text), text)
	}
}

func BenchmarkICalEvents(b *testing.B) {
	var body strings.Builder
	body.WriteString(outlookZone)
	for range 3000 {
		body.WriteString("BEGIN:VEVENT\nUID:u\nDTSTART;TZID=W. Europe Standard Time:20200106T090000\nDTEND;TZID=W. Europe Standard Time:20200106T100000\nEND:VEVENT\n")
	}
	for range 300 {
		body.WriteString("BEGIN:VEVENT\nUID:r\nDTSTART;TZID=W. Europe Standard Time:20160104T090000\nRRULE:FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR\nEND:VEVENT\n")
	}
	cal := decode(b, body.String())
	loc := berlin(b)
	from := time.Date(2026, 12, 29, 0, 0, 0, 0, loc)
	for b.Loop() {
		icalEvents(cal, "f", "Work", from, from.AddDate(0, 0, 2), loc)
	}
}
