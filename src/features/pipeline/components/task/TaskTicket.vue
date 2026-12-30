<script setup lang="ts">
import type { JiraChoice } from '@/composables/useTrackerImport'
import { computed, ref, watch } from 'vue'
import JiraChoices from '@/components/JiraChoices.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppInput from '@/components/ui/AppInput.vue'
import { toast } from '@/composables/useToast'
import { JiraChoiceError, linkTicket } from '@/composables/useTrackerImport'
import { useInjectedTask } from '@/features/pipeline/composables/taskModalContext'
import { refreshTask } from '@/features/pipeline/composables/useTasks'
import { errorMessage } from '@/utils/errorMessage'

const task = useInjectedTask()
const reference = ref('')
const saving = ref(false)
const choices = ref<JiraChoice[]>([])
watch(reference, () => {
  choices.value = []
})

const reported = computed(() => {
  const r = task.value?.ticket?.report
  if (r?.closed)
    return 'Kontor reported the merge and finished the ticket.'
  if (r?.waiting)
    return 'Kontor reported the merge. It finishes the ticket once no other task for it is open.'
  if (r?.merged)
    return 'Kontor reported the merge.'
  if (r?.pullRequest)
    return 'Kontor reported the pull request.'
  return r?.started ? 'Kontor set the ticket in progress.' : ''
})

async function link(ticket: string, connectionId?: string): Promise<void> {
  const id = task.value?.id
  if (!id || saving.value)
    return
  saving.value = true
  choices.value = []
  try {
    await linkTicket(id, ticket, connectionId)
    reference.value = ''
    await refreshTask(id)
  }
  catch (e) {
    if (e instanceof JiraChoiceError)
      choices.value = e.choices
    else
      toast.error(errorMessage(e, 'Failed to change the ticket'))
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <section v-if="task" class="border-t border-line pt-3 flex flex-col gap-1.5" data-testid="task-ticket">
    <label class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute font-semibold" :for="`task-ticket-${task.id}`">
      Ticket
    </label>
    <div v-if="task.ticket" class="flex items-center gap-3 text-xs">
      <a :href="task.ticket.url" target="_blank" rel="noopener noreferrer" class="font-mono text-info-text underline break-all" data-testid="task-ticket-link">{{ task.ticket.key }}</a>
      <AppButton size="sm" :disabled="saving" data-testid="task-ticket-unlink" @click="link('')">
        Unlink
      </AppButton>
    </div>
    <p v-if="task.ticket && reported" class="k-field__hint" data-testid="task-ticket-reported">
      {{ reported }}
    </p>
    <p v-if="task.ticket?.report?.error" class="k-field__error" data-testid="task-ticket-error">
      The ticket is not up to date. {{ task.ticket.report.error }} Kontor tries again within the hour.
    </p>
    <form v-if="!task.ticket" class="flex gap-2 items-stretch" @submit.prevent="link(reference.trim())">
      <AppInput
        :id="`task-ticket-${task.id}`"
        v-model="reference"
        class="flex-1"
        placeholder="KEY-123 · owner/repo#1 · link to the ticket"
        data-testid="task-ticket-input"
      />
      <AppButton type="submit" variant="secondary" :disabled="!reference.trim() || saving" :aria-busy="saving" data-testid="task-ticket-save">
        Link
      </AppButton>
    </form>
    <JiraChoices :choices="choices" @choose="id => link(reference.trim(), id)" />
  </section>
</template>
