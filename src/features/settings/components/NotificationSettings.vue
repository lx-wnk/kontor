<script setup lang="ts">
import type { NotificationChannel } from '@/features/settings/composables/useNotifications'
import { useEventListener } from '@vueuse/core'
import { computed, onMounted, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { toast } from '@/composables/useToast'
import { useNotifications } from '@/features/settings/composables/useNotifications'
import { usePushSubscription } from '@/features/settings/composables/usePushSubscription'
import { useSettings } from '@/features/settings/composables/useSettings'
import { SETTING_LABELS } from '@/features/settings/settingLabels'
import { errorMessage } from '@/utils/errorMessage'
import { formatDateTime } from '@/utils/format'
import { parseBool } from '@/utils/parseBool'

const EVENT_KEYS = ['notify.needsYou', 'notify.taskFailed', 'notify.taskFinished']
const KEY_URL = 'notify.webhookUrl'
const KEY_SECRET = 'notify.webhookSecret'

const { items, loading, error: settingsError, refetch, update } = useSettings()
const { channels, error: channelsError, refetch: refetchChannels, test } = useNotifications()
const push = usePushSubscription()

const valueOf = (key: string) => items.value.find(i => i.key === key)?.value ?? ''
const isOn = (key: string) => parseBool(valueOf(key))

onMounted(() => {
  void refetch()
  void refetchChannels()
  void push.refresh()
})

// Back from System Settings, the permission may have changed.
useEventListener(window, 'focus', () => refetchChannels())

async function toggle(key: string) {
  try {
    await update(key, String(!isOn(key)))
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save setting'))
  }
}

// Seeded once: items also changes after every save, which must not undo typing.
const url = ref('')
const secret = ref('')
const stopSeeding = watch(items, () => {
  url.value = valueOf(KEY_URL)
  secret.value = valueOf(KEY_SECRET)
  stopSeeding()
})

const busy = ref<NotificationChannel | 'push' | 'save' | null>(null)

async function saveWebhook() {
  busy.value = 'save'
  try {
    await update(KEY_URL, url.value.trim())
    await update(KEY_SECRET, secret.value) // sent back unchanged, the mask keeps the stored secret
    secret.value = valueOf(KEY_SECRET)
    toast.success('Webhook saved.')
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save the webhook'))
  }
  finally {
    busy.value = null
  }
}

async function togglePush() {
  busy.value = 'push'
  await (push.state.value === 'subscribed' ? push.disable() : push.enable())
  busy.value = null
}

async function sendTest(channel: NotificationChannel) {
  busy.value = channel
  try {
    await test(channel)
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to send the test'))
  }
  finally {
    busy.value = null
  }
}

const pushProblem = computed(() => {
  if (push.state.value === 'denied')
    return 'Your browser blocks notifications from Kontor. Allow them in the site settings of the browser.'
  return push.error.value
})

const places = computed(() => [
  {
    channel: 'desktop' as const,
    ...SETTING_LABELS['notify.desktop'],
    on: isOn('notify.desktop'),
    unavailable: channels.value.desktop?.unavailable,
    toggle: () => toggle('notify.desktop'),
  },
  {
    channel: 'browser' as const,
    label: 'In this browser',
    help: 'Set per browser. The browser must be running, a Kontor tab need not be open. A test goes to every browser that is on.',
    on: push.state.value === 'subscribed',
    unavailable: push.supported.value ? undefined : 'This window cannot receive push notifications. Open Kontor in a browser that supports them.',
    problem: pushProblem.value,
    toggle: togglePush,
  },
  {
    channel: 'webhook' as const,
    ...SETTING_LABELS['notify.webhook'],
    on: isOn('notify.webhook'),
    unavailable: valueOf(KEY_URL) ? undefined : 'Save a URL first.',
    toggle: () => toggle('notify.webhook'),
  },
].map(p => ({ ...p, last: channels.value[p.channel]?.last, settingsUrl: channels.value[p.channel]?.settingsUrl })))
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="notification-settings">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        Notifications
      </h3>
      <p class="text-xs text-fg-mute">
        Kontor tells you about new things, also while no tab is open. Pick at least one event and one place. A notification holds a title,
        the project or task name and at most a tool name.
      </p>
    </div>

    <p v-if="settingsError || channelsError" class="k-field__error" role="alert">
      {{ settingsError || channelsError }}
    </p>
    <p v-if="loading" class="text-fg-mute text-sm">
      Loading…
    </p>
    <template v-else-if="!settingsError">
      <h3 class="text-sm font-semibold text-fg-soft">
        Tell me when
      </h3>
      <div v-for="key in EVENT_KEYS" :key="key" class="set-row">
        <div class="set-row__text">
          <span :id="`${key}-l`" class="k-field__label">{{ SETTING_LABELS[key].label }}</span>
          <span :id="`${key}-h`" class="k-field__hint">{{ SETTING_LABELS[key].help }}</span>
        </div>
        <button
          type="button"
          class="k-toggle"
          role="switch"
          :aria-checked="isOn(key)"
          :aria-labelledby="`${key}-l`"
          :aria-describedby="`${key}-h`"
          :data-testid="key"
          @click="toggle(key)"
        />
      </div>

      <h3 class="text-sm font-semibold text-fg-soft">
        Where
      </h3>
      <div v-for="p in places" :key="p.channel" class="flex flex-col gap-2" :data-testid="`notify-place-${p.channel}`">
        <div class="set-row">
          <div class="set-row__text">
            <span :id="`notify-${p.channel}-l`" class="k-field__label">{{ p.label }}</span>
            <span :id="`notify-${p.channel}-h`" class="k-field__hint">
              {{ p.help }}
              <template v-if="p.unavailable && p.unavailable !== p.last?.error"> Not available: {{ p.unavailable }}</template>
            </span>
          </div>
          <!-- A place that stopped working can still be switched off. -->
          <button
            type="button"
            class="k-toggle"
            role="switch"
            :aria-checked="p.on"
            :aria-labelledby="`notify-${p.channel}-l`"
            :aria-describedby="`notify-${p.channel}-h`"
            :disabled="(!!p.unavailable && !p.on) || busy === 'push'"
            :data-testid="`notify-${p.channel}`"
            @click="p.toggle"
          />
        </div>
        <p v-if="p.problem" class="k-field__error" role="alert">
          {{ p.problem }}
        </p>

        <form v-if="p.channel === 'webhook'" class="flex flex-col gap-2 max-w-md" @submit.prevent="saveWebhook">
          <label class="k-field__label" for="notify-webhook-url">URL</label>
          <input
            id="notify-webhook-url"
            v-model="url"
            type="url"
            class="k-input"
            placeholder="https://hooks.example.com/…"
            aria-describedby="notify-webhook-url-h"
          >
          <span id="notify-webhook-url-h" class="k-field__hint">Must be reachable on the public internet. Private and local addresses are refused.</span>
          <label class="k-field__label" for="notify-webhook-secret">Signing secret (optional)</label>
          <input
            id="notify-webhook-secret"
            v-model="secret"
            type="password"
            autocomplete="off"
            class="k-input"
            aria-describedby="notify-webhook-secret-h"
          >
          <span id="notify-webhook-secret-h" class="k-field__hint">Signs every message in the <code>X-Kontor-Signature</code> header. Stored encrypted.</span>
          <AppButton type="submit" size="sm" class="self-start" :disabled="busy !== null">
            Save webhook
          </AppButton>
        </form>

        <div class="flex items-center gap-3">
          <AppButton
            size="sm"
            :disabled="(!!p.unavailable && !p.settingsUrl) || busy !== null || (p.channel === 'browser' && !p.on)"
            :aria-label="`Send a test: ${p.label}`"
            :data-testid="`notify-test-${p.channel}`"
            @click="sendTest(p.channel)"
          >
            {{ busy === p.channel ? 'Sending…' : 'Send a test' }}
          </AppButton>
          <a
            v-if="p.settingsUrl"
            class="k-btn k-btn--secondary k-btn--sm"
            :href="p.settingsUrl"
            target="_blank"
            rel="noopener noreferrer"
            data-testid="notify-open-settings"
          >
            Open System Settings
          </a>
          <p role="status" class="text-xs" :class="p.last && !p.last.ok ? 'text-danger-text' : 'text-fg-mute'">
            <template v-if="p.last">
              {{ p.last.ok ? `Last sent ${formatDateTime(p.last.at)}.` : `Failed ${formatDateTime(p.last.at)}: ${p.last.error}` }}
            </template>
          </p>
        </div>
      </div>
    </template>
  </div>
</template>
