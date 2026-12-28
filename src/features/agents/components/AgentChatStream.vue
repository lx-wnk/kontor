<script setup lang="ts">
import type { ToolGroup } from '../chatEntries'
import type { DeliveryState, TrackedMessage } from '@/features/agents/composables/deliveryState'
import type { Agent, OutputMessage } from '@/types'
import { computed, onBeforeUpdate, onUnmounted, onUpdated, ref, watch } from 'vue'
import { toast } from '@/composables/useToast'
import { reconcileDelivery } from '@/features/agents/composables/deliveryState'
import { blocksOnOperator } from '@/utils/attention'
import { formatUptime } from '@/utils/format'
import { renderMarkdown } from '@/utils/markdown'
import { CHAT_REFRESH_MS } from '@/utils/sse'
import { changedFiles, groupMessages, summarizeCalls } from '../chatEntries'
import ChatFold from './ChatFold.vue'

// Multi-root template (transcript + sr-only live region) disables attr
// fallthrough; bind $attrs explicitly to the transcript so layout classes apply.
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  agent: Agent | null
  // A transcript that belongs to no running agent — a subagent's JSONL, which
  // the output endpoint serves like any other session. Read-only: no channel
  // replies (a subagent has no channel) and no polling loop.
  sessionId?: string
  localMessages?: OutputMessage[]
  trackedMessages?: TrackedMessage[]
  refreshIntervalMs?: number
}>()

const sessionMessages = ref<OutputMessage[]>([])
const isLoadingOutput = ref(false)
const outputEl = ref<HTMLElement | null>(null)
let lastReplyTimestamp: string | null = null
let fetchingReplies = false
let refreshInterval: ReturnType<typeof setInterval> | null = null
const channelReplies = ref<OutputMessage[]>([])

// UX-36: helpers for <time> datetime attribute and display value.
function isoTimestamp(ts: string | undefined): string {
  if (!ts)
    return ''
  try {
    return new Date(ts).toISOString()
  }
  catch {
    return ts
  }
}

function formatMsgTime(ts: string | undefined): string {
  if (!ts)
    return ''
  try {
    return new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  }
  catch {
    return ''
  }
}

const delivery = computed(() =>
  reconcileDelivery(props.trackedMessages ?? [], sessionMessages.value, props.localMessages),
)

function deliveryStateOf(msg: OutputMessage): DeliveryState | null {
  return delivery.value.bubbleState.get(msg) ?? null
}

const outputMessages = computed<OutputMessage[]>(() => {
  // A local echo gives way once its own transcript entry has arrived; an identical earlier message does not count.
  const filteredLocal = (props.localMessages ?? []).filter(m => !delivery.value.echoed.has(m))
  const all = [...sessionMessages.value, ...channelReplies.value, ...filteredLocal]
  all.sort((a, b) => {
    const ta = a.timestamp ? new Date(a.timestamp).getTime() : 0
    const tb = b.timestamp ? new Date(b.timestamp).getTime() : 0
    return ta - tb
  })
  return all
})

const chatEntries = computed(() => groupMessages(outputMessages.value))

// The live subagents stand once, where the last of them was started; without a start in the transcript, at its end.
const subagentsAfter = computed(() => chatEntries.value
  .map(e => e.kind === 'tool_group' && e.calls.some(c => c.activity === 'subagent'))
  .lastIndexOf(true))

function groupDuration(group: ToolGroup): string {
  const secs = Math.round((Date.parse(group.end ?? '') - Date.parse(group.start ?? '')) / 1000)
  return secs > 0 ? formatUptime(secs) : ''
}

const TASK_MARK = { completed: '✓', in_progress: '›', pending: '○' }

/** A path inside the session's folder as the reader knows it. */
function shortDetail(detail: string): string {
  const cwd = props.agent?.cwd
  return cwd && detail.startsWith(`${cwd}/`) ? detail.slice(cwd.length + 1) : detail
}

// A message from this window that nothing has answered yet. A slash command may never get an answer.
const awaitingReply = computed(() => {
  const last = chatEntries.value.at(-1)
  if (last?.kind !== 'message' || last.msg.role !== 'human' || last.msg.content.startsWith('/'))
    return false
  const state = deliveryStateOf(last.msg)
  return state === 'sending' || state === 'sent' || state === 'delivered'
})
const progress = computed(() => {
  if (props.agent && blocksOnOperator(props.agent))
    return ''
  if (awaitingReply.value || props.agent?.status === 'active')
    return `${(!awaitingReply.value && props.agent?.currentAction) || 'Working'}…`
  return ''
})

/** False while the reader has scrolled up: new output must not pull them down. */
function atBottom(): boolean {
  const el = outputEl.value
  return !el || el.scrollHeight - el.scrollTop - el.clientHeight < 80
}

function scrollToBottom() {
  requestAnimationFrame(() => {
    if (outputEl.value)
      outputEl.value.scrollTop = outputEl.value.scrollHeight
  })
}

// Covers whatever a render adds: new text, a reply, the progress line, a request in the slot.
let follow = true
onBeforeUpdate(() => (follow = atBottom()))
onUpdated(() => follow && scrollToBottom())

async function fetchOutput(sessionId: string) {
  isLoadingOutput.value = true
  sessionMessages.value = []
  try {
    const res = await fetch(`/api/agents/${sessionId}/output`)
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    const data = await res.json()
    sessionMessages.value = data.messages
  }
  catch {
    toast.error('Failed to load session output. Reconnect or refresh.')
    sessionMessages.value = []
  }
  finally {
    isLoadingOutput.value = false
  }
}

async function fetchReplies(sessionId: string) {
  if (fetchingReplies)
    return
  fetchingReplies = true
  try {
    const url = lastReplyTimestamp
      ? `/api/agents/${sessionId}/replies?since=${encodeURIComponent(lastReplyTimestamp)}`
      : `/api/agents/${sessionId}/replies`
    const res = await fetch(url)
    if (!res.ok)
      return
    const data = await res.json()
    const replies: Array<{ message: string, timestamp: string }> = data.replies || []
    if (replies.length === 0)
      return
    for (const r of replies) {
      channelReplies.value.push({
        role: 'channel_reply',
        content: r.message,
        timestamp: r.timestamp,
      })
    }
    lastReplyTimestamp = replies[replies.length - 1].timestamp
  }
  catch { /* ignore */ }
  finally {
    fetchingReplies = false
  }
}

let refreshing = false
const sameMessage = (a?: OutputMessage, b?: OutputMessage) => JSON.stringify(a) === JSON.stringify(b)

async function refreshOutput() {
  const sessionId = props.agent?.sessionId
  if (!sessionId || props.agent?.machine || refreshing || isLoadingOutput.value)
    return
  refreshing = true
  try {
    const res = await fetch(`/api/agents/${sessionId}/output`)
    if (!res.ok)
      return
    const newMessages: OutputMessage[] = (await res.json()).messages
    const old = sessionMessages.value
    // Not "longer than before": of a long transcript only the end is read, so its length stays the same.
    if (props.agent?.sessionId === sessionId && (newMessages.length !== old.length || !sameMessage(newMessages.at(-1), old.at(-1))))
      sessionMessages.value = newMessages
  }
  catch { /* ignore */ }
  finally {
    refreshing = false
  }
  await fetchReplies(sessionId)
}

function startRefresh() {
  stopRefresh()
  if (!props.agent)
    return
  refreshInterval = setInterval(() => {
    // The agent list lags behind a message just sent, so an idle session with one is read too.
    if (props.agent?.status !== 'idle' || awaitingReply.value)
      void refreshOutput()
  }, props.refreshIntervalMs ?? CHAT_REFRESH_MS)
}

function stopRefresh() {
  if (refreshInterval) {
    clearInterval(refreshInterval)
    refreshInterval = null
  }
}

watch(() => props.sessionId ?? props.agent?.sessionId, (sessionId) => {
  channelReplies.value = []
  lastReplyTimestamp = null
  stopRefresh()
  if (!sessionId) {
    sessionMessages.value = []
    return
  }
  // A standalone transcript is historical: fetch it once, then leave it alone.
  if (props.sessionId) {
    fetchOutput(props.sessionId)
    return
  }
  if (!props.agent?.machine) {
    fetchOutput(sessionId)
    fetchReplies(sessionId)
    startRefresh()
  }
  else {
    sessionMessages.value = []
  }
}, { immediate: true })

// Also when it turns idle: its last message arrived after the last read.
watch(() => [props.agent?.status, props.agent?.lastActivity], () => {
  if (props.agent && !props.sessionId)
    void refreshOutput()
})

onUnmounted(stopRefresh)

// Latest plain-text message for the sr-only live region — avoids re-announcing the full transcript.
const latestMessageText = computed<string>(() => {
  for (let i = chatEntries.value.length - 1; i >= 0; i--) {
    const entry = chatEntries.value[i]
    if (entry.kind === 'message')
      return entry.msg.content ?? ''
  }
  return ''
})

defineExpose({ scrollToBottom, changedFiles: computed(() => changedFiles(chatEntries.value).map(shortDetail)) })
</script>

<template>
  <div ref="outputEl" v-bind="$attrs" class="chat overflow-y-auto" role="region" tabindex="0" aria-label="Chat transcript">
    <div class="chat__column">
      <p v-if="agent?.machine" class="chat__empty">
        Session output is not available for remote agents.
      </p>
      <p v-else-if="isLoadingOutput && !chatEntries.length" class="chat__empty">
        Loading session output...
      </p>
      <p v-else-if="!chatEntries.length" class="chat__empty">
        No output available for this session.
      </p>
      <template v-for="(entry, i) in chatEntries" :key="i">
        <ChatFold v-if="entry.kind === 'tool_group'" :label="summarizeCalls(entry.calls)" data-testid="chat-tools">
          <template #aside>
            <span class="small text-fg-mute">{{ groupDuration(entry) }}</span>
          </template>
          <ul class="chat__calls">
            <li v-for="(call, j) in entry.calls" :key="j">
              <component :is="call.result ? 'details' : 'div'">
                <component :is="call.result ? 'summary' : 'div'" class="chat__call">
                  <span class="text-fg-mute">{{ call.taskStatus ? TASK_MARK[call.taskStatus] ?? '' : '' }} {{ call.name }}</span>
                  <span data-testid="chat-call-detail" class="text-fg-soft">{{ shortDetail(call.detail) }}</span>
                  <span v-if="call.elided" data-testid="chat-call-elided" class="text-fg-mute">+{{ call.elided }} more</span>
                </component>
                <pre v-if="call.result" class="chat__result">{{ call.result }}</pre>
              </component>
            </li>
          </ul>
        </ChatFold>
        <!-- UX-36: the <time> sits below each message -->
        <div v-else-if="entry.msg.role === 'human'" class="chat__human">
          <div class="chat__bubble" :class="{ 'chat__bubble--queued': entry.msg.queued }">
            {{ entry.msg.content }}
          </div>
          <span class="chat__time">
            <time
              v-if="formatMsgTime(entry.msg.timestamp)"
              :datetime="isoTimestamp(entry.msg.timestamp)"
            >{{ formatMsgTime(entry.msg.timestamp) }}</time>
            <span v-if="entry.msg.queued" title="Queued (offline)" aria-label="Queued">☁</span>
            <span v-else-if="deliveryStateOf(entry.msg) === 'sending'" title="Sending" aria-label="Sending" class="animate-pulse">⟳</span>
            <span v-else-if="deliveryStateOf(entry.msg) === 'sent'" title="Sent" aria-label="Sent">✓</span>
            <span v-else-if="deliveryStateOf(entry.msg) === 'queued'" title="Queued — sends when back online" aria-label="Queued">☁</span>
            <span v-else-if="deliveryStateOf(entry.msg) === 'delivered'" title="Delivered" aria-label="Delivered">✓✓</span>
            <span v-else-if="deliveryStateOf(entry.msg) === 'failed'" title="Not sent" aria-label="Not sent" class="text-danger-text">⚠</span>
          </span>
        </div>
        <div v-else class="chat__agent">
          <div
            class="chat__text markdown-body"
            :class="{ 'chat__text--reply': entry.msg.role === 'channel_reply' }"
            v-html="renderMarkdown(entry.msg.content)"
          />
          <time
            v-if="formatMsgTime(entry.msg.timestamp)"
            :datetime="isoTimestamp(entry.msg.timestamp)"
            class="chat__time"
          >{{ formatMsgTime(entry.msg.timestamp) }}</time>
        </div>
        <slot v-if="i === subagentsAfter" name="subagents" />
      </template>
      <slot v-if="subagentsAfter === -1" name="subagents" />
      <div v-if="progress" data-testid="chat-progress" class="text-fg-soft text-xs italic" style="animation: pulse 2s ease-in-out infinite;">
        {{ progress }}
      </div>
      <slot />
    </div>
  </div>
  <!-- Announces only the latest message to screen readers; placed outside the scrollable div
       so scroll events cannot re-trigger the live region. -->
  <span class="sr-only" aria-live="polite" aria-atomic="true">{{ latestMessageText }}</span>
</template>

<style scoped>
.chat { position: relative; }
.chat:focus-visible { outline: 2px solid var(--focus); outline-offset: -2px; }
.chat__column { display: flex; flex-direction: column; gap: var(--space-16); max-width: 760px; min-width: 0; margin: 0 auto; }
.chat__empty { padding: var(--space-48) 0; text-align: center; color: var(--ink-mute); }
.chat__human { display: flex; flex-direction: column; align-items: flex-end; gap: var(--space-4); }
.chat__bubble { max-width: 85%; padding: var(--space-8) var(--space-16); border-radius: var(--radius-lg) var(--radius-lg) var(--radius-sm) var(--radius-lg); background: var(--surface-3); white-space: pre-wrap; overflow-wrap: anywhere; }
.chat__bubble--queued { border: 1px solid var(--line-strong); }
.chat__agent { display: flex; flex-direction: column; gap: var(--space-4); min-width: 0; }
.chat__text { min-width: 0; font-size: 0.9375rem; line-height: 1.6; }
.chat__text :deep(pre) { border: 1px solid var(--line); background: var(--surface-1); }
.chat__text--reply { padding-left: var(--space-8); border-left: 2px solid var(--patina); }
.chat__time { display: flex; align-items: center; gap: var(--space-4); font-size: 0.6875rem; line-height: 1rem; color: var(--ink-mute); user-select: none; }
.chat__calls { display: flex; flex-direction: column; gap: var(--space-4); margin: 0; padding: 0; list-style: none; font: 0.8125rem/1.25rem var(--font-mono); }
.chat__call { overflow-wrap: anywhere; }
.chat__call > * { margin-right: var(--space-8); }
summary.chat__call { cursor: pointer; list-style: none; border-radius: var(--radius-sm); }
summary.chat__call::-webkit-details-marker { display: none; }
summary.chat__call::after { content: "›"; display: inline-block; color: var(--ink-mute); }
details[open] > summary.chat__call::after { transform: rotate(90deg); }
summary.chat__call:hover { background: var(--surface-2); }
.chat__result { margin: var(--space-4) 0 var(--space-8); padding: var(--space-8); border-radius: var(--radius-sm); background: var(--bg); color: var(--ink-soft); font: 0.75rem/1.125rem var(--font-mono); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
