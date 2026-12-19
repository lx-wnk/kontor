<template>
  <div class="h-dvh flex flex-col bg-app text-fg font-sans">
    <a
      href="#main-content"
      class="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[9999] focus:px-4 focus:py-2 focus:bg-accent focus:text-accent-contrast focus:rounded focus:text-sm focus:font-semibold"
    >Skip to main content</a>

    <div class="flex-1 flex min-h-0">
      <slot name="sidebar" />
      <div class="flex-1 flex flex-col min-w-0">
        <slot name="topbar" />
        <!-- relative: absolutely positioned content (every sr-only) must scroll inside this pane, not stretch the document -->
        <main id="main-content" tabindex="-1" class="relative flex-1 min-h-0 overflow-y-auto" style="scroll-margin-top: 48px">
          <slot />
        </main>
      </div>
      <slot name="dock" />
    </div>

    <slot name="statusbar" />
  </div>
</template>
