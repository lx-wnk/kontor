<script setup lang="ts">
import { computed, inject, onMounted } from 'vue'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useViewState } from '@/composables/useViewState'
// shortcut: deep import until the cockpit barrel exports it (INT request in the S5 report).
// eslint-disable-next-line boundary/feature-internals
import { useGitHubSummary } from '@/features/cockpit/composables/useGitHubSummary'
import { githubCounts } from './zentrale'

const { repos, loading, error, denied, unconfigured, fetchSummary } = useGitHubSummary()
const { activeView } = useViewState()
const openSettings = inject(OPEN_SETTINGS, undefined)
const counts = computed(() => githubCounts(repos.value))

onMounted(fetchSummary)
</script>

<template>
  <section data-testid="zentrale-github" class="k-card" aria-labelledby="zentrale-github-title">
    <div class="k-card__head">
      <h3 id="zentrale-github-title" class="k-card__title">
        GitHub
      </h3>
    </div>
    <div v-if="unconfigured" class="z-empty">
      <p class="body text-fg-soft">
        Add a GitHub token to see failing checks and review requests here.
      </p>
      <button v-if="openSettings" type="button" class="k-btn k-btn--secondary k-btn--sm" @click="openSettings('github')">
        Configure GitHub
      </button>
    </div>
    <p v-else-if="error || denied" class="k-card__body small text-danger-text" role="alert">
      {{ error || denied }}
    </p>
    <p v-else-if="loading" class="k-card__body small text-fg-mute" role="status">
      Loading GitHub…
    </p>
    <div v-else class="z-links">
      <button type="button" data-testid="zentrale-github-failing" class="z-link-row" @click="activeView = 'github'">
        <span class="flex-1"><span class="mono">{{ counts.failing }}</span> failing {{ counts.failing === 1 ? 'check' : 'checks' }} on your pull requests</span>
        <span aria-hidden="true" class="z-chevron">›</span>
      </button>
      <button type="button" data-testid="zentrale-github-reviews" class="z-link-row" @click="activeView = 'github'">
        <span class="flex-1"><span class="mono">{{ counts.reviews }}</span> review {{ counts.reviews === 1 ? 'request' : 'requests' }}</span>
        <span aria-hidden="true" class="z-chevron">›</span>
      </button>
    </div>
  </section>
</template>
