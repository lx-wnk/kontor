<script setup lang="ts">
import type { NextKind, NextThing } from '../composables/useNextThing'
import type { LaterChoice } from '../laterChoices'
import type { PermissionDecision } from '@/features/pipeline'
import type { AnswerIntent } from '@/utils/answerKeys'
import type { HeldQuestionOutcome } from '@/utils/answerQuestion'
import { computed, defineAsyncComponent, onUnmounted, ref, watch } from 'vue'
import ConfirmCard from '@/components/ConfirmCard.vue'
import HeldPermission from '@/components/HeldPermission.vue'
import HeldQuestionCard from '@/components/HeldQuestionCard.vue'
import PairingHint from '@/components/PairingHint.vue'
import QuestionCard from '@/components/QuestionCard.vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'
import { usePairing } from '@/composables/usePairing'
import { mailboxOf } from '@/composables/usePendingMails'
import { runAction } from '@/composables/useRunAction'
import { toast } from '@/composables/useToast'
import { AgentTerminalModal, useAgents, useCapabilityDecisions } from '@/features/agents'
import { resolvePermissionRequest } from '@/features/pipeline'
import { QuestionGoneError, sendHeldQuestionAnswer, sendQuestionAnswer } from '@/utils/answerQuestion'
import { capabilityValueLabel, elidedTitle, HIDDEN_CHARACTERS } from '@/utils/capabilityDecision'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate } from '@/utils/format'
import { OPEN_LABELS } from '@/utils/openTarget'
import { laterChoices } from '../laterChoices'

// row: one compact line with inline actions, for the Zentrale card and the dock.
const props = defineProps<{ next: NextThing | null, position?: number, variant?: 'full' | 'row' }>()

const emit = defineEmits<{ resolved: [], open: [taskId: string], putAway: [until?: string] }>()

// Mails are rare, and reading their HTML needs a sanitizer the first page does without.
const MailApproval = defineAsyncComponent(() => import('@/components/MailApproval.vue'))

const busy = ref<PermissionDecision | null>(null)
const answering = ref(false)
const acting = ref(false)
const capabilityBusy = ref<'allow' | 'deny' | null>(null)
// Pinned on click, so the terminal outlives a change of the item shown above it.
const terminal = ref<{ pid: number, title: string } | null>(null)
const problem = ref('')
const choosingLater = ref<LaterChoice[] | null>(null)
const answerOpen = ref(false)
const { resolve: resolveCapability } = useCapabilityDecisions()
const { paired } = usePairing()
const { agents, selectAgent } = useAgents({ autoStart: false })

function openAgent() {
  const a = agents.value.find(x => x.sessionId === props.next?.sessionId)
  if (a)
    selectAgent(a)
}

// Guards the decision buttons for a short window after the shown item
// changes, so a click already in flight for the previous item (e.g. a
// double-click or a repeated Enter) cannot land on the new one.
const DECISION_GUARD_MS = 500
const guarding = ref(true)
let guardTimer: ReturnType<typeof setTimeout> | null = null

watch([() => props.next?.key, () => props.position], () => {
  guarding.value = true
  answerOpen.value = false
  choosingLater.value = null
  if (guardTimer)
    clearTimeout(guardTimer)
  guardTimer = setTimeout(() => {
    guarding.value = false
  }, DECISION_GUARD_MS)
}, { immediate: true })

onUnmounted(() => {
  if (guardTimer)
    clearTimeout(guardTimer)
})

// The four decisions the needs-you band already offers. The centre must not
// invent a fifth, or a decision made here would mean something else there.
const DECISIONS: Array<{ value: PermissionDecision, label: string, primary?: boolean }> = [
  { value: 'allow_once', label: 'Allow once', primary: true },
  { value: 'allow_routine', label: 'Allow for this routine' },
  { value: 'deny_once', label: 'Deny once' },
]

const ACTION_LABELS = { resume: 'Resume', retry: 'Retry' }

const openLabel = computed(() => OPEN_LABELS[props.next?.opens ?? 'task'])
// The task goes on with an answer there, so that is the step to take, not resuming it blind.
const answersThere = computed(() => props.next?.opens === 'chat' || props.next?.opens === 'session')
const isTask = computed(() => props.next?.kind === 'task_waiting' || props.next?.kind === 'task_failed')
const putAwayWord = computed(() => props.next?.kind === 'finished' ? 'Put away' : 'Ignore')
const putAwayLabel = computed(() => props.next?.mail
  ? 'Ignore: the mail stays unsent and waits in its task until it expires'
  : `${putAwayWord.value} until ${isTask.value ? 'the task stops again' : 'the agent posts something new'}`)
const canWait = computed(() => props.next?.kind !== 'finished')

const KIND_LABEL: Record<NextKind, string> = { permission: 'Permission', blocked: 'Permission', question: 'Question', dialog: 'Dialog', capability: 'Permission', mail: 'Mail', task_waiting: 'Task waits', plan: 'Plan', task_failed: 'Task failed', failed: 'Session failed', finished: 'Finished' }
const KIND_TONE: Record<NextKind, 'warning' | 'info' | 'danger' | 'plain'> = { permission: 'warning', blocked: 'warning', question: 'info', dialog: 'info', capability: 'warning', mail: 'info', task_waiting: 'plain', plan: 'plain', task_failed: 'danger', failed: 'danger', finished: 'plain' }
/** Where it comes from: the mailbox, the project, and the stage it stopped in. */
const origins = computed(() => {
  const n = props.next
  return n ? [n.mail && mailboxOf(n.mail), n.projectName, n.stage].filter(Boolean) : []
})
const context = computed(() => props.next?.kind === 'capability' ? props.next.decision?.context : props.next?.taskTitle === props.next?.title ? '' : props.next?.taskTitle)

function chooseLater() {
  if (!guarding.value)
    choosingLater.value = laterChoices(new Date(), props.next?.kind === 'mail')
}

function later(choice: LaterChoice) {
  choosingLater.value = null
  emit('putAway', choice.at.toISOString())
  toast.info(`You see it again: ${choice.label.toLowerCase()}`)
}

function putAway() {
  if (guarding.value)
    return
  emit('putAway')
}

async function decide(decision: PermissionDecision) {
  const n = props.next
  if (!n?.request || busy.value || guarding.value)
    return
  busy.value = decision
  problem.value = ''
  try {
    await resolvePermissionRequest(n.taskId, n.request.id, decision)
    emit('resolved')
  }
  catch (e) {
    problem.value = errorMessage(e, 'Could not record that decision')
    toast.error(problem.value)
  }
  finally {
    busy.value = null
  }
}

async function runTaskAction() {
  const n = props.next
  if (!n?.action || acting.value || guarding.value)
    return
  acting.value = true
  problem.value = ''
  try {
    await runAction(n.taskId, n.action)
    emit('resolved')
  }
  catch (e) {
    problem.value = errorMessage(e, `Could not ${n.action} that task`)
    toast.error(problem.value)
  }
  finally {
    acting.value = false
  }
}

// Mirrors AgentTriageBand's handleCapabilityDecision: same three outcomes, read the same way.
async function decideCapability(choice: 'allow' | 'deny') {
  const n = props.next
  if (!n?.decision || capabilityBusy.value || guarding.value)
    return
  capabilityBusy.value = choice
  problem.value = ''
  try {
    const result = await resolveCapability(n.decision.id, choice)
    if (result.outcome === 'error') {
      problem.value = result.message
      toast.error(problem.value)
      return
    }
    if (result.outcome === 'already-resolved')
      toast.info('Too late — that ask already expired or was answered elsewhere')
    emit('resolved')
  }
  finally {
    capabilityBusy.value = null
  }
}

async function answerHeld(outcome: HeldQuestionOutcome) {
  const id = props.next?.heldQuestion?.id
  if (id === undefined || answering.value || guarding.value)
    return
  answering.value = true
  problem.value = ''
  try {
    await sendHeldQuestionAnswer(id, outcome)
  }
  catch (e) {
    if (e instanceof QuestionGoneError) {
      toast.info('Too late — that question was already answered or withdrawn')
      return
    }
    problem.value = errorMessage(e, 'Couldn\'t send that answer')
    toast.error(problem.value)
  }
  finally {
    answering.value = false
  }
}

async function answer(intent: AnswerIntent) {
  const n = props.next
  if (n?.pid === undefined || answering.value || guarding.value)
    return
  answering.value = true
  problem.value = ''
  try {
    await sendQuestionAnswer(n.pid, intent)
  }
  catch (e) {
    problem.value = errorMessage(e, 'Couldn\'t send that answer')
    toast.error(problem.value)
  }
  finally {
    answering.value = false
  }
}
</script>

<template>
  <div v-if="next && variant === 'row'" data-testid="mission-next" :data-kind="next.kind" class="need">
    <div class="need__labels small">
      <span data-testid="mission-kind" class="need__label" :class="`need__label--${KIND_TONE[next.kind]}`">{{ KIND_LABEL[next.kind] }}</span>
      <span v-for="origin in origins" :key="origin" data-testid="mission-origin" class="need__label truncate">{{ origin }}</span>
      <span v-if="next.priority && next.priority !== 'medium'" data-testid="mission-priority" class="need__label" :class="next.priority === 'high' && 'need__label--danger'">{{ next.priority === 'high' ? 'High' : 'Low' }} priority</span>
    </div>
    <div class="min-w-0">
      <div data-testid="mission-row-title" class="body-strong need__title">
        <template v-if="next.kind === 'permission'">
          Let this agent run <code class="mono-small need__code">{{ next.title }}</code>?
        </template>
        <template v-else-if="next.held">
          Let this agent use <code class="mono-small need__code">{{ next.held.tool }}</code>?
        </template>
        <template v-else-if="next.kind === 'capability' && next.decision">
          <code class="mono-small need__code">{{ next.decision.capability }}({{ capabilityValueLabel(next.decision) }}{{ next.decision.valueElided ? '…' : '' }})</code>
        </template>
        <MarkdownText v-else-if="next.agentText" :text="next.agentText" preview />
        <template v-else>
          {{ next.title }}
        </template>
      </div>
      <div v-if="next.mail?.content.from" data-testid="mission-mail-from" class="small text-fg-soft truncate" :title="next.mail.content.from">
        From {{ next.mail.content.from }}
      </div>
      <div data-testid="mission-context" class="small text-fg-soft truncate">
        <template v-if="context">
          {{ context }} ·
        </template>{{ formatRelativeThenDate(next.since) }}
      </div>
      <p v-if="next.detail" data-testid="mission-detail" class="small need__detail" :class="next.kind === 'task_failed' ? 'text-danger-text' : 'text-fg-soft'" :title="next.detail">
        {{ next.detail }}
      </p>
      <p v-if="next.request?.outsideSafeList" class="small text-warning-text">
        Outside the server's safe list: allowing it is a deliberate override.
      </p>
      <p v-if="next.decision?.hidden" data-testid="mission-capability-hidden" class="small text-warning-text">
        {{ HIDDEN_CHARACTERS }}
      </p>
      <p v-if="next.kind === 'capability' && next.decision?.reason" data-testid="mission-capability-reason" class="small text-fg-soft">
        {{ next.decision.reason }}
      </p>
    </div>
    <div v-if="choosingLater" class="need__act" role="group" aria-label="Remind me">
      <span class="small text-fg-soft mr-auto">Remind me</span>
      <button v-for="c in choosingLater" :key="c.label" type="button" data-testid="needs-you-later-choice" class="k-btn k-btn--secondary k-btn--sm" @click="later(c)">
        {{ c.label }}
      </button>
      <button type="button" class="k-btn k-btn--ghost k-btn--sm" @click="choosingLater = null">
        Back
      </button>
    </div>
    <div v-else class="need__act">
      <div class="need__aside">
        <button v-if="canWait" type="button" data-testid="needs-you-later" class="k-btn k-btn--ghost k-btn--sm" :disabled="guarding" @click="chooseLater">
          Later
        </button>
        <button type="button" data-testid="needs-you-put-away" :aria-label="putAwayLabel" :title="putAwayLabel" class="k-btn k-btn--ghost k-btn--sm" :disabled="guarding" @click="putAway">
          {{ putAwayWord }}
        </button>
      </div>
      <template v-if="next.kind === 'permission'">
        <button type="button" data-testid="mission-open" class="k-btn k-btn--ghost k-btn--sm" @click="emit('open', next.taskId)">
          {{ openLabel }}
        </button>
        <button type="button" data-testid="mission-decide-deny_once" class="k-btn k-btn--ghost k-btn--sm" :disabled="busy !== null || guarding" @click="decide('deny_once')">
          {{ busy === 'deny_once' ? 'Working…' : 'Deny' }}
        </button>
        <button type="button" data-testid="mission-decide-allow_routine" class="k-btn k-btn--ghost k-btn--sm" :disabled="busy !== null || guarding" @click="decide('allow_routine')">
          {{ busy === 'allow_routine' ? 'Working…' : 'Allow for this routine' }}
        </button>
        <button type="button" data-testid="mission-decide-allow_once" class="k-btn k-btn--secondary k-btn--sm" :disabled="busy !== null || guarding" @click="decide('allow_once')">
          {{ busy === 'allow_once' ? 'Working…' : 'Allow' }}
        </button>
      </template>
      <template v-else-if="next.kind === 'capability' && paired === false" />
      <template v-else-if="next.kind === 'capability'">
        <button type="button" data-testid="mission-capability-deny" class="k-btn k-btn--ghost k-btn--sm" :disabled="capabilityBusy !== null || guarding" @click="decideCapability('deny')">
          {{ capabilityBusy === 'deny' ? 'Working…' : 'Deny' }}
        </button>
        <button type="button" data-testid="mission-capability-allow" class="k-btn k-btn--secondary k-btn--sm" :disabled="capabilityBusy !== null || guarding" @click="decideCapability('allow')">
          {{ capabilityBusy === 'allow' ? 'Working…' : 'Allow' }}
        </button>
      </template>
      <button v-else-if="next.kind === 'question'" type="button" data-testid="mission-answer" class="k-btn k-btn--secondary k-btn--sm" :aria-expanded="answerOpen" @click="answerOpen = !answerOpen">
        Answer
      </button>
      <template v-else-if="next.kind === 'mail'">
        <button type="button" data-testid="mission-open" class="k-btn k-btn--ghost k-btn--sm" @click="emit('open', next.taskId)">
          {{ openLabel }}
        </button>
        <button type="button" data-testid="mission-mail-read" class="k-btn k-btn--secondary k-btn--sm" :aria-expanded="answerOpen" @click="answerOpen = !answerOpen">
          Read mail
        </button>
      </template>
      <template v-else-if="next.kind === 'dialog'">
        <button v-if="next.terminalAttachable" type="button" data-testid="mission-dialog-terminal" class="k-btn k-btn--secondary k-btn--sm" @click="next.pid !== undefined && (terminal = { pid: next.pid, title: next.projectName })">
          Open terminal
        </button>
        <span v-else data-testid="mission-dialog-tmux" class="small text-fg-soft">Answer it in its terminal</span>
      </template>
      <button v-else-if="next.kind === 'finished' && next.taskId && !next.sessionId" type="button" data-testid="mission-open" class="k-btn k-btn--secondary k-btn--sm" @click="emit('open', next.taskId)">
        Open task
      </button>
      <button v-else-if="next.kind === 'blocked' || next.kind === 'failed' || next.kind === 'finished'" type="button" data-testid="mission-open-agent" class="k-btn k-btn--secondary k-btn--sm" @click="openAgent">
        Open session
      </button>
      <template v-else-if="isTask">
        <button type="button" data-testid="mission-open" class="k-btn k-btn--sm" :class="answersThere ? 'k-btn--secondary order-last' : 'k-btn--ghost'" @click="emit('open', next.taskId)">
          {{ openLabel }}
        </button>
        <button v-if="next.action" type="button" data-testid="mission-task-action" class="k-btn k-btn--sm" :class="answersThere ? 'k-btn--ghost' : 'k-btn--secondary'" :disabled="acting || guarding" @click="runTaskAction">
          {{ acting ? 'Working…' : ACTION_LABELS[next.action] }}
        </button>
      </template>
      <button v-else type="button" data-testid="mission-open" class="k-btn k-btn--secondary k-btn--sm" @click="emit('open', next.taskId)">
        Review plan
      </button>
    </div>
    <HeldPermission v-if="next.held" class="need__answer" :request="next.held" :project="next.projectName" />
    <PairingHint v-else-if="next.kind === 'capability' && paired === false" class="need__answer" instead="This browser may not decide this." />
    <MailApproval v-if="next.mail && answerOpen" class="need__answer" :mail="next.mail" />
    <div v-if="next.kind === 'question' && answerOpen" data-testid="mission-question" class="need__answer" :class="(answering || guarding) ? 'opacity-60 pointer-events-none' : ''">
      <HeldQuestionCard v-if="next.heldQuestion" :question="next.heldQuestion" :disabled="guarding" @answer="answerHeld" />
      <QuestionCard v-else-if="next.question" :detected-question="next.question" :disabled="guarding" @answer="answer" />
      <ConfirmCard v-else-if="next.confirm" :detected-confirm="next.confirm" :disabled="guarding" @answer="answer" />
    </div>
    <p v-if="problem" data-testid="mission-problem" role="alert" class="need__answer small text-danger-text">
      {{ problem }}
    </p>
  </div>

  <div v-else-if="next" data-testid="mission-next" class="flex flex-col gap-4">
    <p data-testid="mission-why" class="text-[0.8125rem] text-fg-mute">
      {{ next.why }}
    </p>

    <div :key="next.key" class="rounded-2xl border border-line-strong bg-card p-7 flex flex-col gap-4">
      <div class="flex items-center gap-2.5">
        <span class="font-mono text-[0.625rem] uppercase rounded px-1.5 py-0.5 border border-warning-line text-warning-text">
          {{ next.kind.replace('_', ' ') }}
        </span>
        <span data-testid="mission-context" class="text-[0.78125rem] text-fg-mute">
          <template v-if="next.kind === 'capability'">{{ next.decision?.context ?? '' }}<span
            v-if="next.decision?.contextElided"
            data-testid="mission-capability-context-elided"
            :title="elidedTitle(next.decision.contextElided)"
          >…<span class="sr-only"> ({{ elidedTitle(next.decision.contextElided) }})</span></span></template>
          <template v-else>{{ [next.projectName || next.taskTitle, next.stage].filter(Boolean).join(' · ') }}</template>
        </span>
      </div>

      <h3 v-if="next.kind !== 'question'" class="text-[1.4375rem] font-medium leading-snug text-fg" :class="next.kind === 'finished' ? 'truncate' : ''">
        <template v-if="next.kind === 'permission'">
          Let this agent run <span class="font-mono text-[1.25rem] text-accent">{{ next.title }}</span>?
        </template>
        <template v-else-if="next.held">
          Let this agent use <span class="font-mono text-[1.25rem] text-accent">{{ next.held.tool }}</span>?
        </template>
        <template v-else-if="next.kind === 'capability' && next.decision">
          <span class="font-mono text-[1.25rem] text-accent">{{ next.decision.capability }}({{ capabilityValueLabel(next.decision) }}<span
            v-if="next.decision.valueElided"
            data-testid="mission-capability-value-elided"
            :title="elidedTitle(next.decision.valueElided)"
          >…<span class="sr-only"> ({{ elidedTitle(next.decision.valueElided) }})</span></span>)</span>
        </template>
        <MarkdownText v-else-if="next.agentText" :text="next.agentText" preview />
        <template v-else>
          {{ next.title }}
        </template>
      </h3>
      <p v-if="next.mail?.content.from" data-testid="mission-mail-from" class="text-[0.8125rem] text-fg-mute break-words">
        From {{ next.mail.content.from }}
      </p>

      <p v-if="next.detail" data-testid="mission-detail" class="text-[0.8125rem] leading-relaxed break-words" :class="next.kind === 'task_failed' ? 'text-danger-text' : 'text-fg-mute'">
        {{ next.detail }}
      </p>

      <p v-if="next.request?.outsideSafeList" class="text-[0.8125rem] text-warning-text leading-relaxed">
        This command is outside the server's safe list — allowing it is a deliberate override, not a formality.
      </p>

      <p v-if="next.decision?.hidden" data-testid="mission-capability-hidden" class="text-[0.8125rem] text-warning-text">
        {{ HIDDEN_CHARACTERS }}
      </p>

      <p v-if="next.kind === 'capability' && next.decision?.reason" data-testid="mission-capability-reason" class="text-[0.8125rem] text-fg-mute leading-relaxed">
        {{ next.decision.reason }}
      </p>

      <p v-if="problem" data-testid="mission-problem" role="alert" class="text-[0.8125rem] text-warning-text">
        {{ problem }}
      </p>

      <div v-if="next.kind === 'question'" data-testid="mission-question" :class="(answering || guarding) ? 'opacity-60 pointer-events-none' : ''">
        <HeldQuestionCard v-if="next.heldQuestion" :question="next.heldQuestion" :disabled="guarding" @answer="answerHeld" />
        <QuestionCard v-else-if="next.question" :detected-question="next.question" :disabled="guarding" @answer="answer" />
        <ConfirmCard v-else-if="next.confirm" :detected-confirm="next.confirm" :disabled="guarding" @answer="answer" />
      </div>

      <div v-else-if="next.kind === 'permission'" class="flex flex-wrap gap-2 pt-1">
        <button
          v-for="d in DECISIONS"
          :key="d.value"
          type="button"
          :data-testid="`mission-decide-${d.value}`"
          :disabled="busy !== null || guarding"
          class="h-9 rounded-lg px-4 text-[0.84375rem] disabled:opacity-60"
          :class="d.primary ? 'bg-accent text-accent-contrast font-semibold' : 'border border-line-strong text-fg-soft'"
          @click="decide(d.value)"
        >
          {{ busy === d.value ? 'Working…' : d.label }}
        </button>
        <span class="flex-grow" />
        <button
          type="button"
          data-testid="mission-open"
          class="h-9 rounded-lg border border-line-strong px-3 text-[0.84375rem] text-fg-mute"
          @click="emit('open', next.taskId)"
        >
          {{ openLabel }}
        </button>
      </div>
      <template v-else-if="next.held">
        <HeldPermission :request="next.held" :project="next.projectName" />
        <button
          type="button"
          data-testid="mission-open-agent"
          class="h-9 self-start rounded-lg border border-line-strong px-4 text-[0.84375rem] text-fg-soft"
          @click="openAgent"
        >
          Open session
        </button>
      </template>
      <template v-else-if="next.mail">
        <div class="flex flex-wrap gap-2 pt-1">
          <button
            type="button"
            data-testid="mission-mail-read"
            class="h-9 rounded-lg bg-accent px-4 text-[0.84375rem] font-semibold text-accent-contrast"
            :aria-expanded="answerOpen"
            @click="answerOpen = !answerOpen"
          >
            Read mail
          </button>
          <button
            type="button"
            data-testid="mission-open"
            class="h-9 rounded-lg border border-line-strong px-4 text-[0.84375rem] text-fg-soft"
            @click="emit('open', next.taskId)"
          >
            {{ openLabel }}
          </button>
        </div>
        <MailApproval v-if="answerOpen" :mail="next.mail" />
      </template>
      <PairingHint v-else-if="next.kind === 'capability' && paired === false" instead="This browser may not decide this." />
      <div v-else-if="next.kind === 'capability'" class="flex flex-wrap gap-2 pt-1">
        <button
          type="button"
          data-testid="mission-capability-allow"
          :disabled="capabilityBusy !== null || guarding"
          class="h-9 rounded-lg bg-accent px-4 text-[0.84375rem] font-semibold text-accent-contrast disabled:opacity-60"
          @click="decideCapability('allow')"
        >
          {{ capabilityBusy === 'allow' ? 'Working…' : 'Allow' }}
        </button>
        <button
          type="button"
          data-testid="mission-capability-deny"
          :disabled="capabilityBusy !== null || guarding"
          class="h-9 rounded-lg border border-line-strong px-4 text-[0.84375rem] text-fg-soft disabled:opacity-60"
          @click="decideCapability('deny')"
        >
          {{ capabilityBusy === 'deny' ? 'Working…' : 'Deny' }}
        </button>
      </div>
      <div v-else-if="next.kind === 'dialog'" class="flex flex-wrap items-center gap-2 pt-1">
        <button
          v-if="next.terminalAttachable"
          type="button"
          data-testid="mission-dialog-terminal"
          class="h-9 rounded-lg bg-accent px-4 text-[0.84375rem] font-semibold text-accent-contrast"
          @click="next.pid !== undefined && (terminal = { pid: next.pid, title: next.projectName })"
        >
          Open terminal
        </button>
        <p v-else data-testid="mission-dialog-tmux" class="text-[0.8125rem] text-fg-mute">
          Kontor cannot open this session's terminal. Answer the dialog there.
        </p>
      </div>
      <div v-else-if="next.kind === 'blocked' || next.kind === 'failed' || next.kind === 'finished'" class="flex gap-2 pt-1">
        <button
          type="button"
          data-testid="mission-open-agent"
          class="h-9 rounded-lg bg-accent px-4 text-[0.84375rem] font-semibold text-accent-contrast"
          @click="openAgent"
        >
          Open session
        </button>
      </div>
      <div v-else-if="isTask" class="flex flex-wrap gap-2 pt-1">
        <button
          v-if="next.action"
          type="button"
          data-testid="mission-task-action"
          :disabled="acting || guarding"
          class="h-9 rounded-lg px-4 text-[0.84375rem] disabled:opacity-60"
          :class="answersThere ? 'order-last border border-line-strong text-fg-soft' : 'bg-accent font-semibold text-accent-contrast'"
          @click="runTaskAction"
        >
          {{ acting ? 'Working…' : ACTION_LABELS[next.action] }}
        </button>
        <button
          type="button"
          data-testid="mission-open"
          class="h-9 rounded-lg px-4 text-[0.84375rem]"
          :class="answersThere ? 'bg-accent font-semibold text-accent-contrast' : 'border border-line-strong text-fg-soft'"
          @click="emit('open', next.taskId)"
        >
          {{ openLabel }}
        </button>
      </div>
      <div v-else class="flex gap-2 pt-1">
        <button
          type="button"
          data-testid="mission-open"
          class="h-9 rounded-lg bg-accent px-4 text-[0.84375rem] font-semibold text-accent-contrast"
          @click="emit('open', next.taskId)"
        >
          Open
        </button>
      </div>
      <div v-if="choosingLater" class="flex flex-wrap items-center justify-end gap-2" role="group" aria-label="Remind me">
        <button v-for="c in choosingLater" :key="c.label" type="button" data-testid="needs-you-later-choice" class="rounded border border-line-strong px-2 py-1 text-[0.75rem] text-fg-mute disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent" @click="later(c)">
          {{ c.label }}
        </button>
        <button type="button" class="rounded border border-line-strong px-2 py-1 text-[0.75rem] text-fg-mute disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent" @click="choosingLater = null">
          Back
        </button>
      </div>
      <div v-else class="flex justify-end gap-2">
        <button v-if="canWait" type="button" data-testid="needs-you-later" :disabled="guarding" class="rounded border border-line-strong px-2 py-1 text-[0.75rem] text-fg-mute disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent" @click="chooseLater">
          Later
        </button>
        <button type="button" data-testid="needs-you-put-away" :aria-label="putAwayLabel" :title="putAwayLabel" :disabled="guarding" class="rounded border border-line-strong px-2 py-1 text-[0.75rem] text-fg-mute disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent" @click="putAway">
          {{ putAwayWord }}
        </button>
      </div>
    </div>
  </div>

  <p v-else data-testid="mission-calm" class="flex items-center gap-2 text-[0.78125rem] text-fg-faint">
    <span aria-hidden="true" class="h-1.5 w-1.5 rounded-full bg-success" />
    Nothing needs you — agents interrupt here if they get stuck.
  </p>

  <AgentTerminalModal
    v-if="terminal"
    open
    :pid="terminal.pid"
    :title="terminal.title"
    @close="terminal = null"
  />
</template>

<style scoped>
.need { display: flex; flex-direction: column; gap: var(--space-8); height: 100%; }
.need__labels { display: flex; align-items: center; gap: var(--space-4) var(--space-8); min-width: 0; flex-wrap: wrap; }
.need__label { max-width: 100%; padding: 1px var(--space-8); border-radius: var(--radius-sm); background: var(--surface-2); color: var(--ink-soft); }
.need__label--warning { background: var(--warning-soft); color: var(--warning-text); }
.need__label--info { background: var(--info-soft); color: var(--info-text); }
.need__label--danger { background: var(--danger-soft); color: var(--danger-text); }
.need__title { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; }
.need__detail { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; }
.need__code { padding: 0 var(--space-4); border-radius: var(--radius-sm); background: var(--surface-2); color: var(--ink); }
.need__act { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: var(--space-8); margin-top: auto; }
.need__aside { display: flex; margin-right: auto; }
</style>
