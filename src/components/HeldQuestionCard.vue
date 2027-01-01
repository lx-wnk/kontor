<script setup lang="ts">
import type { HeldQuestion } from '../sdk.generated'
import type { HeldQuestionOutcome } from '../utils/answerQuestion'
import { computed, ref, watch } from 'vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'
import { nextRadioGroupName } from '../utils/radioGroup'
import AppButton from './ui/AppButton.vue'

const props = defineProps<{
  question: HeldQuestion
  disabled?: boolean
}>()

const emit = defineEmits<{
  answer: [outcome: HeldQuestionOutcome]
}>()

// One radio group per question, unique across the document (see nextRadioGroupName).
const groupName = nextRadioGroupName('held-question')

const picks = ref<string[][]>([])
const custom = ref<string[]>([])

// Reset only when a different call is held: the card is re-fed from the SSE
// payload every scan tick, and the id is stable for the life of the call.
watch(() => props.question.id, () => {
  picks.value = props.question.questions.map(() => [])
  custom.value = props.question.questions.map(() => '')
}, { immediate: true })

function toggle(qi: number, label: string, multi: boolean) {
  const cur = picks.value[qi] ?? []
  picks.value[qi] = multi
    ? (cur.includes(label) ? cur.filter(l => l !== label) : [...cur, label])
    : [label]
}

const answered = computed(() =>
  props.question.questions.some((_, i) => (picks.value[i]?.length ?? 0) > 0 || (custom.value[i] ?? '').trim() !== ''),
)

function send() {
  emit('answer', {
    action: 'answer',
    answers: props.question.questions.map((_, i) => ({
      picks: picks.value[i] ?? [],
      custom: (custom.value[i] ?? '').trim(),
    })),
  })
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="held-question">
    <fieldset
      v-for="(q, qi) in question.questions"
      :key="qi"
      class="border-none m-0 p-0 flex flex-col gap-1.5"
    >
      <legend class="flex items-baseline gap-2 mb-0.5">
        <span v-if="q.header" class="font-mono text-[0.625rem] uppercase text-fg-faint">{{ q.header }}</span>
        <span class="text-[0.75rem] font-semibold text-fg leading-snug"><MarkdownText :text="q.question" /></span>
      </legend>
      <label
        v-for="o in q.options"
        :key="o.index"
        class="flex items-start gap-2 cursor-pointer"
      >
        <input
          :type="q.multiSelect ? 'checkbox' : 'radio'"
          :name="q.multiSelect ? undefined : `${groupName}-${qi}`"
          :checked="picks[qi]?.includes(o.label)"
          class="mt-0.5 accent-accent shrink-0"
          :data-testid="`held-option-${qi}-${o.index}`"
          @change="toggle(qi, o.label, q.multiSelect)"
        >
        <span class="flex flex-col">
          <span class="text-[0.75rem] font-medium text-fg leading-snug">{{ o.label }}</span>
          <span v-if="o.description" class="text-[0.6875rem] text-fg-faint leading-snug"><MarkdownText :text="o.description" /></span>
        </span>
      </label>
      <input
        v-model="custom[qi]"
        type="text"
        :aria-label="`Other answer to: ${q.question}`"
        :placeholder="q.multiSelect ? 'Other (added to your picks)' : 'Other, or a note on your pick'"
        :data-testid="`held-custom-${qi}`"
        class="text-[0.75rem] rounded border border-line bg-raised px-2 py-1 text-fg"
      >
    </fieldset>

    <p v-if="question.source === 'hook'" class="text-[0.6875rem] text-fg-faint">
      You can also answer it in the session's terminal.
    </p>

    <div class="flex items-center gap-2 flex-wrap">
      <AppButton
        variant="primary"
        size="sm"
        data-testid="held-send"
        :disabled="!answered || disabled"
        @click="send"
      >
        Send answer
      </AppButton>
      <AppButton
        variant="secondary"
        size="sm"
        data-testid="held-skip"
        :disabled="disabled"
        @click="emit('answer', { action: 'skip' })"
      >
        Skip
      </AppButton>
    </div>
  </div>
</template>
