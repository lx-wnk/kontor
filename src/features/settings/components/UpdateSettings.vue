<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppChip from '@/components/ui/AppChip.vue'
import { toast } from '@/composables/useToast'
import { useSettings } from '@/features/settings/composables/useSettings'
import { useUpdate } from '@/features/settings/composables/useUpdate'
import { PRERELEASE_KEY, SETTING_LABELS } from '@/features/settings/settingLabels'
import { errorMessage } from '@/utils/errorMessage'
import { parseBool } from '@/utils/parseBool'

const { status, check, apply, refresh } = useUpdate()
const busy = ref<'check' | 'apply' | null>(null)

const { items, refetch, update } = useSettings()
const betaLabel = SETTING_LABELS[PRERELEASE_KEY]
const betaOn = () => parseBool(items.value.find(i => i.key === PRERELEASE_KEY)?.value)

async function toggleBeta() {
  try {
    await update(PRERELEASE_KEY, String(!betaOn()))
    await refresh()
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save setting'))
  }
}

onMounted(refetch)

async function run(what: 'check' | 'apply') {
  busy.value = what
  try {
    if (what === 'check') {
      await check()
    }
    else {
      await apply()
      toast.success('Update installed. Kontor is restarting.')
    }
  }
  catch (e) {
    toast.error(errorMessage(e, what === 'check' ? 'Could not check for updates' : 'Could not install the update'))
  }
  finally {
    busy.value = null
  }
}
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="update-settings">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        Updates
      </h3>
      <p class="text-xs text-fg-mute">
        Kontor asks GitHub once a day whether a new release exists. Turn that off with “Check for updates” under Advanced › Raw keys;
        “Check now” still works.
      </p>
    </div>

    <div v-if="!status" class="text-fg-mute text-sm">
      Loading…
    </div>
    <template v-else>
      <p class="text-sm text-fg" data-testid="update-state">
        Running {{ status.current }}.
        <template v-if="status.available && status.latest">
          {{ status.latest.version }} is available.
          <AppChip v-if="status.latest.prerelease" tone="neutral" data-testid="update-rc">
            Release candidate
          </AppChip>
        </template>
        <template v-else-if="status.latest">
          This is the latest release.
        </template>
      </p>
      <p v-if="status.error" class="text-xs text-danger-text" role="alert">
        {{ status.error }}
      </p>

      <div v-if="status.available && status.latest" class="flex flex-col gap-2">
        <AppButton
          v-if="status.method === 'self'"
          variant="primary"
          size="sm"
          class="self-start"
          data-testid="update-apply"
          :disabled="busy !== null"
          @click="run('apply')"
        >
          Update to {{ status.latest.version }} and restart
        </AppButton>
        <p v-else-if="status.command" class="text-xs text-fg-mute">
          This copy is managed by {{ status.method === 'homebrew' ? 'Homebrew' : 'Docker' }}. Update it with
          <code class="font-mono text-fg select-all" data-testid="update-command">{{ status.command }}</code>
        </p>
        <p v-else class="text-xs text-fg-mute">
          This copy cannot replace itself (desktop app, source build, or a folder Kontor may not write to).
          Download the new release from the release page.
        </p>
        <a :href="status.latest.url" target="_blank" rel="noopener noreferrer" class="text-xs text-accent underline self-start">
          Release page
        </a>
        <details class="text-xs">
          <summary class="cursor-pointer text-fg-soft">
            What's new in {{ status.latest.version }}
          </summary>
          <pre class="mt-2 whitespace-pre-wrap font-sans text-fg-soft max-h-80 overflow-y-auto">{{ status.latest.notes }}</pre>
        </details>
      </div>

      <div class="set-row">
        <div class="set-row__text">
          <span id="set-prerelease-l" class="k-field__label">{{ betaLabel.label }}</span>
          <span class="k-field__hint">{{ betaLabel.help }}</span>
        </div>
        <button
          type="button"
          class="k-toggle"
          role="switch"
          :aria-checked="betaOn()"
          aria-labelledby="set-prerelease-l"
          data-testid="update-prerelease-toggle"
          @click="toggleBeta"
        />
      </div>

      <AppButton variant="secondary" size="sm" class="self-start" data-testid="update-check" :disabled="busy !== null" @click="run('check')">
        Check now
      </AppButton>
    </template>
  </div>
</template>
