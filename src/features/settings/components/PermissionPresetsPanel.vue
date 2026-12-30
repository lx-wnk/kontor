<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { usePermissionPresets } from '@/composables/usePermissionPresets'
import { toast } from '@/composables/useToast'
import { errorMessage } from '@/utils/errorMessage'

const { presets, load: loadPresetsData, revoke: revokePreset } = usePermissionPresets()
const presetsLoading = ref(false)
const confirmResetCwd = ref<string | null>(null)

async function loadPresets() {
  presetsLoading.value = true
  try {
    await loadPresetsData()
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to load'))
  }
  finally {
    presetsLoading.value = false
  }
}

async function resetPresets(projectCwd: string) {
  try {
    await revokePreset(projectCwd)
    confirmResetCwd.value = null
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to reset'))
  }
}

function basename(path: string): string {
  return path.split('/').filter(Boolean).pop() ?? path
}

// Capture phase, ahead of the dialog's own Escape handler: Esc cancels an open confirm only.
function onEscape(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !confirmResetCwd.value)
    return
  confirmResetCwd.value = null
  e.stopPropagation()
}

onMounted(() => {
  window.addEventListener('keydown', onEscape, true)
  void loadPresets()
})
onUnmounted(() => window.removeEventListener('keydown', onEscape, true))
</script>

<template>
  <div>
    <h3 class="text-[1.0625rem] font-bold text-fg mb-1">
      Permissions
    </h3>
    <p class="text-xs text-fg-mute mb-5">
      Auto-saved tool permissions per project. Reset removes all stored permissions for this project.
    </p>
    <div v-if="presetsLoading" class="text-center py-12 text-fg-mute text-sm">
      Loading...
    </div>
    <div v-else-if="presets.length === 0" class="text-center py-8 text-fg-mute text-sm">
      No saved permissions.
    </div>
    <table v-else class="w-full border-collapse text-[0.8125rem]">
      <thead>
        <tr>
          <th class="text-left text-[0.6875rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
            Project
          </th>
          <th class="text-left text-[0.6875rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
            Count
          </th>
          <th class="text-left text-[0.6875rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
            Actions
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="p in presets" :key="p.projectCwd">
          <td class="px-3 py-2.5 border-b border-line text-fg font-mono text-xs" :title="p.projectCwd">
            {{ basename(p.projectCwd) }}
          </td>
          <td class="px-3 py-2.5 border-b border-line text-fg-mute whitespace-nowrap">
            {{ p.entries.length }} {{ p.entries.length === 1 ? 'Tool' : 'Tools' }}
          </td>
          <td class="px-3 py-2.5 border-b border-line whitespace-nowrap">
            <template v-if="confirmResetCwd === p.projectCwd">
              <AppButton variant="danger" size="sm" class="mr-1" @click="resetPresets(p.projectCwd)">
                Yes, reset
              </AppButton>
              <AppButton variant="secondary" size="sm" @click="confirmResetCwd = null">
                Cancel
              </AppButton>
            </template>
            <button v-else type="button" class="bg-transparent border-none text-fg-mute cursor-pointer text-sm px-2 py-1 rounded hover:bg-danger-soft hover:text-danger-text" @click="confirmResetCwd = p.projectCwd">
              Reset
            </button>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
