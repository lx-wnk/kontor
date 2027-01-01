package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/httputil"
)

type memSettings map[string]string

func (m memSettings) Bool(key string) bool { return m[key] == "true" }
func (m memSettings) StringSlice(key string) []string {
	return strings.FieldsFunc(m[key], func(r rune) bool { return r == ',' })
}
func (m memSettings) Secret(_ context.Context, key string) (string, error) { return m[key], nil }
func (m memSettings) Set(_ context.Context, key, value string) error       { m[key] = value; return nil }

var (
	day     = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	nextDay = day.AddDate(0, 0, 1)
)

func calendarServer(t *testing.T, handler http.HandlerFunc) (*Service, memSettings, string) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	settings := memSettings{}
	s := New(settings)
	s.client = srv.Client() // the test server is no public address
	return s, settings, srv.URL + "/private-token.ics"
}

func useNative(t *testing.T, n Native) {
	t.Helper()
	UseNative(n)
	t.Cleanup(func() { native.Store(nil) })
}

func TestFeedIsSavedReadAndRemoved(t *testing.T) {
	status := http.StatusOK
	s, settings, link := calendarServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, "BEGIN:VCALENDAR\r\nX-WR-CALNAME:Team\r\nBEGIN:VEVENT\r\nUID:1\r\nSUMMARY:Standup\r\nDTSTART:20261229T080000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	})
	require.NoError(t, s.AddFeed(t.Context(), " ", strings.Replace(link, "https://", "webcal://", 1)))
	require.ErrorAs(t, s.AddFeed(t.Context(), "again", link), &InputError{})

	sources, err := s.Sources(t.Context())
	require.NoError(t, err)
	require.Len(t, sources.Feeds, 1)
	assert.Equal(t, "Team", sources.Feeds[0].Name)
	assert.NotContains(t, fmt.Sprint(sources), "private-token")

	// Out of date and unreachable: the last copy stays, with a problem that does not hold the link.
	id := sources.Feeds[0].ID
	old := s.cache[id]
	old.at = time.Now().Add(-feedMaxAge)
	s.cache[id] = old
	status = http.StatusInternalServerError
	agenda, err := s.Agenda(t.Context(), day, nextDay, time.UTC)
	require.NoError(t, err)
	assert.True(t, agenda.Connected)
	require.Len(t, agenda.Events, 1)
	assert.Equal(t, "Standup", agenda.Events[0].Title)
	assert.Equal(t, []string{"Team: the server answered HTTP 500."}, agenda.Problems)

	require.NoError(t, s.RemoveFeed(t.Context(), id))
	assert.Empty(t, settings[KeyFeeds])
	agenda, err = s.Agenda(t.Context(), day, nextDay, time.UTC)
	require.NoError(t, err)
	assert.False(t, agenda.Connected)
}

func TestAddFeedRefuses(t *testing.T) {
	s, settings, link := calendarServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "<html>Sign in</html>") })
	for _, raw := range []string{"", "example.com/a.ics", "http://example.com/a.ics", "file:///etc/passwd", link} {
		require.ErrorAs(t, s.AddFeed(t.Context(), "x", raw), &InputError{}, raw)
	}
	assert.Empty(t, settings)

	err := New(settings).AddFeed(t.Context(), "x", link)
	require.EqualError(t, err, "The calendar could not be read: "+httputil.ErrNotPublic.Error()+".")
	assert.NotContains(t, err.Error(), "private-token")
}

func TestMacCalendars(t *testing.T) {
	access := AccessUnasked
	useNative(t, Native{
		Access:    func() Access { return access },
		Request:   func() Access { access = AccessGranted; return access },
		Calendars: func() ([]NativeCalendar, error) { return []NativeCalendar{{ID: "a", Title: "Work"}, {ID: "b"}}, nil },
		Events: func(from, _ time.Time) ([]NativeEvent, error) {
			at := float64(from.Unix())
			return []NativeEvent{
				{ID: "1", CalendarID: "a", Calendar: "Work", Title: "Review", Start: at + 3600, End: at + 7200, URL: "https://meet.google.com/abc", Location: "Room 1"},
				{ID: "2", CalendarID: "b", Title: "Hidden", Start: at, End: at + 60},
			}, nil
		},
	})
	settings := memSettings{KeyMacHidden: "b"}
	s := New(settings)

	agenda, err := s.Agenda(t.Context(), day, nextDay, time.UTC)
	require.NoError(t, err)
	assert.False(t, agenda.Connected)

	require.NoError(t, s.ConnectMac(t.Context()))
	agenda, err = s.Agenda(t.Context(), day, nextDay, time.UTC)
	require.NoError(t, err)
	assert.Equal(t, []Event{{
		ID: fmt.Sprintf("mac:1:%d", day.Unix()+3600), Title: "Review", Calendar: "Work",
		Start: day.Add(time.Hour), End: day.Add(2 * time.Hour), Location: "Room 1", JoinURL: "https://meet.google.com/abc",
	}}, agenda.Events)
	sources, err := s.Sources(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []bool{false, true}, []bool{sources.Mac.Calendars[0].Hidden, sources.Mac.Calendars[1].Hidden})

	access = AccessDenied // taken back in System Settings
	agenda, err = s.Agenda(t.Context(), day, nextDay, time.UTC)
	require.NoError(t, err)
	assert.Empty(t, agenda.Events)
	assert.Equal(t, []string{ErrDenied.Error() + "."}, agenda.Problems)
}

func TestConnectMacRefused(t *testing.T) {
	require.ErrorAs(t, New(memSettings{}).ConnectMac(t.Context()), &InputError{}, "no app")
	useNative(t, Native{Request: func() Access { return AccessDenied }})
	settings := memSettings{}
	require.ErrorAs(t, New(settings).ConnectMac(t.Context()), &InputError{})
	assert.Empty(t, settings)
}

func TestAgendaReportsAnUnreadableList(t *testing.T) {
	_, err := New(memSettings{KeyFeeds: "https://secret.example.com"}).Agenda(t.Context(), day, nextDay, time.UTC)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret.example.com")
	assert.False(t, errors.As(err, &InputError{}))
}
