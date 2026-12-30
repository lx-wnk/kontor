<script setup lang="ts">
import { computed, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { ownCodeStarts, safeStart } from '@/composables/safeStart'
import { ownTileTitle, shownVersion, useOwnTiles, waitingVersion } from '../ownTiles'
import { OWN_WIDGET_PREFIX } from '../widgetSpecs'
import OwnTileFrame from './OwnTileFrame.vue'

const props = defineProps<{ widget: string }>()
const { tiles, enabled, loaded, error, reviewing } = useOwnTiles()

const id = computed(() => props.widget.slice(OWN_WIDGET_PREFIX.length))
const tile = computed(() => tiles.value.find(t => t.id === id.value))
const title = computed(() => tile.value ? ownTileTitle(tile.value) : id.value)
const shown = computed(() => tile.value && shownVersion(tile.value))
const waiting = computed(() => tile.value && waitingVersion(tile.value))
const running = computed(() => enabled.value && !safeStart.value ? shown.value : undefined)

// Before the frame is created, so that a tile that hangs leaves its mark.
watch(() => running.value?.id, v => v && ownCodeStarts(), { immediate: true, flush: 'sync' })

const reason = computed(() => {
  if (!tile.value)
    return loaded.value ? 'This tile was deleted. Edit the layout to remove it.' : error.value ?? 'Loading…'
  if (safeStart.value)
    return 'Not running, because Kontor started without your own tiles.'
  if (!enabled.value)
    return 'Own tiles are turned off in Settings › General › Own tiles.'
  return waiting.value ? 'The Kontor session built this tile. It runs once you approve it.' : 'This tile is turned off.'
})
</script>

<template>
  <section class="flex h-full flex-col overflow-hidden rounded-xl border border-line bg-card" :aria-label="title" data-testid="own-tile">
    <template v-if="running">
      <OwnTileFrame class="min-h-0 flex-1" :tile="id" :version="running.id" :title="title" :reads="running.reads" />
      <div v-if="waiting" class="flex items-center justify-between gap-2 border-t border-line px-3 py-1.5 text-[0.75rem] text-fg-soft">
        <span class="truncate">A new version waits for you.</span>
        <AppButton size="sm" variant="secondary" data-testid="own-tile-review" @click="reviewing = id">
          Review
        </AppButton>
      </div>
    </template>
    <div v-else class="flex h-full flex-col items-start justify-center gap-2 overflow-auto p-4 text-[0.75rem] text-fg-mute">
      <span class="font-medium text-fg">{{ title }}</span>
      <span data-testid="own-tile-reason">{{ reason }}</span>
      <AppButton v-if="tile && enabled && !safeStart" size="sm" variant="secondary" data-testid="own-tile-review" @click="reviewing = id">
        Review
      </AppButton>
    </div>
  </section>
</template>
