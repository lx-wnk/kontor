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

const { status, dialogOpen, check } = useUpdate()
const checking = ref(false)

const { items, refetch, update } = useSettings()
const betaLabel = SETTING_LABELS[PRERELEASE_KEY]
const betaOn = () => parseBool(items.value.find(i => i.key === PRERELEASE_KEY)?.value)

async function toggleBeta() {
  try {
    await update(PRERELEASE_KEY, String(!betaOn())) // the saved setting refreshes the update status
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save setting'))
  }
}

onMounted(refetch)

async function checkNow() {
  checking.value = true
  try {
    await check()
  }
  catch (e) {
    toast.error(errorMessage(e, 'Could not check for updates'))
  }
  finally {
    checking.value = false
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
        You are running {{ status.current }}.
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

      <div class="flex gap-2">
        <AppButton v-if="status.available" variant="primary" size="sm" data-testid="update-show" @click="dialogOpen = true">
          Show update…
        </AppButton>
        <AppButton variant="secondary" size="sm" data-testid="update-check" :disabled="checking" @click="checkNow">
          Check now
        </AppButton>
      </div>
    </template>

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
  </div>
</template>
