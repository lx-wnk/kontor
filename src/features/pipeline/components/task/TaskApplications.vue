<script setup lang="ts">
import { ref, watch } from 'vue'
import ApplicationPicker from '@/components/ApplicationPicker.vue'
import PairingHint from '@/components/PairingHint.vue'
import { usePairing } from '@/composables/usePairing'
import { toast } from '@/composables/useToast'
import { useInjectedTask } from '@/features/pipeline/composables/taskModalContext'
import { setTaskApplications } from '@/features/pipeline/composables/useTasks'
import { errorMessage } from '@/utils/errorMessage'

const task = useInjectedTask()
const { paired } = usePairing()

const saving = ref(false)
const selected = ref<string[]>([])
const stored = () => [...(task.value?.applications ?? [])]
watch(() => task.value?.applications, () => {
  if (!saving.value)
    selected.value = stored()
}, { immediate: true })

async function save(ids: string[]): Promise<void> {
  if (!task.value || saving.value)
    return
  selected.value = ids
  saving.value = true
  try {
    await setTaskApplications(task.value.id, ids)
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to change the applications'))
  }
  finally {
    saving.value = false
    selected.value = stored()
  }
}
</script>

<template>
  <!-- The line is on a wrapper because a fieldset draws its legend onto its own border. -->
  <div class="border-line has-[fieldset]:border-t has-[fieldset]:pt-3">
    <ApplicationPicker
      :model-value="selected"
      :disabled="!paired || saving"
      hint="MCP servers this task may use, such as a mailbox. A change applies from the next stage that starts."
      @update:model-value="save"
    >
      <PairingHint v-if="paired === false" neutral instead="Only a paired browser can change this." />
    </ApplicationPicker>
  </div>
</template>
