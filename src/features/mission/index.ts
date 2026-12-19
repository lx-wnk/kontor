// LiveWorkWidget is exported because the workspace widget registry places it
// as a cross-feature widget, same as the cockpit panels.
export { default as KontorWidget } from './components/KontorWidget.vue'
export { default as LiveWorkWidget } from './components/LiveWorkWidget.vue'
export { default as NeedsYouQueue } from './components/NeedsYouQueue.vue'
// The dock lists the Kontor session's own asks with the same row the Zentrale card uses.
export { default as NextThingCard } from './components/NextThing.vue'
export { markOutcomeSeen, markSeen, useAttentionMarks, visibleNextThings } from './composables/useAttentionMarks'
export { KONTOR_STATE_LABELS, useKontorAgent, useKontorSession } from './composables/useKontorSession'
export { useNeedsYouTriage } from './composables/useNeedsYouTriage'
export type { NextKind, NextThing } from './composables/useNextThing'
export { agentOutcome, DOCKED_KINDS, KIND_RANK, outcomeKey, rankNextThings } from './composables/useNextThing'
export { SLASH_COMMAND_REFUSAL } from './composables/useReading'
