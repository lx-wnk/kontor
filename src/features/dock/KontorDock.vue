<script setup lang="ts">
import type { DockRef } from '@/composables/kontorDock'
import type { TrackedMessage } from '@/features/agents'
import type { OutputMessage } from '@/types'
import { computed, inject, nextTick, onMounted, ref, watch, watchEffect } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { DOCK_WIDTH, useKontorDock } from '@/composables/kontorDock'
import { NEEDS_YOU, OPEN_TASK, PENDING_PERMISSIONS } from '@/composables/openTask'
import { useViewState } from '@/composables/useViewState'
import { AgentChatStream } from '@/features/agents'
import { KONTOR_STATE_LABELS, markSeen, NextThingCard, SLASH_COMMAND_REFUSAL, useKontorAgent, useKontorSession } from '@/features/mission'
import { useWorkspace } from '@/features/workspace'
import { viewTitle } from '@/utils/navConfig'
import { composeMessage, dockDraft as draft, kontorConfirms, KS_HELLO, KS_SUGGEST } from './dockMessage'

const dock = useKontorDock()
const kontor = useKontorSession()
const agent = useKontorAgent()
const { activeView } = useViewState()
const { layout } = useWorkspace()

const needsYou = inject(NEEDS_YOU, null)
const openTask = inject(OPEN_TASK, () => {})
const pending = inject(PENDING_PERMISSIONS, null)
const confirms = computed(() => kontorConfirms(needsYou?.value ?? [], agent.value))

const pageLabel = computed(() => viewTitle(activeView.value, layout.value.pages))
const pageRef = (): DockRef => ({ kind: 'page', id: activeView.value, label: pageLabel.value })
const sending = ref(false)
const problem = ref('')
const input = ref<HTMLTextAreaElement | null>(null)

// What was sent from here shows at once, until the transcript has it.
const sent = ref<Array<{ message: OutputMessage, delivery: TrackedMessage }>>([])
const localMessages = computed(() => sent.value.map(s => s.message))
const trackedMessages = computed(() => sent.value.map(s => s.delivery))

function echo(text: string): string {
  const now = Date.now()
  const id = crypto.randomUUID()
  sent.value.push({
    message: { role: 'human', content: text, timestamp: new Date(now).toISOString() },
    delivery: { id, text, serverText: text, state: 'sending', sentAt: now },
  })
  return id
}

// The echoes belong to the session they went to; the next one starts empty.
watch(() => agent.value?.sessionId, (_, before) => {
  if (before)
    sent.value = []
})

// Messages leave one at a time, in order, so two starts can never race.
let chain: Promise<unknown> = Promise.resolve()

async function deliver(message: string): Promise<boolean> {
  const id = echo(message)
  const ok = await transmit(message).catch(() => false)
  if (ok)
    sent.value.filter(s => s.delivery.id === id).forEach(s => Object.assign(s.delivery, { state: 'sent', serverText: kontor.sentText.value }))
  else
    sent.value = sent.value.filter(s => s.delivery.id !== id)
  return ok
}

function transmit(message: string): Promise<boolean> {
  const run = chain.then(async () => {
    problem.value = ''
    // A slash command cannot be the first prompt of a new session.
    if (message.startsWith('/') && kontor.pid.value === null) {
      await kontor.refresh()
      if (kontor.pid.value === null) {
        problem.value = SLASH_COMMAND_REFUSAL
        return false
      }
    }
    sending.value = true
    try {
      const ok = await kontor.send(message)
      if (!ok)
        problem.value = kontor.error.value || 'Could not reach the Kontor session.'
      return ok
    }
    catch {
      problem.value = 'Could not reach the Kontor session.'
      return false
    }
    finally {
      sending.value = false
    }
  })
  chain = run.catch(() => {})
  return run
}

// The one path for what the user sends from the dock: their text, the page, and the refs they attached.
async function sendText(text: string): Promise<boolean> {
  const refs = [...dock.context.value]
  const ok = await deliver(composeMessage(text, [pageRef(), ...refs]))
  // A slash command goes bare, so its refs wait for the next message.
  if (ok && !text.startsWith('/')) {
    for (const r of refs)
      dock.detach(r.id)
  }
  return ok
}

async function submit() {
  const text = draft.value.trim()
  if (!text || sending.value)
    return
  if (await sendText(text) && draft.value.trim() === text)
    draft.value = ''
}

function onEnter(e: KeyboardEvent) {
  if (e.shiftKey || e.isComposing)
    return
  e.preventDefault()
  void submit()
}

function focusInput() {
  const el = input.value
  el?.focus()
  el?.setSelectionRange(el.value.length, el.value.length)
}

// take*() reads the dock's refs, so these effects also pick up a prefill or a
// queued message that arrives while the dock is already open.
watchEffect(() => {
  const text = dock.takePrefill()
  if (text !== null) {
    draft.value = text
    void nextTick(focusInput)
  }
})
watchEffect(() => {
  // Written by the user elsewhere (Zentrale composer, palette), where no refs were shown: the page only.
  for (const text of dock.takeQueued()) {
    void deliver(composeMessage(text, [pageRef()])).then((ok) => {
      if (!ok && !draft.value)
        draft.value = text
    })
  }
})

function close() {
  dock.hide()
  // The dock unmounts with the hide; focus goes back to the control that opens it.
  document.querySelector<HTMLElement>('[data-testid="topbar-dock"]')?.focus()
}

function setPopout(on: boolean) {
  dock.popout.value = on
  void nextTick(focusInput)
}

const onEscape = () => dock.popout.value ? setPopout(false) : close()

function onResize(e: PointerEvent) {
  const handle = e.currentTarget as HTMLElement
  handle.setPointerCapture(e.pointerId)
  const right = handle.parentElement!.getBoundingClientRect().right
  const move = (m: PointerEvent) => dock.setWidth(right - m.clientX)
  handle.addEventListener('pointermove', move)
  handle.addEventListener('lostpointercapture', () => handle.removeEventListener('pointermove', move), { once: true })
}

const WIDTH_KEYS: Record<string, (width: number) => number> = {
  ArrowLeft: w => w + 24,
  ArrowRight: w => w - 24,
  Home: () => DOCK_WIDTH.min,
  End: () => DOCK_WIDTH.max,
}
function onResizeKey(e: KeyboardEvent) {
  const next = WIDTH_KEYS[e.key]
  if (!next)
    return
  e.preventDefault()
  dock.setWidth(next(dock.width.value))
}

function detach(id: string) {
  dock.detach(id)
  focusInput()
}

onMounted(() => {
  void kontor.refresh()
  focusInput()
})
</script>

<template>
  <component
    :is="dock.popout.value ? AppModal : 'aside'"
    v-bind="dock.popout.value
      ? { open: true, width: '1100px', labelledBy: 'kontor-dock-title', onClose: () => setPopout(false) }
      : { 'aria-labelledby': 'kontor-dock-title', 'class': 'ks-column' }"
  >
    <div
      v-if="!dock.popout.value"
      class="ks-resize"
      role="separator"
      aria-orientation="vertical"
      aria-label="Width of the Kontor session"
      tabindex="0"
      title="Drag to resize, double-click to reset"
      data-testid="kontor-dock-resize"
      :aria-valuenow="dock.width.value"
      :aria-valuemin="DOCK_WIDTH.min"
      :aria-valuemax="DOCK_WIDTH.max"
      @pointerdown.prevent="onResize"
      @dblclick="dock.setWidth(DOCK_WIDTH.standard)"
      @keydown="onResizeKey"
    />
    <div
      data-testid="kontor-dock"
      class="ks"
      :class="{ 'ks--popout': dock.popout.value }"
      @keydown.esc.stop="onEscape"
      @keydown.ctrl.j.exact.prevent.stop="close"
      @keydown.meta.j.exact.prevent.stop="close"
    >
      <header class="ks__head">
        <div class="min-w-0 flex-1">
          <h2 id="kontor-dock-title" class="heading">
            Kontor session
          </h2>
          <div data-testid="kontor-dock-state" class="small text-fg-mute truncate">
            {{ KONTOR_STATE_LABELS[kontor.status.value] }} · main session, sees every agent, the pipeline, GitHub and your vault
          </div>
        </div>
        <button
          type="button"
          data-testid="kontor-dock-popout"
          class="k-btn k-btn--ghost k-btn--sm"
          :aria-label="dock.popout.value ? 'Move the Kontor session to the side' : 'Pop out the Kontor session'"
          @click="setPopout(!dock.popout.value)"
        >
          <AppIcon :name="dock.popout.value ? 'panel' : 'ext'" />{{ dock.popout.value ? 'To the side' : 'Pop out' }}
        </button>
        <button type="button" data-testid="kontor-dock-close" class="k-btn k-btn--ghost k-btn--sm" aria-label="Close Kontor session" @click="close">
          Close
        </button>
      </header>

      <AgentChatStream v-if="agent || sent.length" :agent="agent" :local-messages="localMessages" :tracked-messages="trackedMessages" class="ks__msgs" />
      <div v-else class="ks__msgs">
        <p data-testid="kontor-dock-hello" class="ks__hello body">
          {{ KS_HELLO }}
        </p>
      </div>

      <ul v-if="confirms.length" data-testid="kontor-dock-confirms" class="ks__confirms" aria-label="Waiting on you">
        <li v-for="(t, i) in confirms" :key="t.key">
          <NextThingCard :next="t" :position="i" variant="row" @resolved="pending?.refresh()" @open="openTask" @put-away="markSeen(t.key, t.since, $event)" />
        </li>
      </ul>

      <div class="ks__foot">
        <p role="status" class="small text-fg-mute" :class="{ 'sr-only': !sending && kontor.status.value !== 'starting' }">
          {{ sending || kontor.status.value === 'starting' ? 'Sending to the Kontor session…' : '' }}
        </p>
        <p v-if="problem" data-testid="kontor-dock-problem" role="alert" class="small text-danger-text">
          {{ problem }}
        </p>
        <div v-if="!agent && !sent.length" class="ks__chips">
          <button v-for="s in KS_SUGGEST" :key="s" type="button" data-testid="kontor-dock-suggestion" class="k-chip" :disabled="sending" @click="sendText(s)">
            {{ s }}
          </button>
        </div>
        <div class="ks__ctx">
          <span class="small text-fg-mute">Looking at</span>
          <span data-testid="kontor-dock-page" class="k-chip ks__chip">{{ pageLabel }}</span>
          <span v-for="r in dock.context.value" :key="`${r.kind}:${r.id}`" data-testid="kontor-dock-ref" class="k-chip ks__chip" :title="r.id">
            <span class="truncate">{{ r.label }}</span>
            <button type="button" class="ks__x" :aria-label="`Remove ${r.label}`" @click="detach(r.id)">×</button>
          </span>
        </div>
        <div class="ks__input">
          <textarea
            ref="input"
            v-model="draft"
            data-autofocus
            data-testid="kontor-dock-input"
            rows="2"
            class="k-input ks__textarea"
            placeholder="Ask, or tell your agents what to do"
            aria-label="Message to Kontor session"
            @keydown.enter="onEnter"
          />
          <button type="button" data-testid="kontor-dock-send" class="k-btn k-btn--primary" :disabled="!draft.trim() || sending" @click="submit">
            Send
          </button>
        </div>
      </div>
    </div>
  </component>
</template>

<style scoped>
/* The shell's dock column owns width, border and, below 1180px, the overlay; the session fills it. */
.ks-column { position: relative; display: flex; flex-direction: column; flex: 1; min-height: 0; min-width: 0; }
.ks-resize { position: absolute; z-index: 1; inset: 0 auto 0 -4px; width: 8px; cursor: col-resize; touch-action: none; }
.ks-resize:hover, .ks-resize:focus-visible { background: var(--line-strong); }
@media (max-width: 600px) { .ks-resize { display: none; } }
.ks { display: flex; flex-direction: column; flex: 1; min-height: 0; min-width: 0; background: var(--surface-1); }
.ks.ks--popout { flex: none; height: 85dvh; }
.ks__head { display: flex; align-items: center; gap: var(--space-8); height: var(--size-topbar); padding: 0 var(--space-8) 0 var(--space-16); border-bottom: 1px solid var(--line); flex: none; }
/* The stream has two root nodes, so a scoped class alone never reaches it. */
.ks > :deep(.ks__msgs) { flex: 1; min-height: 0; overflow: auto; padding: var(--space-16); }
.ks__hello { max-width: 85%; color: var(--ink-soft); }
.ks__confirms { list-style: none; margin: 0; flex: none; max-height: 40%; overflow: auto; display: flex; flex-direction: column; gap: var(--space-8); padding: var(--space-8) var(--space-16); border-top: 1px solid var(--line); background: var(--signal-soft); }
.ks__foot { flex: none; display: flex; flex-direction: column; gap: var(--space-8); padding: var(--space-8) var(--space-16) var(--space-16); border-top: 1px solid var(--line); }
.ks__chips { display: flex; flex-wrap: wrap; gap: var(--space-8); }
.ks__ctx { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-4); min-width: 0; }
.ks__chip { cursor: default; max-width: 100%; min-width: 0; }
.ks__chip:hover { background: transparent; color: var(--ink-soft); }
.ks__x { display: grid; place-items: center; width: 24px; height: 24px; margin-right: calc(var(--space-4) * -1); border: 0; border-radius: var(--radius-sm); background: transparent; color: var(--ink-mute); cursor: pointer; }
.ks__x:hover { background: var(--surface-3); color: var(--ink); }
.ks__input { display: flex; gap: var(--space-8); align-items: flex-end; }
.ks__textarea { flex: 1; min-width: 0; height: 64px; padding-block: var(--space-8); resize: none; }
</style>
