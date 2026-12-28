//go:build darwin

package main

/*
#import <Cocoa/Cocoa.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	NSOpenPanel *panel;
	dispatch_semaphore_t closed;
	char *paths; // one per line, NULL when the user cancelled
} folderPanel; // cgo sees it as void *, it need not read AppKit types

static NSWindow *kontorWindow(void) {
	for (NSWindow *window in [NSApp windows]) {
		if ([window isKindOfClass:NSClassFromString(@"WailsWindow")]) {
			return window;
		}
	}
	return nil;
}

// Returns at once. All AppKit work is queued on the main thread, so a later cancel or release runs after it.
static void *openFolderPanel(bool multiple) {
	folderPanel *p = calloc(1, sizeof(folderPanel));
	p->closed = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		NSOpenPanel *panel = p->panel = [[NSOpenPanel openPanel] retain];
		[panel setCanChooseDirectories:YES];
		[panel setCanChooseFiles:NO];
		[panel setCanCreateDirectories:YES];
		[panel setAllowsMultipleSelection:multiple];
		[panel setMessage:multiple ? @"Choose folders for Kontor" : @"Choose a folder for Kontor"];
		void (^finished)(NSModalResponse) = ^(NSModalResponse response) {
			if (response == NSModalResponseOK) {
				NSString *joined = [[[panel URLs] valueForKey:@"path"] componentsJoinedByString:@"\n"];
				p->paths = strdup([joined UTF8String]);
			}
			dispatch_semaphore_signal(p->closed);
		};
		// The request can come from a browser tab, with the app in the background.
		[NSApp activateIgnoringOtherApps:YES];
		NSWindow *window = kontorWindow();
		if (window == nil) {
			[panel beginWithCompletionHandler:finished];
			return;
		}
		[window makeKeyAndOrderFront:nil];
		[panel beginSheetModalForWindow:window completionHandler:finished];
	});
	return p;
}

static void waitForFolderPanel(void *panel) {
	dispatch_semaphore_wait(((folderPanel *)panel)->closed, DISPATCH_TIME_FOREVER);
}

static const char *chosenFolders(void *panel) {
	return ((folderPanel *)panel)->paths;
}

static void cancelFolderPanel(void *panel) {
	folderPanel *p = panel;
	dispatch_async(dispatch_get_main_queue(), ^{
		[p->panel cancel:nil];
	});
}

static void releaseFolderPanel(void *panel) {
	folderPanel *p = panel;
	dispatch_async(dispatch_get_main_queue(), ^{
		[p->panel release];
		dispatch_release(p->closed);
		free(p->paths);
		free(p);
	});
}
*/
import "C"

import (
	"context"
	"strings"
)

// chooseFolders asks in a sheet of the window. No folder means the user cancelled.
func chooseFolders(ctx context.Context, multiple bool) ([]string, error) {
	panel := C.openFolderPanel(C.bool(multiple))
	closed := make(chan struct{})
	go func() {
		C.waitForFolderPanel(panel)
		close(closed)
	}()
	select {
	case <-closed:
		defer C.releaseFolderPanel(panel)
		if paths := C.chosenFolders(panel); paths != nil {
			return strings.Split(C.GoString(paths), "\n"), nil
		}
		return nil, nil
	case <-ctx.Done():
		C.cancelFolderPanel(panel)
		go func() {
			<-closed
			C.releaseFolderPanel(panel)
		}()
		return nil, ctx.Err()
	}
}
