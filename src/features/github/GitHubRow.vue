<script setup lang="ts">
import type { GitHubItem } from './githubModel'
import { computed, onBeforeUnmount, ref } from 'vue'
import { formatRelativeThenDate } from '@/utils/format'
import { ciPill, reviewPill } from './githubModel'

const props = defineProps<{ item: GitHubItem, fresh: boolean }>()
const emit = defineEmits<{ exclude: [repo: string] }>()

const open = ref(false)
const ci = computed(() => ciPill(props.item.checks))
const review = computed(() => reviewPill(props.item))
const testId = computed(() => `github-row-${props.item.id}`)

function onDocClick(e: MouseEvent) {
  if (!(e.target as HTMLElement).closest(`[data-menu-root="${props.item.id}"]`))
    close()
}
function toggle() {
  open.value = !open.value
  if (open.value)
    document.addEventListener('click', onDocClick)
  else
    document.removeEventListener('click', onDocClick)
}
function close() {
  open.value = false
  document.removeEventListener('click', onDocClick)
}
onBeforeUnmount(() => document.removeEventListener('click', onDocClick))
</script>

<template>
  <li class="k-row gh-row" :class="{ 'is-fresh': fresh }" :data-testid="testId" @keydown.esc="close">
    <span class="gh-kind label" aria-hidden="true">{{ item.type === 'pr' ? 'PR' : 'Issue' }}</span>
    <div class="min-w-0">
      <div class="k-row__title">
        <a class="gh-title" :href="item.url" target="_blank" rel="noopener noreferrer">{{ item.title }}</a>
      </div>
      <div class="k-row__meta">
        <span class="mono-small">{{ item.repo }}#{{ item.number }}</span>
        <span>@{{ item.author }}</span>
        <span>{{ formatRelativeThenDate(item.updatedAt) }}</span>
      </div>
    </div>
    <div class="k-row__aside">
      <span v-if="ci" class="k-pill" :class="`k-pill--${ci.tone}`" data-testid="github-ci">{{ ci.text }}</span>
      <span v-if="review" class="k-pill" :class="`k-pill--${review.tone}`" data-testid="github-review">{{ review.text }}</span>
      <div class="gh-menu-root" :class="{ 'is-open': open }" :data-menu-root="item.id">
        <button
          type="button"
          class="k-btn k-btn--ghost k-btn--icon k-btn--sm"
          aria-haspopup="menu"
          :aria-expanded="open"
          :aria-label="`More actions for ${item.repo}#${item.number}`"
          data-testid="github-row-menu"
          @click="toggle"
        >
          …
        </button>
        <div v-if="open" class="gh-menu" role="menu" :aria-label="`Actions for ${item.repo}#${item.number}`">
          <a class="gh-menu__item" role="menuitem" :href="item.url" target="_blank" rel="noopener noreferrer" @click="close">Open on GitHub</a>
          <button type="button" class="gh-menu__item" role="menuitem" data-testid="github-row-exclude" @click="close(); emit('exclude', item.repo)">
            Exclude {{ item.repo }}
          </button>
        </div>
      </div>
    </div>
  </li>
</template>

<style scoped>
.gh-row { position: relative; grid-template-columns: auto minmax(0, 1fr) auto; }
.gh-kind { color: var(--ink-mute); min-width: 3rem; }
.gh-title { color: var(--ink-soft); font-weight: 400; text-decoration: none; }
.gh-title::after { content: ''; position: absolute; inset: 0; border-radius: var(--radius-md); }
.gh-title:focus-visible { outline: none; }
.gh-title:focus-visible::after { outline: 2px solid var(--focus); outline-offset: -2px; }
.is-fresh .gh-title { color: var(--ink); font-weight: 500; }
.gh-menu-root { position: relative; z-index: 1; }
.gh-menu-root.is-open { z-index: 10; }
.gh-menu { position: absolute; right: 0; top: calc(100% + var(--space-4)); z-index: 20; min-width: 224px; max-height: 60vh; overflow-y: auto; display: flex; flex-direction: column; padding: var(--space-4); border: 1px solid var(--line-strong); border-radius: var(--radius-md); background: var(--surface-2); box-shadow: var(--shadow-overlay); }
.gh-menu__item { display: flex; align-items: center; min-height: var(--size-control); height: auto; padding: var(--space-4) var(--space-8); border: 0; border-radius: var(--radius-sm); background: none; color: var(--ink); font: inherit; font-weight: 500; text-align: left; text-decoration: none; cursor: pointer; white-space: normal; overflow-wrap: anywhere; }
.gh-menu__item:hover { background: var(--surface-3); }
@media (max-width: 720px) {
  .gh-row { grid-template-columns: auto minmax(0, 1fr); }
  .gh-row .k-row__aside { grid-column: 2; flex-wrap: wrap; }
}
</style>
