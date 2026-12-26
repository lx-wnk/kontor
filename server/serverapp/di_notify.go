package serverapp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/config"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/notify"
	"github.com/lx-wnk/kontor/server/internal/settings"
	"github.com/lx-wnk/kontor/server/internal/sse"
	wpservice "github.com/lx-wnk/kontor/server/internal/webpush"
)

// eventSettings maps each notification event to its switch.
var eventSettings = map[string]string{
	notify.EventNeedsYou:     "notify.needsYou",
	notify.EventTaskFailed:   "notify.taskFailed",
	notify.EventTaskFinished: "notify.taskFinished",
}

func provideNotifySender(ctx context.Context, cfg config.Config, svc *settings.Service, oldCfg repo.PipelineConfigRepo, markers db.MarkerStore, push *wpservice.Service, agents *sse.Broadcaster, taskEvents *sse.TaskBroadcaster, taskHandler *tasks.Handler) *notify.Sender {
	if err := migrateNotificationSettings(ctx, svc, oldCfg, markers); err != nil {
		slog.Warn("notify: old notification settings not taken over, trying again on the next start", "err", err)
	}
	// After the migration: this check needs DNS, and a start without network must not drop a stored URL.
	svc.OnPreSave(func(ctx context.Context, key, value string) error {
		if key != "notify.webhookUrl" {
			return nil
		}
		return notify.CheckWebhookURL(ctx, value)
	})

	webhook := notify.NewWebhook(
		fmt.Sprintf("http://127.0.0.1:%d/", cfg.Port),
		func() string { return svc.String("notify.webhookUrl") },
		func(ctx context.Context) (string, error) { return svc.Secret(ctx, "notify.webhookSecret") },
	)
	sender := notify.New(notify.Options{
		Agents:       agents,
		Tasks:        taskEvents,
		TaskSnapshot: taskHandler.Snapshot,
		Enabled:      func(event string) bool { return svc.Bool(eventSettings[event]) },
		Channels: []notify.Channel{
			{
				Name:        "desktop",
				Unavailable: notify.DesktopUnavailable,
				Enabled:     func(context.Context) bool { return svc.Bool("notify.desktop") && notify.DesktopUnavailable() == "" },
				Send:        notify.SendDesktop,
			},
			{
				Name: "browser",
				Enabled: func(ctx context.Context) bool {
					has, err := push.HasSubscriptions(ctx)
					if err != nil {
						slog.Warn("notify: reading push subscriptions failed", "err", err)
					}
					return has
				},
				Send: func(ctx context.Context, m notify.Message) error { return sendBrowserPush(ctx, push, m) },
			},
			{
				Name: "webhook",
				Enabled: func(context.Context) bool {
					return svc.Bool("notify.webhook") && svc.String("notify.webhookUrl") != ""
				},
				Send: webhook.Send,
			},
		},
	})
	push.OnChange = sender.Refresh
	svc.OnChange(func(_ context.Context, key string) {
		if strings.HasPrefix(key, "notify.") {
			sender.Refresh()
		}
	})
	return sender
}

// sendBrowserPush sends the shape src/utils/pushPayload.ts reads.
func sendBrowserPush(ctx context.Context, push *wpservice.Service, m notify.Message) error {
	payload, err := json.Marshal(map[string]string{"title": m.Title, "body": m.Body, "url": "/", "tag": m.Key})
	if err != nil {
		return err
	}
	failed, err := push.SendToAll(ctx, payload)
	if err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("the push service did not take the notification for %d registered browser(s)", failed)
	}
	return nil
}

const notifyMigrationMarker = "notification-settings-v1"

// migrateNotificationSettings takes over what the old event × channel matrix
// stored, once. Only browser push for approvals ever sent anything, so only that
// switches something on. A stored webhook URL and signing secret are kept as
// values with the webhook off; the secret moves out of its clear-text row.
func migrateNotificationSettings(ctx context.Context, svc *settings.Service, old repo.PipelineConfigRepo, markers db.MarkerStore) error {
	done, err := markers.Has(ctx, notifyMigrationMarker)
	if err != nil || done {
		return err
	}
	rows, err := old.GetAll(ctx)
	if err != nil {
		return err
	}
	if url := rows["notif:config:webhook_url"]; url != "" {
		if err := svc.Set(ctx, "notify.webhookUrl", url); err != nil {
			return err
		}
	}
	// Two routes stored the secret, under two keys.
	for _, key := range []string{"notif:config:webhook_hmac_secret", "webhook_hmac_secret"} {
		secret := rows[key]
		if secret == "" {
			continue
		}
		if err := svc.Set(ctx, "notify.webhookSecret", secret); err != nil {
			return err
		}
		if err := old.Delete(ctx, key); err != nil {
			return err
		}
	}
	var approval struct {
		Channels []string `json:"channels"`
		Enabled  bool     `json:"enabled"`
	}
	if raw := rows["notif:pref:approval_needed"]; raw != "" && json.Unmarshal([]byte(raw), &approval) == nil &&
		approval.Enabled && slices.Contains(approval.Channels, "browser") {
		if err := svc.Set(ctx, "notify.needsYou", "true"); err != nil {
			return err
		}
	}
	return markers.Record(ctx, notifyMigrationMarker)
}
