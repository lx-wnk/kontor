//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework EventKit -framework Foundation
#import <EventKit/EventKit.h>
#import <Foundation/Foundation.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>

// The SDK of an older Xcode does not know the names macOS 14 gave these values.
enum { calendarUnasked = 0, calendarFullAccess = 3 };

// macOS ends an app that asks without this text, so a bare binary must not ask.
static bool mayAskForCalendars(void) {
	return [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSCalendarsFullAccessUsageDescription"] != nil;
}

static int calendarStatus(void) {
	return (int)[EKEventStore authorizationStatusForEntityType:EKEntityTypeEvent];
}

// Returns when the user has answered.
static void requestCalendars(void) {
	@autoreleasepool {
		EKEventStore *store = [[EKEventStore alloc] init];
		dispatch_semaphore_t answered = dispatch_semaphore_create(0);
		void (^done)(BOOL, NSError *) = ^(BOOL granted, NSError *error) {
			dispatch_semaphore_signal(answered);
		};
		if (@available(macOS 14.0, *)) {
			[store requestFullAccessToEventsWithCompletion:done];
		} else {
			[store requestAccessToEntityType:EKEntityTypeEvent completion:done];
		}
		dispatch_semaphore_wait(answered, DISPATCH_TIME_FOREVER);
		dispatch_release(answered);
		[store release];
	}
}

// Text from other apps can hold half a character, which NSJSONSerialization refuses.
static NSString *calendarText(NSString *text) {
	if (text == nil) {
		return @"";
	}
	NSData *data = [text dataUsingEncoding:NSUTF8StringEncoding allowLossyConversion:YES];
	return [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease] ?: @"";
}

// The caller frees the result; NULL when it cannot be written as JSON.
static char *calendarJSON(NSArray *list) {
	NSData *data = [NSJSONSerialization dataWithJSONObject:list options:0 error:nil];
	return data == nil ? NULL : strndup([data bytes], [data length]);
}

static char *listCalendars(void) {
	@autoreleasepool {
		EKEventStore *store = [[[EKEventStore alloc] init] autorelease];
		NSMutableArray *list = [NSMutableArray array];
		for (EKCalendar *c in [store calendarsForEntityType:EKEntityTypeEvent]) {
			[list addObject:@{
				@"id": calendarText([c calendarIdentifier]),
				@"title": calendarText([c title]),
				@"account": calendarText([[c source] title]),
			}];
		}
		return calendarJSON(list);
	}
}

// A new store each time: one that is kept only sees changes after a notification on the run loop.
static char *listEvents(double from, double to) {
	@autoreleasepool {
		EKEventStore *store = [[[EKEventStore alloc] init] autorelease];
		NSPredicate *window = [store predicateForEventsWithStartDate:[NSDate dateWithTimeIntervalSince1970:from]
			endDate:[NSDate dateWithTimeIntervalSince1970:to] calendars:nil];
		NSMutableArray *list = [NSMutableArray array];
		for (EKEvent *e in [store eventsMatchingPredicate:window]) {
			if ([e status] == EKEventStatusCanceled) {
				continue;
			}
			[list addObject:@{
				@"id": calendarText([e calendarItemIdentifier]),
				@"calendarId": calendarText([[e calendar] calendarIdentifier]),
				@"calendar": calendarText([[e calendar] title]),
				@"title": calendarText([e title]),
				@"start": @([[e startDate] timeIntervalSince1970]),
				@"end": @([[e endDate] timeIntervalSince1970]),
				@"allDay": [e isAllDay] ? @YES : @NO,
				@"location": calendarText([e location]),
				@"url": calendarText([[e URL] absoluteString]),
				@"notes": calendarText([e notes]),
			}];
		}
		return calendarJSON(list);
	}
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"log"
	"time"
	"unsafe"

	"github.com/lx-wnk/kontor/server/serverapp"
)

// useMacCalendars lets the server read the calendars of this Mac.
func useMacCalendars() {
	if !bool(C.mayAskForCalendars()) {
		log.Print("the calendars of this Mac cannot be read: only an app bundle may ask macOS for them")
		return
	}
	serverapp.UseNativeCalendars(serverapp.NativeCalendars{
		Access: func() serverapp.CalendarAccess { return calendarAccess(int(C.calendarStatus())) },
		Request: func() serverapp.CalendarAccess {
			C.requestCalendars()
			return calendarAccess(int(C.calendarStatus()))
		},
		Calendars: func() ([]serverapp.NativeCalendar, error) {
			return fromJSON[serverapp.NativeCalendar](C.listCalendars())
		},
		Events: func(from, to time.Time) ([]serverapp.NativeEvent, error) {
			return fromJSON[serverapp.NativeEvent](C.listEvents(C.double(from.Unix()), C.double(to.Unix())))
		},
	})
}

// calendarAccess: the right to only add events is of no use to Kontor.
func calendarAccess(status int) serverapp.CalendarAccess {
	switch status {
	case C.calendarUnasked:
		return serverapp.CalendarUnasked
	case C.calendarFullAccess:
		return serverapp.CalendarGranted
	default:
		return serverapp.CalendarDenied
	}
}

func fromJSON[T any](raw *C.char) ([]T, error) {
	if raw == nil {
		return nil, errors.New("the calendars of this Mac could not be read")
	}
	defer C.free(unsafe.Pointer(raw))
	var list []T
	err := json.Unmarshal([]byte(C.GoString(raw)), &list)
	return list, err
}
