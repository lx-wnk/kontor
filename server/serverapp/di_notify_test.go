package serverapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/notify"
	"github.com/lx-wnk/kontor/server/internal/secretbox"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

// The rows as the event × channel matrix stored them.
func TestMigrateNotificationSettings(t *testing.T) {
	const everything = `{"eventType":"x","channels":["webhook","email","browser","system"],"enabled":true}`
	for name, tc := range map[string]struct {
		old  map[string]string
		want map[string]string
	}{
		"browser push for approvals was on": {
			map[string]string{"notif:pref:approval_needed": `{"eventType":"approval_needed","channels":["webhook","browser"],"enabled":true}`},
			map[string]string{"notify.needsYou": "true"},
		},
		"approvals ticked but switched off": {
			map[string]string{"notif:pref:approval_needed": `{"eventType":"approval_needed","channels":["browser"],"enabled":false}`},
			nil,
		},
		"approvals without the browser": {
			map[string]string{"notif:pref:approval_needed": `{"eventType":"approval_needed","channels":["webhook","system"],"enabled":true}`},
			nil,
		},
		"events that never sent": {
			map[string]string{"notif:pref:on_hold": everything, "notif:pref:completed": everything, "notif:pref:failed": everything, "notif:pref:budget_exceeded": everything, "notif:pref:iteration_warning": everything},
			nil,
		},
		"a webhook that never sent": {
			map[string]string{"notif:config:webhook_url": "https://hooks.example.com/x", "webhook_hmac_enabled": "true", "webhook_hmac_secret": "0123456789"},
			map[string]string{"notify.webhookUrl": "https://hooks.example.com/x", "notify.webhookSecret": "0123456789"},
		},
		"nothing stored": {},
	} {
		t.Run(name, func(t *testing.T) {
			bundle, err := db.Open(":memory:")
			require.NoError(t, err)
			t.Cleanup(func() { _ = bundle.Close() })
			box, err := secretbox.New(make([]byte, 32))
			require.NoError(t, err)
			svc := settings.New(settingsRepoAdapter{inner: repo.NewAppSettingRepo(bundle.Client)}, box)
			require.NoError(t, svc.Load(t.Context()))
			old := repo.NewPipelineConfigRepo(bundle.Client)
			for k, v := range tc.old {
				require.NoError(t, old.Set(t.Context(), k, v))
			}
			markers := db.MarkerStore{DB: bundle.DB}
			require.NoError(t, migrateNotificationSettings(t.Context(), svc, old, markers))

			for key, value := range svc.Effective() {
				def, _ := settings.Lookup(key)
				if def.Category != "notify" {
					continue
				}
				if def.Secret {
					value, err = svc.Secret(t.Context(), key)
					require.NoError(t, err)
				}
				want, ok := tc.want[key]
				if !ok {
					want = def.Default
				}
				assert.Equal(t, want, value, key)
			}
			assert.Empty(t, old.GetString(t.Context(), "webhook_hmac_secret", ""), "the clear-text secret is gone")

			// A second start changes nothing the user decided since.
			require.NoError(t, svc.Set(t.Context(), "notify.needsYou", "false"))
			require.NoError(t, migrateNotificationSettings(t.Context(), svc, old, markers))
			assert.False(t, svc.Bool("notify.needsYou"))
		})
	}
}

func TestEveryNotificationEventHasASwitch(t *testing.T) {
	for _, e := range notify.Events {
		_, ok := settings.Lookup(eventSettings[e])
		assert.True(t, ok, e)
	}
}
