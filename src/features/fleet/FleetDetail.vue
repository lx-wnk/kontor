<script setup lang="ts">
import type { FleetRow } from './fleetRows'
import { computed, onMounted, ref } from 'vue'
import HookEventList from '@/components/HookEventList.vue'
import TaskList from '@/components/TaskList.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { openNote } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { usePermissionResolve } from '@/composables/usePermissionResolve'
import { toast } from '@/composables/useToast'
import { AgentControls, AgentSessionPane, tasksLabel, useAgents } from '@/features/agents'
import { isCloudUrl } from '@/features/cloud'
import { useNoteRefs } from '@/features/knowhow'
import { COST_UNKNOWN_TITLE, formatCost, formatTokens, formatUptime, totalTokenCount } from '@/utils/format'
import FleetBadges from './FleetBadges.vue'
import FleetCloudActions from './FleetCloudActions.vue'
import { FLEET_STATUS_LABEL, rowName } from './fleetRows'

const props = defineProps<{ row: FleetRow }>()
const emit = defineEmits<{ close: [], navigate: [taskId: string], removed: [] }>()

const heading = ref<HTMLElement | null>(null)
// Opening the page moves focus into it, so keyboard users land on what they chose.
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
  const { row } = props
  const list: Array<{ label: string, value: string, title?: string }> = [
    { label: 'Model', value: row.model },
    { label: 'Running for', value: formatUptime(row.uptime) },
  ]
  if (row.costUnknown)
    list.push({ label: 'Cost', value: '?', title: COST_UNKNOWN_TITLE })
  else if (row.cost !== null)
    list.push({ label: 'Cost', value: formatCost(row.cost) })
  if (row.agent)
    list.push({ label: 'Tokens', value: formatTokens(totalTokenCount(row.agent.tokenUsage)) })
  if (row.remote?.repository)
    list.push({ label: 'Repository', value: row.remote.repository })
  if (row.remote?.repository && row.remote.branch)
    list.push({ label: 'Branch', value: row.remote.branch })
  return list
})

const pane = ref<InstanceType<typeof AgentSessionPane> | null>(null)
const changedFiles = computed(() => pane.value?.changedFiles ?? [])

// Only a narrow page hides the facts; the button that opens them is not shown on a wide one.
const factsOpen = ref(false)
const infoButton = ref<HTMLElement | null>(null)
function onEscape(e: KeyboardEvent) {
  if (!factsOpen.value || e.defaultPrevented)
    return
  e.preventDefault()
  factsOpen.value = false
  infoButton.value?.focus()
}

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
  <!-- Focusable, so Escape still reaches it after a click beside every control. -->
  <section tabindex="-1" class="fleet-session" :aria-label="name" data-testid="fleet-detail" @keydown.esc="onEscape">
    <header class="fleet-session__head">
      <button type="button" class="k-btn k-btn--ghost k-btn--icon" aria-label="Back to all sessions" title="Back to all sessions" data-testid="fleet-detail-close" @click="emit('close')">
        <AppIcon name="arrowLeft" />
      </button>
      <div class="fleet-session__title">
        <h2 ref="heading" tabindex="-1" class="heading" data-testid="fleet-detail-title">
          {{ name }}
        </h2>
        <div class="fleet-badges">
          <span class="k-pill" :class="pillClass" data-testid="fleet-detail-status">{{ FLEET_STATUS_LABEL[row.status] }}</span>
          <FleetBadges :row="row" show-project />
        </div>
      </div>
      <div class="fleet-session__actions">
        <template v-if="row.action?.kind === 'permission'">
          <button type="button" class="k-btn k-btn--secondary" :disabled="busy" data-testid="fleet-detail-deny" @click="resolve('denied')">
            Deny
          </button>
          <button type="button" class="k-btn k-btn--primary" :disabled="busy" data-testid="fleet-detail-allow" @click="resolve('granted')">
            Allow
          </button>
        </template>
        <AgentControls v-if="agent" :agent="agent" />
        <button v-if="agent && isFinished" type="button" class="k-btn k-btn--secondary" data-testid="fleet-detail-dismiss" @click="dismiss">
          Dismiss
        </button>
        <a v-if="canOpenCloud" :href="row.url" target="_blank" rel="noopener" class="k-btn k-btn--secondary" data-testid="fleet-detail-open-cloud">Open in claude.ai</a>
        <button type="button" class="k-btn k-btn--secondary k-btn--icon" aria-label="Ask Kontor session" title="Ask Kontor session" data-testid="fleet-detail-ask" @click="askKontor">
          <AppIcon name="message" />
        </button>
        <button v-if="agent" type="button" class="k-btn k-btn--secondary k-btn--icon" aria-label="Open in window" title="Open in window" data-testid="fleet-detail-window" @click="selectAgent(agent)">
          <AppIcon name="ext" />
        </button>
        <button ref="infoButton" type="button" class="k-btn k-btn--secondary k-btn--icon fleet-session__info" aria-label="Details" title="Details" :aria-expanded="factsOpen" data-testid="fleet-detail-info" @click="factsOpen = !factsOpen">
          <AppIcon name="info" />
        </button>
      </div>
    </header>

    <div class="fleet-session__body">
      <div v-if="agent" class="fleet-session__conv" data-testid="fleet-detail-session">
        <AgentSessionPane ref="pane" :key="agent.pid" :agent="agent" conversation-only @navigate="emit('navigate', $event)" />
      </div>
      <div v-else class="fleet-session__conv fleet-session__cloud">
        <FleetCloudActions :row="row" @removed="emit('removed')" />
      </div>

      <aside class="fleet-session__facts" :class="{ 'is-open': factsOpen }" aria-label="Details">
        <section>
          <h3>Session</h3>
          <dl class="fleet-facts" data-testid="fleet-detail-facts">
            <template v-for="f in facts" :key="f.label">
              <dt>{{ f.label }}</dt>
              <dd class="mono-small" :title="f.title">
                {{ f.value }}
              </dd>
            </template>
          </dl>
        </section>
        <section v-if="agent?.tasks.length" data-testid="fleet-detail-tasks">
          <h3>{{ tasksLabel(agent.tasks) }}</h3>
          <TaskList :tasks="agent.tasks" />
        </section>
        <section v-if="changedFiles.length" data-testid="fleet-detail-files">
          <h3>Changed files</h3>
          <ul class="mono-small">
            <li v-for="f in changedFiles" :key="f" class="truncate" :title="f">
              {{ f.split('/').pop() }}
            </li>
          </ul>
        </section>
        <section data-testid="fleet-detail-knowhow">
          <h3>Know-how</h3>
          <template v-if="notes.length">
            <button v-for="n in notes" :key="n.path" type="button" class="fleet-link" :title="n.path" @click="openNote(n.path)">
              <span class="flex-1 truncate">{{ n.title }}</span>
              <span class="small text-fg-mute">{{ n.kind === 'wrote' ? 'Wrote' : 'Read' }}</span>
            </button>
          </template>
          <p v-else class="small text-fg-mute">
            No notes yet
          </p>
        </section>
        <section v-if="agent?.recentHookEvents?.length">
          <h3>Hook events</h3>
          <HookEventList :events="agent.recentHookEvents" />
        </section>
      </aside>
    </div>
  </section>
</template>
