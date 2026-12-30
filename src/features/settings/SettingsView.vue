<script setup lang="ts">
import type { Component } from 'vue'
import type { SectionId } from './sections'
import { computed, nextTick, provide, ref, shallowReactive, watch } from 'vue'
import { useUser } from '@/composables/useUser'
import { CURRENT_GROUP, groupId, groupMatches, groupVisible, resolveSection, SECTIONS } from './sections'
import './settings.css'

// A new object opens its section again, even the same one.
const props = defineProps<{ target: { section?: string } }>()
const emit = defineEmits<{ close: [] }>()

const LOADERS: Record<SectionId, () => Promise<{ default: Component }>> = {
  general: () => import('./sections/GeneralSection.vue'),
  agents: () => import('./sections/AgentsSection.vue'),
  integrations: () => import('./sections/IntegrationsSection.vue'),
  access: () => import('./sections/AccessSection.vue'),
  advanced: () => import('./sections/AdvancedSection.vue'),
}

const { authEnabled, isAdmin } = useUser()

const active = ref<SectionId>('general')
const current = ref('')
// Every section opened so far stays mounted, with what was typed there; its groups hide themselves.
const views = shallowReactive<Partial<Record<SectionId, Component>>>({})
const failed = ref(false)
const pane = ref<HTMLElement | null>(null)
const nav = ref<HTMLElement | null>(null)
const query = ref('')
provide(CURRENT_GROUP, current)

const found = computed(() => SECTIONS
  .map(s => ({ ...s, groups: s.groups.filter(g => groupVisible(g, authEnabled.value) && groupMatches(s.label, g, query.value)) }))
  .filter(s => s.groups.length > 0))

async function show(section: SectionId, group = groupId(SECTIONS.find(s => s.id === section)!.groups[0])) {
  current.value = group
  active.value = section
  failed.value = false
  if (!views[section]) {
    try {
      views[section] = (await LOADERS[section]()).default
    }
    catch {
      failed.value = active.value === section
    }
  }
  await nextTick()
  if (pane.value)
    pane.value.scrollTop = 0
  // On a phone the list is one row that scrolls sideways.
  nav.value?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}

function open(id?: string) {
  const t = resolveSection(id)
  void show(t.section, t.group)
}

function openFirstFound() {
  const s = found.value[0]
  if (query.value.trim() && s)
    void show(s.id, groupId(s.groups[0]))
}

watch(() => props.target, t => open(t.section), { immediate: true })
</script>

<template>
  <div class="set-view" data-testid="settings-view">
    <nav ref="nav" class="k-nav set-nav" aria-label="Settings sections">
      <input
        v-model="query"
        type="search"
        class="k-input set-search"
        placeholder="Search settings"
        aria-label="Search settings"
        data-testid="settings-search"
        @keydown.enter="openFirstFound"
      >
      <template v-for="s in found" :key="s.id">
        <h2 :id="`set-nav-${s.id}`" class="k-nav__group">
          {{ s.label }}
        </h2>
        <div class="set-nav__list" role="group" :aria-labelledby="`set-nav-${s.id}`">
          <button
            v-for="g in s.groups"
            :key="g"
            type="button"
            class="k-nav__item"
            :data-testid="`settings-nav-${groupId(g).slice(2)}`"
            :aria-current="current === groupId(g) ? 'page' : undefined"
            @click="show(s.id, groupId(g))"
          >
            {{ g }}
          </button>
        </div>
      </template>
      <p v-if="found.length === 0" class="small muted set-none" role="status">
        No setting found.
      </p>
      <a
        class="set-report"
        href="https://github.com/lx-wnk/kontor/issues/new/choose"
        target="_blank"
        rel="noopener noreferrer"
      >Report an issue</a>
    </nav>
    <div ref="pane" class="set-pane" data-testid="settings-pane">
      <div class="set-page">
        <p v-if="!isAdmin" class="k-notice k-notice--info" data-testid="settings-no-admin">
          You do not have the admin role. You can look at spawners, grants, applications, plugins and server settings, but only an admin can change them.
        </p>
        <component :is="v" v-for="(v, id) in views" :key="id" @close="emit('close')" @goto="open" />
        <p v-if="failed" class="k-notice k-notice--danger" role="alert">
          This page could not be loaded. Reload Kontor and try again.
        </p>
        <p v-else-if="!views[active]" class="small muted" role="status">
          Loading…
        </p>
      </div>
    </div>
  </div>
</template>
