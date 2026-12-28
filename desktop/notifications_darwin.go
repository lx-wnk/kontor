//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lx-wnk/kontor/server/serverapp"
)

// showNotifications makes the app show Kontor's notifications itself. One that
// osascript shows belongs to Script Editor, which is what a click on it opens.
// Outside a signed bundle (`task desktop:run`) macOS offers none of this, and
// osascript stays in charge.
func showNotifications(ctx context.Context, instance *serverapp.Instance) {
	if err := runtime.InitializeNotifications(ctx); err != nil {
		log.Printf("notifications stay with osascript: %v", err)
		return
	}
	runtime.OnNotificationResponse(ctx, func(result runtime.NotificationResult) {
		if result.Error != nil {
			log.Printf("could not read a click on a notification: %v", result.Error)
			return
		}
		runtime.WindowUnminimise(ctx)
		runtime.WindowShow(ctx)
		runtime.WindowExecJS(ctx, openScript(result.Response.ID))
	})

	// macOS asks the user on the first notification, not when the app starts.
	var asking sync.Mutex
	instance.OnDesktopNotification(func(key, title, body string) error {
		asking.Lock()
		allowed, err := runtime.RequestNotificationAuthorization(ctx)
		asking.Unlock()
		if err != nil {
			return err
		}
		if !allowed {
			return errors.New("macOS does not allow Kontor to show notifications")
		}
		return runtime.SendNotification(ctx, runtime.NotificationOptions{ID: key, Title: title, Body: body})
	})
}

// openScript tells the page which notification was clicked; src/utils/openTarget.ts listens.
func openScript(key string) string {
	detail, _ := json.Marshal(key) // a string always encodes, and <, > and & come out escaped
	return `window.dispatchEvent(new CustomEvent("kontor:open", { detail: ` + string(detail) + ` }))`
}
