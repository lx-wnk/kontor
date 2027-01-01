<script setup lang="ts">
import type { CalendarSources } from '@/features/calendar'
import { useEventListener } from '@vueuse/core'
import { onMounted, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { toast } from '@/composables/useToast'
import { addFeed, connectMac, fetchSources, removeFeed } from '@/features/calendar'
import { useSettings } from '@/features/settings/composables/useSettings'
import { errorMessage } from '@/utils/errorMessage'

// The desktop app lets this exact link through: opensOutside in desktop/window_darwin.go.
const MAC_SETTINGS_URL = 'x-apple.systempreferences:com.apple.preference.security?Privacy_Calendars'

const { update } = useSettings()
const sources = ref<CalendarSources | null>(null)
const error = ref('')
const busy = ref<'mac' | 'feed' | null>(null)
const name = ref('')
const url = ref('')
const feedError = ref('')

async function refetch() {
  try {
    sources.value = await fetchSources()
    error.value = ''
  }
  catch (e) {
    error.value = errorMessage(e, 'Failed to load the calendars')
  }
}
onMounted(refetch)
// Back from System Settings, the permission may have changed.
useEventListener(window, 'focus', () => refetch())

async function toggleMac() {
  busy.value = 'mac'
  try {
    if (sources.value?.mac.on) {
      await update('calendar.mac', 'false')
      await refetch()
    }
    else {
      sources.value = await connectMac()
    }
  }
  catch (e) {
    await refetch()
    const denied = sources.value?.mac.access === 'denied'
    toast.error(errorMessage(e, 'Failed to connect the calendars of this Mac'), undefined, denied
      ? { label: 'Open System Settings', run: () => window.open(MAC_SETTINGS_URL, '_blank', 'noopener') }
      : undefined)
  }
  finally {
    busy.value = null
  }
}

async function toggleCalendar(id: string) {
  const mac = sources.value!.mac
  busy.value = 'mac'
  try {
    const hidden = mac.calendars.filter(c => c.hidden !== (c.id === id)).map(c => c.id)
    await update('calendar.macHidden', hidden.join(','))
    await refetch()
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save setting'))
  }
  finally {
    busy.value = null
  }
}

async function add() {
  busy.value = 'feed'
  feedError.value = ''
  try {
    sources.value = await addFeed(name.value, url.value)
    name.value = ''
    url.value = ''
  }
  catch (e) {
    feedError.value = errorMessage(e, 'Failed to add the calendar')
  }
  finally {
    busy.value = null
  }
}

async function remove(id: string) {
  busy.value = 'feed'
  try {
    sources.value = await removeFeed(id)
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to remove the calendar'))
  }
  finally {
    busy.value = null
  }
}
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="calendar-settings">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        Calendar
      </h3>
      <p class="text-xs text-fg-mute">
        Shows your appointments of today and tomorrow on the Zentrale. Kontor only reads them, stores none and gives agents no tool for them.
      </p>
    </div>

    <p v-if="error" class="k-field__error" role="alert">
      {{ error }}
    </p>
    <p v-else-if="!sources" class="text-fg-mute text-sm" role="status">
      Loading…
    </p>
    <template v-if="sources">
      <div class="set-row">
        <div class="set-row__text">
          <span id="calendar-mac-l" class="k-field__label">Calendars of this Mac</span>
          <span id="calendar-mac-h" class="k-field__hint">
            <template v-if="!sources.mac.available">Only in the Kontor app for macOS.</template>
            <template v-else-if="sources.mac.access === 'denied'">
              macOS does not let Kontor read your calendars. Allow full access under System Settings › Privacy &amp; Security › Calendars.
            </template>
            <template v-else>
              Everything the Calendar app shows, such as iCloud, Google and subscribed calendars. macOS only offers “full access”, but Kontor changes nothing.
            </template>
          </span>
        </div>
        <button
          type="button"
          class="k-toggle"
          role="switch"
          :aria-checked="sources.mac.on"
          aria-labelledby="calendar-mac-l"
          aria-describedby="calendar-mac-h"
          :disabled="busy !== null || (!sources.mac.on && (!sources.mac.available || sources.mac.access === 'denied'))"
          data-testid="calendar-mac"
          @click="toggleMac"
        />
      </div>
      <a
        v-if="sources.mac.available && sources.mac.access === 'denied'"
        class="k-btn k-btn--secondary k-btn--sm self-start"
        :href="MAC_SETTINGS_URL"
        target="_blank"
        rel="noopener noreferrer"
        data-testid="calendar-open-settings"
      >
        Open System Settings
      </a>
      <p v-if="sources.mac.error" class="k-field__error" role="alert">
        {{ sources.mac.error }}
      </p>
      <fieldset v-if="sources.mac.calendars.length" class="flex flex-col gap-2" :disabled="busy !== null">
        <legend class="k-field__label mb-2">
          Show these calendars
        </legend>
        <label v-for="c in sources.mac.calendars" :key="c.id" class="flex items-center gap-2 text-sm text-fg">
          <input type="checkbox" :checked="!c.hidden" @change="toggleCalendar(c.id)">
          {{ c.title }} <span class="text-xs text-fg-mute">{{ c.account }}</span>
        </label>
      </fieldset>

      <h3 class="text-sm font-semibold text-fg-soft">
        Calendar links (iCal)
      </h3>
      <ul v-if="sources.feeds.length" class="flex flex-col gap-2">
        <li v-for="f in sources.feeds" :key="f.id" class="set-row" data-testid="calendar-feed">
          <div class="set-row__text">
            <span class="k-field__label">{{ f.name }}</span>
            <span class="k-field__hint">{{ f.host }}</span>
          </div>
          <AppButton size="sm" :disabled="busy !== null" :aria-label="`Remove ${f.name}`" @click="remove(f.id)">
            Remove
          </AppButton>
        </li>
      </ul>
      <form class="flex flex-col gap-2 max-w-md" @submit.prevent="add">
        <label class="k-field__label" for="calendar-url">Link</label>
        <input
          id="calendar-url"
          v-model="url"
          type="text"
          inputmode="url"
          required
          autocomplete="off"
          spellcheck="false"
          class="k-input"
          placeholder="https://… or webcal://…"
          aria-describedby="calendar-url-h"
        >
        <span id="calendar-url-h" class="k-field__hint">
          Google: the calendar's settings, “Secret address in iCal format”. Outlook on the web: Settings › Calendar › Shared calendars › Publish a calendar, the ICS link.
          Whoever has the link can read the calendar, so Kontor stores it encrypted and does not show it again.
        </span>
        <label class="k-field__label" for="calendar-name">Name (optional)</label>
        <input id="calendar-name" v-model="name" type="text" maxlength="80" autocomplete="off" class="k-input">
        <p v-if="feedError" class="k-field__error" role="alert">
          {{ feedError }}
        </p>
        <AppButton type="submit" size="sm" class="self-start" :disabled="busy !== null" data-testid="calendar-add">
          {{ busy === 'feed' ? 'Saving…' : 'Add calendar' }}
        </AppButton>
      </form>
    </template>
  </div>
</template>
