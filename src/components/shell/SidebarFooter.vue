<script setup lang="ts">
defineProps<{
  expanded: boolean
  theme: 'dark' | 'light'
  canInstall: boolean
  historyActive: boolean
}>()
defineEmits<{
  openHistory: []
  toggleTheme: []
  install: []
  openSettings: []
}>()
</script>

<template>
  <div class="mt-auto border-t border-line pt-2 flex flex-col gap-2">
    <button
      v-if="canInstall"
      type="button"
      data-testid="footer-install"
      class="flex items-center gap-3 w-full overflow-hidden rounded-lg px-2.5 min-h-[36px] text-[0.75rem] text-fg-mute hover:text-fg hover:bg-raised transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-card"
      :title="!expanded ? 'Install PWA' : undefined"
      @click="$emit('install')"
    >
      <span class="w-5 shrink-0 text-center" aria-hidden="true">⬇</span>
      <span
        class="whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
        :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
      >Install PWA</span>
    </button>
    <!-- One column in both states. Laying these three out in a row when
         expanded made the footer ~80px shorter, and the last nav group is
         bottom-anchored (mt-auto), so every Insights item slid that far up the
         moment the panel opened — under a pointer already travelling toward it. -->
    <div data-testid="footer-actions" class="flex flex-col items-stretch gap-1">
      <button
        type="button"
        data-testid="footer-sessions"
        class="flex items-center gap-3 w-full overflow-hidden rounded-lg px-2.5 min-h-[36px] text-[0.75rem] text-fg-mute hover:text-fg hover:bg-raised transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-card"
        :title="!expanded ? 'History' : undefined"
        :aria-current="historyActive ? 'page' : undefined"
        @click="$emit('openHistory')"
      >
        <span class="w-5 shrink-0 text-center" aria-hidden="true">🕘</span>
        <span
          class="whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >History</span>
      </button>
      <button
        type="button"
        data-testid="footer-settings"
        class="flex items-center gap-3 w-full overflow-hidden rounded-lg px-2.5 min-h-[36px] text-[0.75rem] text-fg-mute hover:text-fg hover:bg-raised transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-card"
        :title="!expanded ? 'Settings' : undefined"
        @click="$emit('openSettings')"
      >
        <span class="w-5 shrink-0 text-center" aria-hidden="true">⚙</span>
        <span
          class="whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >Settings</span>
      </button>
      <button
        type="button"
        data-testid="footer-theme"
        class="flex items-center gap-3 w-full overflow-hidden rounded-lg px-2.5 min-h-[36px] text-[0.75rem] text-fg-mute hover:text-fg hover:bg-raised transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-card"
        :aria-label="theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'"
        :title="!expanded ? (theme === 'dark' ? 'Light mode' : 'Dark mode') : undefined"
        @click="$emit('toggleTheme')"
      >
        <span class="w-5 shrink-0 text-center" aria-hidden="true">{{ theme === 'dark' ? '☀' : '🌙' }}</span>
        <span
          class="whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >{{ theme === 'dark' ? 'Light mode' : 'Dark mode' }}</span>
      </button>
    </div>
  </div>
</template>
