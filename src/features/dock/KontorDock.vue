<script setup lang="ts">
import { useKontorDock } from '@/composables/kontorDock'

const { hide } = useKontorDock()
</script>

<template>
  <aside data-testid="kontor-dock" aria-labelledby="kontor-dock-title" class="w-[400px] max-w-full shrink-0 border-l border-line bg-card p-4 overflow-y-auto">
    <div class="flex items-center gap-2">
      <h2 id="kontor-dock-title" class="text-[0.9375rem] font-semibold text-fg">
        Kontor session
      </h2>
      <button type="button" data-testid="kontor-dock-close" class="k-btn k-btn--ghost ml-auto" @click="hide">
        Close
      </button>
    </div>
    <p class="mt-1 text-[0.8125rem] text-fg-mute">
      Coming in this redesign
    </p>
  </aside>
</template>
