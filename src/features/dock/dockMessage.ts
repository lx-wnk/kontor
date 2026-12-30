import type { DockRef } from '@/composables/kontorDock'
import type { NextThing } from '@/features/mission'
import type { Agent } from '@/types'
import { ref } from 'vue'

export const KS_HELLO = 'I am your Kontor session. I see every agent, the pipeline, GitHub and your vault. Ask me to start, stop or answer agents, to change a note, or how Kontor looks.'

// Shared by the dock and the Zentrale composer; a chip sends its text as the user's message.
export const KS_SUGGEST = ['What needs me?', 'Which agents are stuck?', 'Start an agent that fixes the failing tests', 'Summarise today'] as const

// Module scope, so a closed dock keeps what the user was typing.
export const dockDraft = ref('')

/** The message the session receives: the user's text, after the refs they attached. */
export function composeMessage(text: string, refs: readonly DockRef[]): string {
  if (!refs.length || text.startsWith('/'))
    return text
  const lines = refs.map(r => `- ${r.kind}: ${r.kind === 'page' || r.label === r.id ? r.label : `${r.label} (${r.id})`}`)
  return `Context:\n${lines.join('\n')}\n\n${text}`
}

/** The needs-you items the Kontor session itself is stopped on: its own questions, prompts, dialogs and its task's permissions. */
export function kontorConfirms(items: readonly NextThing[], agent: Pick<Agent, 'pid' | 'sessionId' | 'pipelineTaskId'> | null): NextThing[] {
  if (!agent)
    return []
  return items.filter(t => t.kind === 'permission'
    ? !!agent.pipelineTaskId && t.taskId === agent.pipelineTaskId
    : (t.kind === 'question' || t.kind === 'blocked' || t.kind === 'dialog') && (t.pid === agent.pid || t.sessionId === agent.sessionId))
}
