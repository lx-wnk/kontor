<script setup lang="ts">
import type { FleetRow } from './fleetRows'
import { computed, onMounted, ref } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { openNote } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { usePermissionResolve } from '@/composables/usePermissionResolve'
import { toast } from '@/composables/useToast'
import { AgentControls, AgentSessionPane, useAgents } from '@/features/agents'
import { isCloudUrl } from '@/features/cloud'
import { useNoteRefs } from '@/features/knowhow'
import { formatCost, formatUptime } from '@/utils/format'
import FleetBadges from './FleetBadges.vue'
import FleetCloudActions from './FleetCloudActions.vue'
import { FLEET_STATUS_LABEL, rowName } from './fleetRows'

const props = defineProps<{ row: FleetRow }>()
const emit = defineEmits<{ close: [], navigate: [taskId: string], removed: [] }>()

const heading = ref<HTMLElement | null>(null)
// Opening the panel moves focus into it, so keyboard users land on what they chose.
onMounted(() => heading.value?.focus())

const { bySession } = useNoteRefs()
const dock = useKontorDock()
const { resolving, resolveAgent } = usePermissionResolve()
const { dismissAgent, selectAgent } = useAgents({ autoStart: false })

const name = computed(() => rowName(props.row))
const pillClass = computed(() => `k-pill--${props.row.status}`)
const agent = computed(() => props.row.agent)
const busy = computed(() => Boolean(agent.value && resolving.value[agent.value.sessionId]))
const canOpenCloud = computed(() => Boolean(props.row.url && isCloudUrl(props.row.url)))

// Newest first per note, so a note an agent read and later wrote shows once, as written.
const notes = computed(() => {
  const seen = new Map<string, 'read' | 'wrote'>()
  for (const ref of bySession.value.get(props.row.key) ?? []) {
    if (!seen.has(ref.path))
      seen.set(ref.path, ref.kind)
  }
  return [...seen].map(([path, kind]) => ({ path, kind, title: path.split('/').pop() ?? path }))
})

const facts = computed(() => {
  const list: Array<[string, string]> = [['Model', props.row.model], ['Running for', formatUptime(props.row.uptime)]]
  if (props.row.costUnknown)
    list.splice(1, 0, ['Cost', '?'])
  else if (props.row.cost !== null)
    list.splice(1, 0, ['Cost', formatCost(props.row.cost)])
  if (props.row.remote?.repository)
    list.push(['Repository', props.row.remote.branch ? `${props.row.remote.repository} · ${props.row.remote.branch}` : props.row.remote.repository])
  return list
})

function askKontor() {
  dock.attach({ kind: 'agent', id: props.row.key, label: props.row.title ? `${props.row.project} · ${props.row.title}` : props.row.project }, { open: true })
}

async function resolve(outcome: 'granted' | 'denied') {
  if (!agent.value)
    return
  const err = await resolveAgent(agent.value, outcome, false)
  if (err)
    toast.error(err)
}

const isFinished = computed(() => agent.value?.status === 'finished')

async function dismiss() {
  if (!agent.value)
    return
  const pid = agent.value.pid
  try {
    await fetch(`/api/agents/${pid}/channel`, { method: 'DELETE', credentials: 'same-origin' })
  }
  catch {
    // best-effort: the next SSE frame still reflects server truth
  }
  dismissAgent(pid)
  emit('close')
}
</script>

<template>
  <aside class="fleet-detail" aria-label="Session details" data-testid="fleet-detail">
    <div class="fleet-detail__head">
      <span class="k-pill" :class="pillClass" data-testid="fleet-detail-status">{{ FLEET_STATUS_LABEL[row.status] }}</span>
      <span class="flex-1" />
      <button type="button" class="k-btn k-btn--ghost k-btn--icon" aria-label="Close details" data-testid="fleet-detail-close" @click="emit('close')">
        ✕
      </button>
    </div>
    <h2 ref="heading" tabindex="-1" class="title" data-testid="fleet-detail-title">
      {{ name }}
    </h2>
    <div class="fleet-badges">
      <FleetBadges :row="row" show-project />
    </div>

    <dl class="fleet-facts" data-testid="fleet-detail-facts">
      <div v-for="[k, v] in facts" :key="k">
        <dt class="small text-fg-mute">
          {{ k }}
        </dt>
        <dd class="mono-small">
          {{ v }}
        </dd>
      </div>
    </dl>

    <div class="flex flex-col gap-2" data-testid="fleet-detail-knowhow">
      <h3 class="label text-fg-mute">
        Know-how
      </h3>
      <div v-if="notes.length" class="fleet-links">
        <button v-for="n in notes" :key="n.path" type="button" class="fleet-link" :title="n.path" @click="openNote(n.path)">
          <span class="flex-1 truncate">{{ n.title }}</span>
          <span class="small text-fg-mute">{{ n.kind === 'wrote' ? 'Wrote' : 'Read' }}</span>
        </button>
      </div>
      <p v-else class="small text-fg-mute">
        No notes yet
      </p>
    </div>

    <div class="fleet-detail__actions">
      <template v-if="row.action?.kind === 'permission'">
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" data-testid="fleet-detail-deny" @click="resolve('denied')">
          Deny
        </button>
        <button type="button" class="k-btn k-btn--secondary" :disabled="busy" data-testid="fleet-detail-allow" @click="resolve('granted')">
          Allow
        </button>
      </template>
      <a v-if="canOpenCloud" :href="row.url" target="_blank" rel="noopener" class="k-btn k-btn--secondary" data-testid="fleet-detail-open-cloud">Open in claude.ai</a>
      <button type="button" class="k-btn k-btn--ghost" data-testid="fleet-detail-ask" @click="askKontor">
        Ask Kontor session
      </button>
      <button v-if="agent" type="button" class="k-btn k-btn--ghost" data-testid="fleet-detail-window" @click="selectAgent(agent)">
        <AppIcon name="ext" />Open in window
      </button>
      <AgentControls v-if="agent" :agent="agent" />
      <button v-if="agent && isFinished" type="button" class="k-btn k-btn--ghost" data-testid="fleet-detail-dismiss" @click="dismiss">
        Dismiss
      </button>
    </div>

    <div v-if="agent" class="fleet-session" data-testid="fleet-detail-session">
      <AgentSessionPane :key="agent.pid" :agent="agent" @navigate="emit('navigate', $event)" />
    </div>
    <FleetCloudActions v-else :row="row" @removed="emit('removed')" />
  </aside>
</template>
