<script setup lang="ts">
import AppIcon from '../ui/AppIcon.vue'

defineProps<{
  expanded: boolean
  theme: 'dark' | 'light'
  canInstall: boolean
  historyActive: boolean
  settingsActive: boolean
}>()
defineEmits<{
  openHistory: []
  toggleTheme: []
  install: []
  openSettings: []
}>()
</script>

<template>
  <div class="mt-auto border-t border-[var(--line)] pt-2 flex flex-col gap-2">
    <button
      v-if="canInstall"
      type="button"
      data-testid="footer-install"
      class="k-nav__item w-full"
      :title="!expanded ? 'Install PWA' : undefined"
      @click="$emit('install')"
    >
      <AppIcon name="download" />
      <span
        class="min-w-0 overflow-hidden whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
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
        class="k-nav__item w-full"
        :title="!expanded ? 'History' : undefined"
        :aria-current="historyActive ? 'page' : undefined"
        @click="$emit('openHistory')"
      >
        <AppIcon name="history" />
        <span
          class="min-w-0 overflow-hidden whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >History</span>
      </button>
      <button
        type="button"
        data-testid="footer-settings"
        class="k-nav__item w-full"
        :title="!expanded ? 'Settings' : undefined"
        :aria-current="settingsActive ? 'page' : undefined"
        @click="$emit('openSettings')"
      >
        <AppIcon name="gear" />
        <span
          class="min-w-0 overflow-hidden whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >Settings</span>
      </button>
      <button
        type="button"
        data-testid="footer-theme"
        class="k-nav__item w-full"
        :aria-label="theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'"
        :title="!expanded ? (theme === 'dark' ? 'Light mode' : 'Dark mode') : undefined"
        @click="$emit('toggleTheme')"
      >
        <AppIcon :name="theme === 'dark' ? 'sun' : 'moon'" />
        <span
          class="min-w-0 overflow-hidden whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
          :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
        >{{ theme === 'dark' ? 'Light mode' : 'Dark mode' }}</span>
      </button>
    </div>
  </div>
</template>
