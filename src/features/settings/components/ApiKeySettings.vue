<script setup lang="ts">
import type { Component } from 'vue'
import type { SectionId } from '../sections'
import { nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { useUser } from '@/composables/useUser'
import { groupId, groupVisible, resolveSection, SECTIONS } from '../sections'
import '../settings.css'

// Name kept: App.vue mounts this dialog. `section` is a section id or any id the old dialog accepted.
const props = defineProps<{ open: boolean, section?: string }>()
const emit = defineEmits<{ close: [] }>()

const LOADERS: Record<SectionId, () => Promise<{ default: Component }>> = {
  general: () => import('../sections/GeneralSection.vue'),
  agents: () => import('../sections/AgentsSection.vue'),
  integrations: () => import('../sections/IntegrationsSection.vue'),
  access: () => import('../sections/AccessSection.vue'),
  advanced: () => import('../sections/AdvancedSection.vue'),
}

const active = ref<SectionId>('general')
const view = shallowRef<Component | null>(null)
const pane = ref<HTMLElement | null>(null)
const current = ref<string>('')
// A clicked group stays current until the user scrolls, so a short last group can still be reached.
let pin: string | null = null
let pendingGroup: string | undefined

const { authEnabled } = useUser()
const groupsOf = (id: SectionId) => SECTIONS.find(s => s.id === id)!.groups.filter(g => groupVisible(g, authEnabled.value))

async function show(id: SectionId, group?: string) {
  active.value = id
  pendingGroup = group
  view.value = null
  const loaded = await LOADERS[id]()
  if (active.value !== id)
    return
  view.value = loaded.default
  await nextTick()
  if (pane.value)
    pane.value.scrollTop = 0
  if (pendingGroup)
    jump(pendingGroup)
  else
    syncCurrent()
}

function jump(id: string) {
  const el = pane.value?.querySelector<HTMLElement>(`#${id}`)
  if (!el)
    return
  pin = id
  current.value = id
  el.scrollIntoView?.({ block: 'start' })
}

function gotoOldSection(old: string) {
  const t = resolveSection(old)
  void show(t.section, t.group)
}

function syncCurrent() {
  const root = pane.value
  const groups = Array.from(root?.querySelectorAll<HTMLElement>('.set-grp[id]') ?? [])
  if (!root || !groups.length)
    return
  const jumpBar = root.querySelector<HTMLElement>('.set-jump')
  const top = root.getBoundingClientRect().top + (jumpBar?.offsetHeight ?? 0) + 32
  let id = groups[0].id
  for (const g of groups) {
    if (g.getBoundingClientRect().top <= top)
      id = g.id
  }
  if (root.scrollTop > 0 && root.scrollTop + root.clientHeight >= root.scrollHeight - 2)
    id = groups[groups.length - 1].id
  current.value = pin && root.querySelector(`#${pin}`) ? pin : id
}

function unpin() {
  if (pin) {
    pin = null
    syncCurrent()
  }
}

// The groups load one by one, and those above push the one that was asked for away.
// Over once the user does something in the pane.
const grown = typeof ResizeObserver === 'undefined'
  ? undefined
  : new ResizeObserver(() => {
      if (pin)
        jump(pin)
    })
watch(view, async () => {
  await nextTick()
  grown?.disconnect()
  pane.value?.querySelectorAll('.set-grp').forEach(el => grown?.observe(el))
})

// Keeps the active chip inside the horizontally scrolling jump bar.
watch(current, async () => {
  await nextTick()
  const bar = pane.value?.querySelector<HTMLElement>('.set-jump')
  const chip = bar?.querySelector<HTMLElement>('[aria-pressed="true"]')
  if (bar && chip && bar.offsetHeight) {
    const b = bar.getBoundingClientRect()
    const c = chip.getBoundingClientRect()
    if (c.left < b.left || c.right > b.right)
      bar.scrollLeft += c.left - b.left - 16
  }
})

watch(() => props.open, (isOpen) => {
  if (!isOpen)
    return
  const t = resolveSection(props.section)
  void show(t.section, t.group)
}, { immediate: true })

document.addEventListener('wheel', unpin, { passive: true })
document.addEventListener('touchstart', unpin, { passive: true })
onBeforeUnmount(() => {
  grown?.disconnect()
  document.removeEventListener('wheel', unpin)
  document.removeEventListener('touchstart', unpin)
})
</script>

<template>
  <AppModal :open="open" size="auto" labelled-by="settings-title" @close="emit('close')">
    <div class="k-dialog set-dialog">
      <div class="k-dialog__head">
        <h2 id="settings-title" class="k-dialog__title">
          Settings
        </h2>
        <button type="button" class="k-btn k-btn--ghost k-btn--icon" aria-label="Close" data-testid="settings-close" @click="emit('close')">
          <span aria-hidden="true">&times;</span>
        </button>
      </div>
      <div class="k-dialog__body set-body">
        <nav class="k-nav set-nav" aria-label="Settings sections">
          <template v-for="s in SECTIONS" :key="s.id">
            <button
              type="button"
              class="k-nav__item"
              :data-testid="`settings-nav-${s.id}`"
              :aria-current="active === s.id ? 'page' : undefined"
              @click="show(s.id)"
            >
              <AppIcon :name="s.icon" />
              <span>{{ s.label }}</span>
            </button>
            <div v-if="active === s.id" class="set-sub" role="group" :aria-label="`${s.label} groups`">
              <button
                v-for="g in groupsOf(s.id)"
                :key="g"
                type="button"
                class="k-nav__item"
                :aria-current="current === groupId(g) ? 'location' : undefined"
                @click="jump(groupId(g))"
              >
                {{ g }}
              </button>
            </div>
          </template>
          <a
            class="set-report"
            href="https://github.com/lx-wnk/kontor/issues/new/choose"
            target="_blank"
            rel="noopener noreferrer"
          >Report an issue</a>
        </nav>
        <div id="set-pane" ref="pane" class="set-pane" tabindex="-1" data-testid="settings-pane" @pointerdown="grown?.disconnect()" @keydown="grown?.disconnect()" @scroll.passive="syncCurrent">
          <div class="set-jump" role="group" aria-label="Jump to group" data-testid="settings-jump">
            <button
              v-for="g in groupsOf(active)"
              :key="g"
              type="button"
              class="k-chip"
              :aria-pressed="current === groupId(g)"
              @click="jump(groupId(g))"
            >
              {{ g }}
            </button>
          </div>
          <component :is="view" v-if="view" @close="emit('close')" @goto="gotoOldSection" />
          <p v-else class="small muted" role="status">
            Loading…
          </p>
        </div>
      </div>
    </div>
  </AppModal>
</template>
