<script setup lang="ts">
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { nextTick, ref, watch } from 'vue'
import { useTheme } from '@/composables/useTheme'
import { readSources, REFRESH_MS } from '../ownTileData'

/** Runs one version of an own tile, cut off from Kontor's page and from the network (how: server/internal/owntiles/frame.html). */
const props = defineProps<{ tile: string, version: string, title: string, reads: string[] }>()

const THEME_VARS = ['bg', 'surface-1', 'surface-2', 'surface-3', 'line', 'line-strong', 'ink', 'ink-soft', 'ink-mute', 'on-ink', ...['brick', 'patina', 'signal', 'danger', 'info'].flatMap(c => [c, `${c}-soft`])]

const { theme, palette } = useTheme()
const frame = ref<HTMLIFrameElement | null>(null)
const ready = ref(false)
const failure = ref('')

// The page in the frame has an opaque origin, so no target origin can name it.
function send(message: object) {
  frame.value?.contentWindow?.postMessage(message, '*')
}

function sendTheme() {
  const style = getComputedStyle(document.documentElement)
  const vars: Record<string, string> = { '--scheme': theme.value }
  for (const name of THEME_VARS)
    vars[`--${name}`] = style.getPropertyValue(`--${name}`).trim()
  send({ theme: vars })
}

async function sendData() {
  const { tile, version } = props
  const data = await readSources(props.reads)
  if (ready.value && tile === props.tile && version === props.version)
    send({ data })
}

useEventListener(window, 'message', (e: MessageEvent) => {
  if (!frame.value || e.source !== frame.value.contentWindow)
    return
  if (e.data?.kontorTile === 'ready') {
    ready.value = true
    failure.value = ''
    sendTheme()
    void sendData()
  }
  else if (e.data?.kontorTile === 'error') {
    failure.value = String(e.data.message)
  }
})
watch([theme, palette], () => nextTick(sendTheme))
watch(() => props.version, () => {
  ready.value = false
  failure.value = ''
})
useIntervalFn(() => {
  if (ready.value && document.visibilityState === 'visible')
    void sendData()
}, REFRESH_MS)
</script>

<template>
  <div class="relative flex h-full min-h-0 flex-col">
    <p v-if="!ready && !failure" role="status" class="absolute inset-0 m-0 grid place-items-center text-[0.75rem] text-fg-mute">
      Loading…
    </p>
    <iframe
      ref="frame"
      :src="`/api/own-tiles/${tile}/versions/${version}/frame`"
      sandbox="allow-scripts"
      referrerpolicy="no-referrer"
      :title="title"
      class="min-h-0 w-full flex-1 border-0"
      :class="{ invisible: !ready }"
      data-testid="own-tile-frame"
    />
    <p v-if="failure" class="m-0 truncate border-t border-line px-3 py-1 text-[0.75rem] text-danger-text" :title="failure" data-testid="own-tile-failure">
      Error in this tile: {{ failure }}
    </p>
  </div>
</template>
