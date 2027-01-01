<script setup lang="ts">
import { onKeyStroke, useEventListener } from '@vueuse/core'
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'
import { PAGE_COVERED } from '@/composables/openTask'
import { blocksOnOperator } from '@/utils/attention'
import { isTypingTarget } from '@/utils/isTypingTarget'
import { useKontorAgent, useKontorSession } from '../composables/useKontorSession'
import KontorTile from './KontorTile.vue'

const { status, openRequested, setOverlayOpen } = useKontorSession()
const agent = useKontorAgent()

const state = computed(() => {
  const a = agent.value
  if (!a)
    return status.value === 'starting' ? 'starting' : 'no session'
  if (blocksOnOperator(a))
    return 'waiting'
  return a.working ? 'working' : 'idle'
})
const last = computed(() => agent.value?.lastOutput ?? (agent.value ? '' : 'Start Kontor — ask for anything'))

const covered = inject(PAGE_COVERED, ref(false))

const cell = ref<HTMLElement | null>(null)
const overlay = ref<HTMLElement | null>(null)
const open = ref(false)
const box = ref<Record<string, string>>({})
let frameId: number | null = null
const VIEW_MARGIN = 8

function cancelPendingFrame() {
  if (frameId !== null) {
    cancelAnimationFrame(frameId)
    frameId = null
  }
}

// Grows out of its own cell as an overlay, up to 64% of the window: the grid underneath does not re-flow.
// The cell can sit outside the window (the hub opens Kontor while the grid is scrolled), so the anchor is clamped into view.
function place(heightOverride?: number) {
  const r = cell.value!.getBoundingClientRect()
  const vh = window.innerHeight
  const top = Math.min(Math.max(r.top, VIEW_MARGIN), vh - VIEW_MARGIN)
  const bottom = Math.min(Math.max(r.bottom, VIEW_MARGIN), vh - VIEW_MARGIN)
  const up = top > vh - bottom
  const room = (up ? bottom : vh - top) - 2 * VIEW_MARGIN
  const height = Math.min(heightOverride ?? vh * 0.64, room)
  box.value = {
    left: `${r.left}px`,
    width: `${r.width}px`,
    height: `${height}px`,
    ...(up ? { bottom: `${vh - bottom}px` } : { top: `${top}px` }),
  }
}

// First frame: the cell's own height. Next frame: place()'s target height.
function grow() {
  cancelPendingFrame()
  place(cell.value!.getBoundingClientRect().height)
  open.value = true
  frameId = requestAnimationFrame(() => {
    frameId = null
    place()
  })
}

useEventListener(computed(() => open.value ? window : null), 'resize', () => place())
useEventListener(computed(() => open.value ? window : null), 'scroll', (e) => {
  // The overlay's own scrolling triggers this same capturing listener; skip it.
  if (overlay.value?.contains(e.target as Node))
    return
  place()
}, { capture: true })

// A pending frame from an open still in flight must not run place() against a cell that collapse/unmount already moved past.
onUnmounted(cancelPendingFrame)

watch(open, setOverlayOpen, { flush: 'sync' })
onUnmounted(() => setOverlayOpen(false))

// A watch's immediate call runs before `cell` exists, so a pending request is picked up in onMounted instead.
function openIfRequested() {
  if (!openRequested.value)
    return
  openRequested.value = false
  if (!open.value)
    grow()
}
onMounted(openIfRequested)
watch(openRequested, openIfRequested, { flush: 'post' })

async function collapse() {
  cancelPendingFrame()
  open.value = false
  await nextTick()
  cell.value?.focus()
}

onKeyStroke('/', (e) => {
  if (covered.value || open.value || isTypingTarget(e.target))
    return
  e.preventDefault()
  grow()
})
onKeyStroke('Escape', () => {
  if (open.value && !covered.value)
    collapse()
})
</script>

<template>
  <div
    ref="cell"
    data-testid="kontor-collapsed"
    role="button"
    tabindex="0"
    aria-label="Kontor — open the session"
    class="flex h-full min-w-0 cursor-pointer items-center gap-3 rounded-xl border border-line bg-card px-4"
    @click="grow"
    @keydown.enter.prevent="grow"
  >
    <span data-testid="kontor-collapsed-state" class="shrink-0 font-mono text-[0.6875rem]" :class="state === 'waiting' ? 'text-warning-text' : state === 'working' ? 'text-success-text' : 'text-fg-mute'">
      ● {{ state }}
    </span>
    <b class="shrink-0 text-[0.8125rem] text-fg">Kontor</b>
    <span data-testid="kontor-collapsed-last" class="min-w-0 flex-1 truncate text-[0.78125rem] text-fg-soft"><MarkdownText :text="last" preview /></span>
    <kbd class="shrink-0 rounded border border-line-strong px-1 font-mono text-[0.625rem] text-fg-mute">/</kbd>
  </div>

  <Teleport to="body">
    <div v-if="open" v-show="!covered" ref="overlay" data-testid="kontor-expanded" class="fixed z-40 flex flex-col overflow-hidden rounded-xl border border-accent bg-card shadow-2xl transition-[height] duration-200 motion-reduce:transition-none" :style="box">
      <KontorTile class="h-full min-h-0 flex-1">
        <template #actions>
          <button type="button" data-testid="kontor-collapse" title="Minimize Kontor (Esc)" class="h-7 rounded-md border border-line-strong px-2.5 text-[0.75rem] text-fg-soft hover:border-accent hover:text-fg" @click="collapse">
            Minimize ▾
          </button>
        </template>
      </KontorTile>
    </div>
  </Teleport>
</template>
