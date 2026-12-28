<script setup lang="ts">
import type { TrackedMessage } from '@/features/agents/composables/deliveryState'
import type { Agent, OutputMessage, SubAgent } from '@/types'
import { computed, nextTick, ref, watch } from 'vue'
import CrossLinkBanner from '@/components/CrossLinkBanner.vue'
import HookEventList from '@/components/HookEventList.vue'
import MachineBadge from '@/components/MachineBadge.vue'
import PromptInput from '@/components/PromptInput.vue'
import TaskList from '@/components/TaskList.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import { usePermissionResolve } from '@/composables/usePermissionResolve'
import { toast } from '@/composables/useToast'
import { useAgentIdentity } from '@/features/agents/composables/useAgentIdentity'
import { formatCost, formatTokens, formatUptime, shortModel, totalTokenCount } from '@/utils/format'
import { agentDisplayStatus } from '@/utils/statusColors'
import { countOf, tasksLabel } from '../chatEntries'
import AgentChatStream from './AgentChatStream.vue'
import AgentTerminalModal from './AgentTerminalModal.vue'
import ChatFold from './ChatFold.vue'
import MetricsPopover from './MetricsPopover.vue'
import SessionAsks from './SessionAsks.vue'
import SubAgentList from './SubAgentList.vue'

const props = defineProps<{
  agent: Agent
  /** Shown instead of the project name. */
  title?: string
  /** Focus the prompt whenever a new session is shown. */
  autofocus?: boolean
  /** The caller shows the header, the facts, the tasks and the controls itself. */
  conversationOnly?: boolean
}>()

const emit = defineEmits<{ navigate: [taskId: string] }>()

const localMessages = ref<OutputMessage[]>([])
const promptInputRef = ref<InstanceType<typeof PromptInput> | null>(null)
const chatStreamRef = ref<InstanceType<typeof AgentChatStream> | null>(null)
const showMetrics = ref(false)
const showTerminal = ref(false)

function onInteractiveCommand() {
  if (props.agent.terminalAttachable)
    showTerminal.value = true
}

// A subagent opened from the conversation takes over the transcript area; the
// pane otherwise belongs to its parent agent. Switching agents drops it, or the
// next session would open on someone else's subagent.
const openSubagent = ref<SubAgent | null>(null)

const { getIdentity } = useAgentIdentity()
const { resolveAgent } = usePermissionResolve()

const totalTokens = computed(() => totalTokenCount(props.agent.tokenUsage))

async function handleApprove() {
  const err = await resolveAgent(props.agent, 'granted')
  if (err)
    toast.error(err)
}

const approveHandler = computed(() =>
  !props.conversationOnly && props.agent.pipelineTaskId && props.agent.pendingPermissions?.length
    ? handleApprove
    : null,
)

const activeTrackedMessages = computed<TrackedMessage[]>(
  () => promptInputRef.value?.trackedMessages ?? [],
)

function onMessageSent(msg: OutputMessage) {
  localMessages.value.push(msg)
  nextTick(() => chatStreamRef.value?.scrollToBottom())
}

watch(() => props.agent.sessionId, (sessionId) => {
  openSubagent.value = null
  localMessages.value = []
  if (props.autofocus && sessionId && !props.agent.machine)
    nextTick(() => promptInputRef.value?.focus())
}, { immediate: true })

defineExpose({
  prefill: (t: string) => promptInputRef.value?.prefill(t),
  changedFiles: computed(() => chatStreamRef.value?.changedFiles ?? []),
})
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div v-if="!conversationOnly" class="bg-raised px-4 py-2.5 flex justify-between items-center flex-shrink-0">
      <div class="flex items-center gap-2.5 min-w-0">
        <AppBadge :variant="agentDisplayStatus(agent)" />
        <span class="mr-1" aria-hidden="true">{{ getIdentity(agent.projectPath).emoji }}</span>
        <span :id="`agent-modal-title-${agent.pid}`" class="font-semibold text-sm text-fg">{{ title ?? agent.projectName }}</span>
        <MachineBadge v-if="agent.machine" :machine="agent.machine" />
        <span class="text-[0.6875rem] font-mono text-fg-mute whitespace-nowrap">{{ shortModel(agent.model ?? null) }} · {{ formatCost(agent.costEstimate, agent.costUnknown) }} · {{ formatTokens(totalTokens) }} tok · {{ formatUptime(agent.uptime) }}</span>
        <!-- The breakdown behind the same affordance the card uses, instead of a
             token table nested two levels deep in a drawer. -->
        <span
          class="relative"
          @mouseenter="showMetrics = true"
          @mouseleave="showMetrics = false"
          @focusin="showMetrics = true"
          @focusout="showMetrics = false"
        >
          <button
            type="button"
            class="inline-flex items-center justify-center min-w-6 min-h-6 text-fg-mute hover:text-fg-soft text-[0.6875rem] leading-none rounded focus-visible:outline-2 focus-visible:outline-ring"
            aria-label="Show token and cost breakdown"
            data-testid="agent-modal-metrics"
            @click="showMetrics = !showMetrics"
          >ⓘ</button>
          <MetricsPopover v-if="showMetrics" :agent="agent" />
        </span>
      </div>
      <div class="flex items-center gap-2 flex-shrink-0">
        <slot name="actions" />
      </div>
    </div>
    <CrossLinkBanner
      v-if="agent.pipelineTaskId"
      label="Part of"
      :target-name="agent.pipelineTaskTitle ?? `Task ${agent.pipelineTaskId.slice(0, 8)}`"
      button-text="Open →"
      @click="emit('navigate', agent.pipelineTaskId)"
    />
    <template v-if="openSubagent">
      <div class="flex items-center gap-2 px-4 py-2 border-b border-line text-xs flex-shrink-0">
        <button
          type="button"
          class="text-accent hover:underline focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent rounded px-1"
          data-testid="subagent-back"
          @click="openSubagent = null"
        >
          ← Back to session
        </button>
        <span class="font-mono text-fg-mute">Subagent {{ openSubagent.id.substring(0, 16) }}</span>
        <AppBadge :variant="openSubagent.status" />
        <span class="text-fg-faint">{{ openSubagent.type }}</span>
        <span data-testid="subagent-metrics" class="ml-auto flex items-center gap-3 text-fg-faint">
          <span>{{ formatTokens(openSubagent.tokensUsed) }} tokens</span>
          <span>{{ formatUptime(openSubagent.durationSeconds) }}</span>
        </span>
      </div>
      <AgentChatStream
        :agent="null"
        :session-id="openSubagent.id"
        data-testid="subagent-transcript"
        class="flex-1 min-h-0 p-4"
      />
      <!-- The header may offer Allow and Deny meanwhile, so what is asked stays in view. -->
      <div class="subagent-asks">
        <SessionAsks :agent="agent" @open-terminal="showTerminal = true" />
      </div>
      <p data-testid="subagent-readonly" class="flex-shrink-0 border-t border-line px-4 py-3 text-[0.6875rem] text-fg-faint">
        A subagent runs inside its parent's process and has no channel of its own. Go back to the session to send anything.
      </p>
    </template>
    <template v-else>
      <AgentChatStream
        ref="chatStreamRef"
        :agent="agent"
        :local-messages="localMessages"
        :tracked-messages="activeTrackedMessages"
        class="flex-1 min-h-0 p-4"
      >
        <template #subagents>
          <SubAgentList :subagents="agent.subagents" @open="openSubagent = $event" />
        </template>
        <template v-if="!conversationOnly">
          <ChatFold v-if="agent.tasks.length > 0" :label="tasksLabel(agent.tasks)" data-testid="agent-tasks">
            <TaskList :tasks="agent.tasks" />
          </ChatFold>
          <ChatFold v-if="agent.recentHookEvents?.length" :label="countOf(agent.recentHookEvents.length, 'hook event')" data-testid="agent-hook-events">
            <HookEventList :events="agent.recentHookEvents" />
          </ChatFold>
        </template>
        <!-- What the session waits for ends the conversation. -->
        <SessionAsks :agent="agent" @open-terminal="showTerminal = true" />
      </AgentChatStream>
      <div v-if="!agent.machine" class="flex-shrink-0 border-t border-line bg-card">
        <!-- As wide as the conversation above plus its padding. -->
        <PromptInput ref="promptInputRef" :agent="agent" variant="full" class="mx-auto max-w-[792px]" :approve-handler="approveHandler" @message-sent="onMessageSent" @interactive-command="onInteractiveCommand" />
      </div>
    </template>
    <AgentTerminalModal :open="showTerminal" :pid="agent.pid" :title="title ?? agent.projectName" @close="showTerminal = false" />
  </div>
</template>

<style scoped>
.subagent-asks { display: grid; flex: none; gap: var(--space-16); max-height: 50%; padding: 0 var(--space-16); overflow-y: auto; }
.subagent-asks:has(.session-ask) { padding-bottom: var(--space-16); }
</style>
