<script setup lang="ts">
import type { Agent } from '../types'
import type { AnswerIntent } from '../utils/answerKeys'
import type { HeldQuestionOutcome } from '../utils/answerQuestion'
import { ref } from 'vue'
import { toast } from '../composables/useToast'
import { QuestionGoneError, sendHeldQuestionAnswer, sendQuestionAnswer } from '../utils/answerQuestion'
import ConfirmCard from './ConfirmCard.vue'
import HeldQuestionCard from './HeldQuestionCard.vue'
import QuestionCard from './QuestionCard.vue'

// The question an agent waits with, where `answerableQuestion` says it can be answered here.
const props = defineProps<{ agent: Agent }>()

const answering = ref(false)

async function send(request: () => Promise<void>) {
  answering.value = true
  try {
    await request()
  }
  catch (err) {
    if (err instanceof QuestionGoneError)
      toast.info('Too late — that question was already answered or withdrawn')
    else
      toast.error(`Couldn't send answer: ${err instanceof Error ? err.message : String(err)}`)
  }
  finally {
    answering.value = false
  }
}

const answer = (intent: AnswerIntent) => send(() => sendQuestionAnswer(props.agent.pid, intent))

function answerHeld(outcome: HeldQuestionOutcome) {
  const id = props.agent.heldQuestion?.id
  if (id)
    void send(() => sendHeldQuestionAnswer(id, outcome))
}
</script>

<template>
  <div :class="answering ? 'opacity-60 pointer-events-none' : ''">
    <!-- Held open by the session itself (ACP or hook) -->
    <HeldQuestionCard v-if="agent.heldQuestion" :question="agent.heldQuestion" @answer="answerHeld" />
    <!-- Read off the session's terminal -->
    <QuestionCard v-else-if="agent.pendingQuestion" :detected-question="agent.pendingQuestion" @answer="answer" />
    <!-- The review/submit screen closing out a multi-question flow -->
    <ConfirmCard v-else-if="agent.pendingConfirm" :detected-confirm="agent.pendingConfirm" @answer="answer" />
  </div>
</template>
