<script setup lang="ts">
import { computed, ref } from 'vue'
import { formatErrorState } from '../utils/format'

const org = import.meta.env.VITE_GITHUB_ORG ?? ''
const loginLink = ref<HTMLAnchorElement | null>(null)

// OAuth failures redirect back with ?error=<code>; reuse the shared label for
// known states, generic copy otherwise so we never leak raw codes to the user.
const errorMessage = computed(() => {
  const code = new URLSearchParams(window.location.search).get('error')
  if (!code)
    return ''
  return code === 'auth_failed' ? formatErrorState('auth_failed') : 'Login failed. Please try again.'
})

function focusLogin() {
  loginLink.value?.focus()
}

defineExpose({ focusLogin })
</script>

<template>
  <main class="min-h-dvh flex items-center justify-center bg-app">
    <div class="flex flex-col items-center gap-6 p-10 rounded-2xl border border-line bg-card shadow-lg max-w-sm w-full">
      <h1 class="text-2xl font-semibold text-fg">
        Claude Agent Dashboard
      </h1>
      <p v-if="org" class="text-sm text-fg-mute text-center">
        Access restricted to members of <strong>{{ org }}</strong>
      </p>
      <p v-if="errorMessage" role="alert" class="text-sm text-danger-text text-center">
        {{ errorMessage }}
      </p>
      <a
        ref="loginLink"
        href="/api/auth/login"
        class="flex items-center gap-2 px-5 py-2.5 rounded-lg bg-raised border border-line text-fg hover:bg-raised transition-colors text-sm font-medium focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-card"
      >
        <svg viewBox="0 0 16 16" class="w-4 h-4 fill-current" aria-hidden="true">
          <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
        </svg>
        Login with GitHub
      </a>
    </div>
  </main>
</template>
