<script setup lang="ts">
import type { SettingChange } from '../composables/useSettingChanges'
import { onMounted } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { formatDateTime } from '@/utils/format'
import { describeChange, useSettingChanges } from '../composables/useSettingChanges'

const { changes, error, refetch, undo } = useSettingChanges()
onMounted(refetch)

function origin(c: SettingChange): string {
  const who = c.by === 'session' ? 'Kontor session' : 'You'
  const what = c.undoes ? `${who}, undoing a change` : who
  return `${what} · ${formatDateTime(c.at)}${c.state === 'replaced' ? ' · changed again since' : ''}`
}
</script>

<template>
  <span class="k-field__hint">
    Ask the Kontor session to change the theme, your pages and tiles, notifications or token budgets, for example
    <em>add a page with my costs</em>. The last 50 changes are listed here. Undoing one brings back the value from before it.
  </span>
  <p v-if="error" role="alert" class="text-xs text-danger-text">
    {{ error }}
  </p>
  <p v-else-if="!changes.length" class="text-xs text-fg-mute" data-testid="setting-changes-empty">
    No changes yet.
  </p>
  <div v-for="c in changes" :key="c.id" class="set-row" data-testid="setting-change">
    <div class="set-row__text">
      <span class="k-field__label">{{ describeChange(c) }}</span>
      <span class="k-field__hint">{{ origin(c) }}</span>
    </div>
    <span v-if="c.state === 'undone'" class="text-xs text-fg-mute">Undone</span>
    <AppButton v-else size="sm" variant="secondary" :aria-label="`${c.undoes ? 'Redo' : 'Undo'} ${describeChange(c)}`" @click="undo(c.id)">
      {{ c.undoes ? 'Redo' : 'Undo' }}
    </AppButton>
  </div>
</template>
