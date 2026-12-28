<script setup lang="ts">
import { useKontorDock } from '@/composables/kontorDock'

/** `covered`: the `cover` slot takes the page's place. The page keeps its size and scroll position, unseen. */
defineProps<{ covered?: boolean }>()

const { width: dockWidth } = useKontorDock()
</script>

<template>
  <div class="h-dvh flex flex-col bg-[var(--bg)] text-[var(--ink)] font-sans">
    <a
      href="#main-content"
      class="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[9999] focus:px-4 focus:py-2 focus:bg-accent focus:text-accent-contrast focus:rounded focus:text-sm focus:font-semibold"
    >Skip to main content</a>

    <div class="relative flex-1 flex min-h-0">
      <slot name="sidebar" />
      <div class="flex-1 flex flex-col min-w-0">
        <slot name="topbar" />
        <!-- relative: absolutely positioned content (every sr-only) must scroll inside this pane, not stretch the document -->
        <div class="relative flex-1 flex flex-col min-h-0">
          <main :id="covered ? undefined : 'main-content'" tabindex="-1" class="relative flex-1 min-h-0 overflow-y-auto" :class="{ invisible: covered }" style="scroll-margin-top: 48px">
            <slot />
          </main>
          <main v-if="covered" id="main-content" tabindex="-1" class="absolute inset-0 overflow-y-auto">
            <slot name="cover" />
          </main>
        </div>
      </div>
      <!-- Only shown while the slot holds an element: a closed dock renders a comment node. -->
      <div class="shell-dock" data-testid="shell-dock" :style="{ '--dock-w': `${dockWidth}px` }">
        <slot name="dock" />
      </div>
    </div>

    <slot name="statusbar" />
  </div>
</template>

<style scoped>
.shell-dock { display: none; }
.shell-dock:has(> *) {
  display: flex;
  flex-direction: column;
  flex: none;
  width: min(var(--dock-w), 60vw);
  min-width: 0;
  min-height: 0;
  background: var(--surface-1);
  border-left: 1px solid var(--line);
}
/* Below 1180px the dock floats over the content instead of squeezing it. */
@media (max-width: 1180px) {
  .shell-dock:has(> *) {
    position: absolute;
    z-index: 40;
    top: 0;
    right: 0;
    bottom: 0;
    width: min(var(--dock-w), 100vw);
    box-shadow: var(--shadow-overlay);
  }
}
@media (max-width: 600px) {
  .shell-dock:has(> *) { width: 100vw; }
}
</style>
