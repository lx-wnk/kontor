<script setup lang="ts">
import type { ActiveView, CoreView } from '../../composables/useViewState'
import type { NavCount } from '../../utils/navConfig'
import { computed, nextTick, ref, watch } from 'vue'
import { addPage, useWorkspace } from '@/features/workspace'
import { useSidebar } from '../../composables/useSidebar'
import { pageView, useViewState } from '../../composables/useViewState'
import { NAV_GROUPS, NAV_ITEMS, navItemSelector, navItemTestId, viewTitle } from '../../utils/navConfig'
import AppIcon from '../ui/AppIcon.vue'
import NavGroupCaption from './NavGroupCaption.vue'
import NavItem from './NavItem.vue'
import SidebarFooter from './SidebarFooter.vue'

defineProps<{
  navCounts: Partial<Record<CoreView, NavCount>>
  live: boolean
  theme: 'dark' | 'light'
  canInstall: boolean
}>()
const emit = defineEmits<{
  toggleTheme: []
  install: []
  openSettings: []
}>()

const { narrow, expanded, pinned, togglePinned, setHovering, setFocused, collapseAfterSelect, newPageRequests } = useSidebar()
const { activeView, focusAfterNavigation, editAfterNavigation } = useViewState()

const grouped = computed(() =>
  NAV_GROUPS.map(group => ({ group, items: NAV_ITEMS.filter(i => i.group === group) })))

const workspace = useWorkspace()
// Every stored page, the Ops board (stored under the zentrale id) included.
const pages = computed(() => workspace.layout.value.pages)
const creatingPage = ref(false)
const newPageSlot = ref<HTMLElement | null>(null)
const newPageDisabled = computed(() => !workspace.loaded.value || !!workspace.locked.value)

// Unpinned expansion floats above the content instead of widening the rail, so
// hovering the nav never reflows the page behind it.
const floating = computed(() => expanded.value && (!pinned.value || narrow.value))

function onFocusOut(event: FocusEvent): void {
  const next = event.relatedTarget as Node | null
  if (!next || !(event.currentTarget as HTMLElement).contains(next))
    setFocused(false)
}

function selectView(view: ActiveView): void {
  activeView.value = view
  collapseAfterSelect()
}

async function startNewPage(): Promise<void> {
  // The nav button itself is a disabled <button> and never fires 'select', but
  // the hub's launcher reaches here through requestNewPage() regardless of that state.
  if (newPageDisabled.value)
    return
  creatingPage.value = true
  await nextTick()
  newPageSlot.value?.querySelector('input')?.focus()
}

watch(newPageRequests, () => void startNewPage())

async function cancelNewPage(): Promise<void> {
  creatingPage.value = false
  await nextTick()
  newPageSlot.value?.querySelector('button')?.focus()
}

async function createPage(event: KeyboardEvent): Promise<void> {
  const input = event.target as HTMLInputElement
  if (!input.value.trim()) {
    void cancelNewPage()
    return
  }
  const r = addPage(workspace.layout.value, input.value)
  if (!r.ok) {
    input.setCustomValidity(r.reason)
    input.reportValidity()
    return
  }
  if (!await workspace.save(r.value.layout))
    return
  // App.vue's watcher owns focus/edit-mode after navigation — declare the target here
  // rather than racing it with a focus()/editing.value call of our own.
  focusAfterNavigation.value = navItemSelector(pageView(r.value.pageId))
  editAfterNavigation.value = true
  selectView(pageView(r.value.pageId))
  creatingPage.value = false
  // Blur before the input unmounts: a removed input fires no focusout, which would hold the nav open.
  input.blur()
}
</script>

<template>
  <div
    class="relative shrink-0 h-full transition-[width] duration-200 motion-reduce:transition-none"
    :class="pinned && !narrow ? 'w-[232px]' : 'w-[56px]'"
    data-testid="sidebar-rail"
  >
    <nav
      aria-label="Primary"
      class="absolute inset-y-0 left-0 z-30 border-r border-[var(--line)] bg-[var(--surface-1)] flex flex-col pb-3 px-3 overflow-x-hidden transition-[width] duration-200 motion-reduce:transition-none"
      :class="[
        expanded ? 'w-[232px]' : 'w-[56px]',
        floating ? 'shadow-[var(--shadow-overlay)]' : '',
      ]"
      @mouseenter="setHovering(true)"
      @mouseleave="setHovering(false)"
      @focusin="setFocused(true)"
      @focusout="onFocusOut"
    >
      <!-- Fixed height so the two-line title+status text (only readable once
           expanded) never grows the block and drops every item below it. -->
      <div class="flex items-center gap-2 h-12 shrink-0" data-testid="sidebar-brand">
        <img src="/icon.svg" alt="" class="w-7 h-7 rounded-lg shrink-0 ml-0.5">
        <div
          class="min-w-0 flex flex-col transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >
          <span class="heading text-[var(--ink)] truncate leading-tight">Kontor</span>
          <span class="flex items-center gap-1 small text-[var(--ink-mute)] whitespace-nowrap" role="status">
            <i class="k-dot" :class="live ? 'k-dot--working' : 'k-dot--waiting'" aria-hidden="true" />
            {{ live ? 'Live · all systems normal' : 'Reconnecting…' }}
          </span>
        </div>
        <button
          type="button"
          data-testid="sidebar-pin"
          class="k-btn k-btn--ghost k-btn--icon ml-auto max-[800px]:hidden transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0'"
          :aria-expanded="pinned"
          :aria-label="pinned ? 'Unpin sidebar' : 'Pin sidebar open'"
          @click="togglePinned"
        >
          <AppIcon name="panel" />
        </button>
      </div>

      <div class="flex-1 flex flex-col gap-0.5 overflow-y-auto overflow-x-hidden -mx-3 px-3 min-h-0" data-testid="nav-items">
        <div
          v-for="(g, gi) in grouped"
          :key="g.group"
          class="flex flex-col gap-0.5"
          :class="{ 'mt-auto': gi === grouped.length - 1 }"
        >
          <!-- One box of a fixed height in both states. The heading used to
               render only when expanded, so hovering inserted three rows and
               pushed every nav item down by a different amount per group —
               you aimed at an icon and clicked whatever slid under the cursor. -->
          <NavGroupCaption :label="g.group" :show-divider="gi > 0" :expanded="expanded" />
          <NavItem
            v-for="item in g.items"
            :key="item.view"
            :data-testid="navItemTestId(item.view)"
            :icon="item.icon"
            :label="item.label"
            :active="activeView === item.view"
            :expanded="expanded"
            @select="selectView(item.view)"
          >
            <template v-if="(navCounts[item.view]?.n ?? 0) > 0 && (expanded || navCounts[item.view]!.tone === 'signal')" #badge>
              <span
                :data-testid="`nav-count-${item.view}`"
                class="k-count"
                :class="{ 'k-count--signal': navCounts[item.view]!.tone === 'signal' }"
              >{{ navCounts[item.view]!.n }}</span>
            </template>
          </NavItem>
        </div>

        <div class="flex flex-col gap-0.5" data-testid="nav-pages">
          <NavGroupCaption label="Pages" :show-divider="true" :expanded="expanded" />
          <NavItem
            v-for="p in pages"
            :key="p.id"
            :data-testid="navItemTestId(pageView(p.id))"
            icon="layout"
            :label="viewTitle(pageView(p.id), pages)"
            :active="activeView === pageView(p.id)"
            :expanded="expanded"
            @select="selectView(pageView(p.id))"
          />
          <!-- The input takes the button's place in the same box, so no row moves. -->
          <div
            ref="newPageSlot"
            data-testid="nav-new-page-slot"
            class="h-8 shrink-0"
          >
            <div v-if="creatingPage" class="flex h-full items-center gap-3 px-2.5">
              <span class="text-[1rem] w-5 shrink-0 text-center text-fg-mute" aria-hidden="true">+</span>
              <input
                data-testid="nav-new-page-input"
                aria-label="New page title"
                placeholder="Page title"
                class="k-input min-w-0 flex-1"
                @input="($event.target as HTMLInputElement).setCustomValidity('')"
                @keydown.enter.prevent="createPage"
                @keydown.esc.prevent="cancelNewPage"
                @blur="creatingPage = false"
              >
            </div>
            <NavItem
              v-else
              data-testid="nav-new-page"
              icon="plus"
              label="New page"
              quiet
              :active="false"
              :expanded="expanded"
              :disabled="newPageDisabled"
              @select="startNewPage"
            />
          </div>
        </div>
      </div>

      <SidebarFooter
        :expanded="expanded"
        :theme="theme"
        :can-install="canInstall"
        :history-active="activeView === 'history'"
        @open-history="selectView('history')"
        @toggle-theme="emit('toggleTheme')"
        @install="emit('install')"
        @open-settings="emit('openSettings')"
      />
    </nav>
  </div>
</template>
