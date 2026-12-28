import { defineAsyncComponent } from 'vue'

export { tasksLabel } from './chatEntries'
export { default as AgentChatStream } from './components/AgentChatStream.vue'
export { default as AgentControls } from './components/AgentControls.vue'
export { default as AgentSessionPane } from './components/AgentSessionPane.vue'
export const AgentTerminal = defineAsyncComponent(() => import('./components/AgentTerminal.vue'))
export { default as AgentTerminalModal } from './components/AgentTerminalModal.vue'
export { default as AgentTriageBand } from './components/AgentTriageBand.vue'
export type { TrackedMessage } from './composables/deliveryState'
export { useAgentIdentity } from './composables/useAgentIdentity'
export * from './composables/useAgents'
export { useCapabilityDecisions } from '@/composables/useCapabilityDecisions'
