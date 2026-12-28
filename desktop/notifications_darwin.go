//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"log"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// openWhatIsClicked shows in the window what a clicked notification is about.
func openWhatIsClicked(ctx context.Context) {
	runtime.OnNotificationResponse(ctx, func(result runtime.NotificationResult) {
		if result.Error != nil {
			log.Printf("could not read a click on a notification: %v", result.Error)
			return
		}
		runtime.WindowUnminimise(ctx)
		runtime.WindowShow(ctx)
		runtime.WindowExecJS(ctx, openScript(result.Response.ID))
	})
}

// openScript tells the page which notification was clicked; src/utils/openTarget.ts listens.
func openScript(key string) string {
	detail, _ := json.Marshal(key) // a string always encodes, and <, > and & come out escaped
	return `window.dispatchEvent(new CustomEvent("kontor:open", { detail: ` + string(detail) + ` }))`
}
