//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

static double kontorPageZoom(double width, double height, double designWidth, double designHeight, double minScale) {
	double scale = MIN(width / designWidth, height / designHeight);
	return MIN(1.0, MAX(minScale, scale));
}

static WKWebView *findWebView(NSView *view) {
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *child in [view subviews]) {
		WKWebView *found = findWebView(child);
		if (found != nil) {
			return found;
		}
	}
	return nil;
}

static void applyPageZoom(NSWindow *window, double designWidth, double designHeight, double minScale) {
	WKWebView *webView = findWebView([window contentView]);
	if (webView == nil) {
		return;
	}
	NSSize size = [[window contentView] bounds].size;
	webView.pageZoom = kontorPageZoom(size.width, size.height, designWidth, designHeight, minScale);
}

static void applyContentMinSize(NSWindow *window, double minWidth, double minHeight) {
	[window setContentMinSize:NSMakeSize(minWidth, minHeight)];
}

// A first launch has no saved frame; shrink the default size into the screen's visible area.
static void fitIntoVisibleFrame(NSWindow *window) {
	NSRect visible = [[window screen] ?: [NSScreen mainScreen] visibleFrame];
	if (NSIsEmptyRect(visible)) {
		return;
	}
	NSSize minFrame = [window frameRectForContentRect:NSMakeRect(0, 0, [window contentMinSize].width, [window contentMinSize].height)].size;
	NSRect frame = [window frame];
	frame.size.width = MAX(MIN(frame.size.width, visible.size.width), minFrame.width);
	frame.size.height = MAX(MIN(frame.size.height, visible.size.height), minFrame.height);
	frame.origin.x = NSMidX(visible) - frame.size.width / 2;
	frame.origin.y = NSMidY(visible) - frame.size.height / 2;
	[window setFrame:frame display:NO];
}

// Runs before wails' own queued show, so the restored frame never visibly jumps.
static void setUpMainWindow(const char *name, double designWidth, double designHeight, double minScale, double minWidth, double minHeight) {
	NSString *frameName = [NSString stringWithUTF8String:name];
	dispatch_async(dispatch_get_main_queue(), ^{
		for (NSWindow *window in [NSApp windows]) {
			if (![window isKindOfClass:NSClassFromString(@"WailsWindow")]) {
				continue;
			}
			applyContentMinSize(window, minWidth, minHeight);
			if (![window setFrameUsingName:frameName]) {
				fitIntoVisibleFrame(window);
			}
			[window setFrameAutosaveName:frameName];
			applyPageZoom(window, designWidth, designHeight, minScale);
			NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
			[center addObserverForName:NSWindowDidResizeNotification object:window queue:[NSOperationQueue mainQueue]
				usingBlock:^(NSNotification *note) {
					applyPageZoom(window, designWidth, designHeight, minScale);
				}];
			// wails resets the minimum size to its own (zero) value when fullscreen ends.
			[center addObserverForName:NSWindowDidExitFullScreenNotification object:window queue:[NSOperationQueue mainQueue]
				usingBlock:^(NSNotification *note) {
					dispatch_async(dispatch_get_main_queue(), ^{
						applyContentMinSize(window, minWidth, minHeight);
					});
				}];
			return;
		}
		NSLog(@"kontor: no WailsWindow found; window frame and page zoom are not managed");
	});
}

// Every scheme the page links to: web pages, mail, the editors in src/utils/worktree.ts and the pages of
// System Settings that notify.settingsURL and CalendarSettings.vue name. Never file: or javascript:.
static bool opensOutside(const char *url) {
	static const char *const schemes[] = {"http:", "https:", "mailto:", "vscode:", "cursor:",
		"x-apple.systempreferences:com.apple.Notifications-Settings.extension?",
		"x-apple.systempreferences:com.apple.preference.security?Privacy_Calendars"};
	for (size_t i = 0; url != NULL && i < sizeof(schemes) / sizeof(schemes[0]); i++) {
		if (strncasecmp(url, schemes[i], strlen(schemes[i])) == 0) {
			return true;
		}
	}
	return false;
}

// WKUIDelegate: the page asks for a new window. It gets none (nil), the user's browser opens the link.
static WKWebView *openNewWindowOutside(id self, SEL _cmd, WKWebView *webView, WKWebViewConfiguration *configuration, WKNavigationAction *action, WKWindowFeatures *features) {
	NSURL *url = [[action request] URL];
	if (opensOutside([[url absoluteString] UTF8String])) {
		[[NSWorkspace sharedWorkspace] openURL:url];
	}
	return nil;
}

// WKUIDelegate: window.confirm. Without it the page always gets "no" and shows nothing.
static void confirmInAlert(id self, SEL _cmd, WKWebView *webView, NSString *message, WKFrameInfo *frame, void (^answer)(BOOL)) {
	NSAlert *alert = [[NSAlert alloc] init];
	[alert setMessageText:message];
	[alert addButtonWithTitle:@"OK"];
	[alert addButtonWithTitle:@"Cancel"];
	answer([alert runModal] == NSAlertFirstButtonReturn);
	[alert release];
}

// Adds the methods that wails' WKUIDelegate lacks. WebKit looks for them when the delegate is set, so this must run before wails.Run.
static bool completeUIDelegate(void) {
	Class delegate = NSClassFromString(@"WailsContext");
	bool links = class_addMethod(delegate,
		@selector(webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:),
		(IMP)openNewWindowOutside, "@@:@@@@");
	bool confirm = class_addMethod(delegate,
		@selector(webView:runJavaScriptConfirmPanelWithMessage:initiatedByFrame:completionHandler:),
		(IMP)confirmInAlert, "v@:@@@@?");
	return links && confirm;
}
*/
import "C"

import "unsafe"

// windowFrameName keys the main window's frame in the app's user defaults.
const windowFrameName = "KontorMainWindow"

// A window below the design size zooms the page out, down to minPageZoom; the content never shrinks past what that floor fits.
const (
	designWidth  = 1400
	designHeight = 900
	minPageZoom  = 0.65
	minWidth     = int(designWidth * minPageZoom)
	minHeight    = int(designHeight * minPageZoom)
)

func setUpMainWindow() {
	name := C.CString(windowFrameName)
	defer C.free(unsafe.Pointer(name))
	C.setUpMainWindow(name, designWidth, designHeight, minPageZoom, C.double(minWidth), C.double(minHeight))
}

func pageZoomFor(width, height float64) float64 {
	return float64(C.kontorPageZoom(C.double(width), C.double(height), designWidth, designHeight, minPageZoom))
}

// completeUIDelegate makes links with target="_blank" open in the default browser and window.confirm ask. Call it before wails.Run.
func completeUIDelegate() bool { return bool(C.completeUIDelegate()) }

func opensOutside(url string) bool {
	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cURL))
	return bool(C.opensOutside(cURL))
}
