<script setup lang="ts">
import type { Spawner } from '@/types'
import { ref, toRef } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppCard from '@/components/ui/AppCard.vue'
import AppFieldLabel from '@/components/ui/AppFieldLabel.vue'
import AppInput from '@/components/ui/AppInput.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { importSession, useClaudeSpawnerPicker } from '@/features/cloud'
import { errorMessage } from '@/utils/errorMessage'

const props = defineProps<{ spawners: Spawner[] }>()

const { options: claudeSpawnerOptions, selectedId: spawnerId } = useClaudeSpawnerPicker(toRef(props, 'spawners'))
const url = ref('')
const title = ref('')
const importing = ref(false)
const error = ref('')

async function run() {
  if (!spawnerId.value || !url.value.trim() || importing.value)
    return
  importing.value = true
  error.value = ''
  try {
    await importSession({ spawnerId: spawnerId.value, url: url.value.trim(), title: title.value.trim() || undefined })
    url.value = ''
    title.value = ''
  }
  catch (err) {
    error.value = errorMessage(err)
  }
  finally {
    importing.value = false
  }
}
</script>

<template>
  <AppCard>
    <form class="flex flex-col gap-3 p-3" data-testid="import-form" @submit.prevent="run">
      <h2 class="heading">
        Import a session by link
      </h2>
      <div class="grid gap-3 sm:grid-cols-[14rem_1fr_14rem]">
        <div>
          <AppFieldLabel for="cloud-import-spawner">
            Spawner
          </AppFieldLabel>
          <AppSelect
            id="cloud-import-spawner"
            v-model="spawnerId"
            :options="claudeSpawnerOptions"
            placeholder="No claude spawner"
            aria-label="Spawner"
            class="w-full"
          />
        </div>
        <AppInput v-model="url" label="Session URL" placeholder="https://claude.ai/code/session_…" data-testid="import-url" />
        <AppInput v-model="title" label="Title (optional)" data-testid="import-title" />
      </div>
      <div class="flex items-center gap-3">
        <AppButton variant="secondary" size="sm" :disabled="importing || !spawnerId || !url.trim()" type="submit" data-testid="import-submit">
          {{ importing ? 'Importing…' : 'Import session' }}
        </AppButton>
        <p v-if="error" role="alert" class="text-danger-text text-sm">
          {{ error }}
        </p>
      </div>
    </form>
  </AppCard>
</template>
