<script setup lang="ts" generic="T extends { path: string, title: string }">
import { computed } from 'vue'
import TranscriptText from '@/components/TranscriptText.vue'
import AppIcon from '@/components/ui/AppIcon.vue'

// The search and the rows of the Know-how page. Its styles are those of KnowHowView, under .kh.
const props = defineProps<{
  items: readonly T[]
  snippets?: ReadonlyMap<string, string>
  searching: boolean
  failed?: boolean
  selectedPath?: string
  label: string
  emptyText: string
}>()
const emit = defineEmits<{ select: [path: string] }>()
const query = defineModel<string>('query', { required: true })

// More rows than anyone scrolls through only make typing slow.
const MAX_ROWS = 300
const rows = computed(() => props.items.slice(0, MAX_ROWS))
</script>

<template>
  <input
    v-model="query"
    class="k-input"
    type="search"
    :placeholder="label"
    :aria-label="label"
    autocomplete="off"
    data-testid="knowhow-search"
    maxlength="200"
  >
  <p role="status" class="small text-fg-soft" :class="{ 'sr-only': !searching && !failed }" data-testid="knowhow-search-status">
    {{ searching ? 'Searching the text of the notes…' : failed ? 'The text of the notes could not be searched. These are the matches by name.' : '' }}
  </p>
  <div class="kh__scroll">
    <div class="k-card kh-pad">
      <ul class="kh-rows" data-testid="knowhow-list">
        <li v-for="n in rows" :key="n.path" class="k-row" data-testid="knowhow-row" :class="{ 'kh-current': selectedPath === n.path }">
          <span class="kh-ic"><AppIcon name="file" /></span>
          <div class="kh-min0">
            <div class="k-row__title">
              <button type="button" class="row-open" :aria-current="selectedPath === n.path || undefined" @click="emit('select', n.path)">
                {{ n.title }}
              </button>
            </div>
            <div class="k-row__meta">
              <span class="mono-small kh-trunc" :title="n.path">{{ n.path }}</span>
            </div>
            <p v-if="snippets?.get(n.path)" class="kh-snippet" data-testid="knowhow-snippet">
              <TranscriptText :text="snippets.get(n.path)!" :find="query.trim()" />
            </p>
          </div>
          <div class="k-row__aside">
            <slot name="aside" :item="n" />
          </div>
        </li>
        <li v-if="items.length > MAX_ROWS" class="small kh-empty">
          {{ items.length - MAX_ROWS }} more. Search or pick a folder to narrow the list.
        </li>
        <li v-if="!items.length" class="body kh-empty">
          {{ searching ? 'Searching…' : emptyText }}
        </li>
      </ul>
    </div>
  </div>
</template>
