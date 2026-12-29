//go:build darwin

package main

import (
	"testing"

	"github.com/lx-wnk/kontor/server/serverapp"
)

// The numbers are EKAuthorizationStatus, whose names differ between SDKs.
func TestCalendarAccess(t *testing.T) {
	for status, want := range map[int]serverapp.CalendarAccess{
		0: serverapp.CalendarUnasked,
		1: serverapp.CalendarDenied, // restricted
		2: serverapp.CalendarDenied,
		3: serverapp.CalendarGranted,
		4: serverapp.CalendarDenied, // may only add events
	} {
		if got := calendarAccess(status); got != want {
			t.Errorf("calendarAccess(%d) = %q, want %q", status, got, want)
		}
	}
}
