<script setup lang="ts">
import type { Agent } from '@/types'
import { computed } from 'vue'
import AgentQuestion from '@/components/AgentQuestion.vue'
import HeldPermission from '@/components/HeldPermission.vue'
import { permissionLabel } from '@/composables/heldPermission'
import { answerableQuestion, attentionFor } from '@/utils/attention'
import { elidedTitle } from '@/utils/capabilityDecision'

/** What a session waits for: a question, permissions, or a dialog only its terminal can answer. */
const props = defineProps<{ agent: Agent }>()
defineEmits<{ openTerminal: [] }>()

const askTitle = (tool: string) => tool === 'Bash' ? 'May it run this command?' : 'May it use this?'

const dialogNotice = computed(() => {
  // A prompt or question that nothing here holds, so only its terminal can answer it.
  const waits = attentionFor(props.agent, null)
  if ((waits?.kind === 'permission' || waits?.kind === 'question') && !answerableQuestion(props.agent) && !props.agent.heldPermissions?.length && !props.agent.pendingPermissions?.length)
    return `${waits.label}. Answer it in its terminal.`
  if (!props.agent.awaitingTerminalDialog)
    return ''
  return `A dialog is open in this session's terminal. ${props.agent.terminalAttachable ? 'Nothing sent from here can answer it.' : 'Answer it there.'}`
})
</script>

<template>
  <div v-if="answerableQuestion(agent)" data-testid="agent-question" class="session-ask">
    <AgentQuestion :agent="agent" />
  </div>
  <div v-if="agent.pendingPermissions?.length" data-testid="agent-pending-permissions" class="session-ask">
    <p class="body-strong">
      {{ askTitle(agent.pendingPermissions[0].tool) }}
    </p>
    <p v-for="p in agent.pendingPermissions" :key="p.id" class="mono-small break-words">
      {{ permissionLabel(p) }}<span v-if="p.patternElided" :title="elidedTitle(p.patternElided)">…</span>
    </p>
  </div>
  <div v-if="agent.heldPermissions?.length" data-testid="agent-held-permissions" class="session-ask">
    <div v-for="request in agent.heldPermissions" :key="request.id" class="grid min-w-0 gap-2">
      <p class="body-strong">
        {{ askTitle(request.tool) }}
      </p>
      <HeldPermission :request="request" :project="agent.projectName" />
    </div>
  </div>
  <!-- Live region stays mounted so a screen reader announces the text when it appears. -->
  <div :class="dialogNotice ? 'session-ask' : 'sr-only'">
    <span role="status" data-testid="terminal-dialog-notice">{{ dialogNotice }}</span>
    <button
      v-if="dialogNotice && agent.terminalAttachable"
      type="button"
      data-testid="terminal-dialog-open"
      class="k-btn k-btn--secondary justify-self-start"
      @click="$emit('openTerminal')"
    >
      Open terminal
    </button>
  </div>
</template>

<style scoped>
.session-ask { display: grid; gap: var(--space-16); min-width: 0; padding: var(--space-16); border-radius: var(--radius-lg); background: linear-gradient(var(--signal-soft), var(--signal-soft)), var(--surface-1); }
</style>
