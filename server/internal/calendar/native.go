package calendar

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// Access is what macOS lets Kontor do with the user's calendars.
type Access string

const (
	AccessUnasked Access = "unasked"
	AccessGranted Access = "granted"
	AccessDenied  Access = "denied"
)

// Native is how the macOS app reads the calendars of this Mac.
type Native struct {
	Access func() Access
	// Request asks the user the first time, which can take minutes, and returns their answer.
	Request   func() Access
	Calendars func() ([]NativeCalendar, error)
	Events    func(from, to time.Time) ([]NativeEvent, error)
}

// NativeCalendar is one calendar of the Mac; Account names where it comes from, like iCloud.
type NativeCalendar struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Account string `json:"account"`
}

// NativeEvent is one occurrence as EventKit reports it. Times are Unix seconds.
type NativeEvent struct {
	ID         string  `json:"id"`
	CalendarID string  `json:"calendarId"`
	Calendar   string  `json:"calendar"`
	Title      string  `json:"title"`
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	AllDay     bool    `json:"allDay"`
	Location   string  `json:"location"`
	URL        string  `json:"url"`
	Notes      string  `json:"notes"`
}

// ErrDenied means macOS keeps Kontor from reading the calendars.
var ErrDenied = errors.New("macOS does not let Kontor read your calendars. Allow it under System Settings › Privacy & Security › Calendars")

// native is nil unless a desktop app hosts the server.
var native atomic.Pointer[Native]

// UseNative makes the calendars of this Mac available.
func UseNative(n Native) { native.Store(&n) }

func (e NativeEvent) event(loc *time.Location) Event {
	title := e.Title
	if title == "" {
		title = "Untitled"
	}
	return Event{
		ID: fmt.Sprintf("mac:%s:%d", e.ID, int64(e.Start)), Title: title, Calendar: e.Calendar,
		Start: time.Unix(int64(e.Start), 0).In(loc), End: time.Unix(int64(e.End), 0).In(loc), AllDay: e.AllDay,
		Location: place(e.Location), JoinURL: joinURL(e.URL, e.Location, e.Notes),
	}
}
