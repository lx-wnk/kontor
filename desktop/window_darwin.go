//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>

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

static int isExternalURLScheme(const char *urlStr) {
	if (urlStr == NULL || urlStr[0] == '\0') return 0;
	const char *sep = strstr(urlStr, "://");
	if (sep == NULL) return 0;
	size_t schemeLen = sep - urlStr;
	if (schemeLen == 0 || schemeLen > 8) return 0;
	char scheme[9];
	for (size_t i = 0; i < schemeLen; i++) {
		scheme[i] = tolower((unsigned char)urlStr[i]);
	}
	scheme[schemeLen] = '\0';
	return (strcmp(scheme, "http") == 0 || strcmp(scheme, "https") == 0) ? 1 : 0;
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
			// Open target=_blank links (http/https) in the system browser.
			WKWebView *wv = findWebView([window contentView]);
			if (wv != nil) {
				id delegate = [wv UIDelegate];
				if (delegate != nil) {
					SEL sel = @selector(webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:);
					if (![delegate respondsToSelector:sel]) {
						Class cls = [delegate class];
						class_addMethod(cls, sel,
							imp_implementationWithBlock(^WKWebView *(id self, WKWebView *webView, WKWebViewConfiguration *config, WKNavigationAction *action, WKWindowFeatures *features) {
								NSURL *url = action.request.URL;
								if (url != nil && isExternalURLScheme([[url absoluteString] UTF8String])) {
									[[NSWorkspace sharedWorkspace] openURL:url];
								}
								return nil;
							}),
							"@@:@@@@");
						// WebKit reads the delegate's selectors only when it is set.
						[wv setUIDelegate:delegate];
					}
				}
			}
			return;
		}
		NSLog(@"kontor: no WailsWindow found; window frame and page zoom are not managed");
	});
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

func isExternalURLScheme(url string) bool {
	cs := C.CString(url)
	defer C.free(unsafe.Pointer(cs))
	return C.isExternalURLScheme(cs) != 0
}

func pageZoomFor(width, height float64) float64 {
	return float64(C.kontorPageZoom(C.double(width), C.double(height), designWidth, designHeight, minPageZoom))
}
