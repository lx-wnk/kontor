<script setup lang="ts">
import type { PermissionItem } from '@/composables/usePendingPermissions'
import type { PermissionDecision } from '@/features/pipeline'
import type { Agent } from '@/types'
import type { FleetFilter } from '@/utils/agentGroup'
import { computed, inject, nextTick, onUnmounted, ref, watch } from 'vue'
import AutoApprovingStrip from '@/components/AutoApprovingStrip.vue'
import ChannelScriptCallout from '@/components/shell/ChannelScriptCallout.vue'
import { fleetFocusKey } from '@/composables/crossLinks'
import { FLEET_KINDS, fleetSessionOpen } from '@/composables/needsYouPlacement'
import { NEEDS_YOU, NEEDS_YOU_LOAD, NEEDS_YOU_UNKNOWN } from '@/composables/openTask'
import { useNow } from '@/composables/useNow'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSpawners } from '@/composables/useSpawners'
import { useViewState } from '@/composables/useViewState'
import { AgentTriageBand, useAgents } from '@/features/agents'
import { CloudStartForm, useCloudAccounts, useCloudSessions, useRemoteCloudSessions } from '@/features/cloud'
import { fleetCounts, fleetMatches, groupAgents, sortAgents } from '@/utils/agentGroup'
import { secondsSince } from '@/utils/format'
import { isTypingTarget } from '@/utils/isTypingTarget'
import FleetChips from './FleetChips.vue'
import FleetDetail from './FleetDetail.vue'
import FleetImportForm from './FleetImportForm.vue'
import FleetListRow from './FleetListRow.vue'
import { accountLabel, agentRow, cloudRows, FLEET_STATUS_LABEL, rowName } from './fleetRows'
import FleetToolbar from './FleetToolbar.vue'
import './fleet.css'

defineProps<{
  bandAgents: Agent[]
  permissionItems: PermissionItem[]
  focusedSessionId: string | null
}>()
const emit = defineEmits<{
  approve: [taskId: string, ids: string[], remember: boolean]
  deny: [taskId: string, ids: string[]]
  decide: [taskId: string, ids: string[], decision: PermissionDecision]
  navigate: [taskId: string]
}>()

// autoStart: false, exactly as App.vue calls it: useAgents holds module-level
// state, so this is the same stream App.vue already started, not a second one.
const { agents, pendingCapabilityDecisions, isLoading: agentsLoading } = useAgents({ autoStart: false })
const needsYou = inject(NEEDS_YOU, computed(() => []))
const load = inject(NEEDS_YOU_LOAD)
const loadState = computed(() => load?.state.value ?? 'loading')
// The strip above reports a failed load itself when it lists something.
const unknown = computed(() => {
  if (loadState.value === 'failed')
    return needsYou.value.some(t => FLEET_KINDS.includes(t.kind)) ? null : NEEDS_YOU_UNKNOWN.failed
  return loadState.value === 'loading' && !needsYou.value.length ? NEEDS_YOU_UNKNOWN.loading : null
})
const { sessions, error: sessionsError, refetch: refetchSessions } = useCloudSessions()
const { accounts, isLoading: accountsLoading, error: accountsError, refetch: refetchAccounts, refresh: refreshAccounts } = useCloudAccounts()
const { accounts: remoteAccounts, loaded: remoteLoaded, error: remoteError, showArchived, refetch: refetchRemote, refresh: refreshRemote } = useRemoteCloudSessions()
const { dashboardSort, dashboardGroup, setDashboardGroup, dashboardProject, dashboardSpawner } = useViewState()
const { spawners } = useSpawners()
const { nowMs } = useNow()

watch(showArchived, () => void refetchRemote())

const rows = computed(() => [
  ...agents.value.map(a => agentRow(a, secondsSince(a.lastActivity, nowMs.value))),
  ...cloudRows(sessions.value, accounts.value, remoteAccounts.value, nowMs.value),
])

const filter = ref<FleetFilter>('all')
const query = ref('')
const chips = ref<InstanceType<typeof FleetChips> | null>(null)

const selectedKey = ref<string | null>(null)
const selected = computed(() => rows.value.find(r => r.key === selectedKey.value) ?? null)
const listEl = ref<HTMLElement | null>(null)

// The hidden list gives the page's scroller nothing to scroll, which resets its position.
const scroller = () => document.getElementById('main-content')
let listScroll = 0
watch(() => !!selected.value, (open) => {
  fleetSessionOpen.value = open
  if (open)
    listScroll = scroller()?.scrollTop ?? 0
}, { immediate: true, flush: 'pre' })
watch(() => !!selected.value, (open) => {
  const el = scroller()
  if (!open && el)
    el.scrollTop = listScroll
}, { flush: 'post' })
onUnmounted(() => (fleetSessionOpen.value = false))

// A cross-link shows its session whatever the saved project and spawner filters say, without rewriting them.
const ignoreSavedFilters = ref(false)

// Whatever ends the selection (remove, the session vanishing) also ends the cross-link bypass.
watch(selected, (row) => {
  if (!row) {
    // The session went away by itself, say because it was stopped: its detail took the focus along.
    if (selectedKey.value)
      void nextTick(() => document.activeElement === document.body && listEl.value?.focus())
    selectedKey.value = null
    ignoreSavedFilters.value = false
  }
})

const preChip = computed(() => {
  const q = query.value.trim().toLowerCase()
  const saved = !(ignoreSavedFilters.value && selected.value)
  return rows.value.filter(r =>
    (!saved || dashboardProject.value === 'all' || r.projectKey === dashboardProject.value)
    && (!saved || dashboardSpawner.value === 'all' || r.spawnerId === dashboardSpawner.value)
    && (!q || [r.project, r.title, r.place, r.offline ? 'offline' : '', r.spawnerName, r.doing, r.searchText].join(' ').toLowerCase().includes(q)),
  )
})
const counts = computed(() => fleetCounts(preChip.value))
const shown = computed(() => sortAgents(preChip.value.filter(r => fleetMatches(filter.value, r)), dashboardSort.value))
const groups = computed(() => groupAgents(shown.value, dashboardGroup.value))
const chipEmptied = computed(() => filter.value !== 'all' && preChip.value.length > 0 && shown.value.length === 0)

async function showAll() {
  filter.value = 'all'
  await nextTick()
  chips.value?.focusAll()
}

const projectOptions = computed(() => [
  { value: 'all', label: 'All projects' },
  ...[...new Map(rows.value.map(r => [r.projectKey, r.projectLabel])).entries()]
    .map(([value, label]) => ({ value, label }))
    .sort((a, b) => a.label.localeCompare(b.label)),
])
const spawnerOptions = computed(() => [
  { value: 'all', label: 'All spawners' },
  ...spawners.value.map(s => ({ value: s.id, label: s.name })),
])

// Before project keys, the stored filter held a raw projectName; migrate it once
// agents are known, and fall back to 'all' rather than an empty list.
let projectMigrated = false
watch(agents, (list: Agent[]) => {
  if (projectMigrated || list.length === 0)
    return
  projectMigrated = true
  const stored = dashboardProject.value
  if (stored === 'all' || rows.value.some(r => r.projectKey === stored))
    return
  const legacy = list.find(a => a.projectName === stored)
  dashboardProject.value = legacy ? (legacy.projectId || legacy.projectName) : 'all'
}, { immediate: true })

function focusRow(key: string) {
  const open = [...document.querySelectorAll<HTMLElement>('[data-testid="fleet-row"]')].find(el => el.dataset.key === key)?.querySelector<HTMLElement>('[data-testid="fleet-row-open"]')
  open?.focus()
  open?.scrollIntoView?.({ block: 'nearest' })
}

function closeDetail() {
  const key = selectedKey.value
  selectedKey.value = null
  ignoreSavedFilters.value = false
  if (key)
    void nextTick(() => shown.value.some(r => r.key === key) ? focusRow(key) : listEl.value?.focus())
}

// Typing in the prompt or a send box keeps its draft: Escape there is not for the page.
function onEscape(e: KeyboardEvent) {
  if (!selected.value || e.defaultPrevented || isTypingTarget(e.target))
    return
  closeDetail()
}

// The removed session's row is gone: put focus on its neighbour, else on the list.
function onRemoved() {
  const list = shown.value
  const i = list.findIndex(r => r.key === selectedKey.value)
  const next = list[i + 1] ?? list[i - 1]
  selectedKey.value = null
  void nextTick(() => next ? focusRow(next.key) : listEl.value?.focus())
}

// A cross-link names a session; show it whatever the chips hide, then let go of the key.
watch([fleetFocusKey, rows], () => {
  const key = fleetFocusKey.value
  if (!key)
    return
  if (rows.value.some(r => r.key === key)) {
    filter.value = 'all'
    query.value = ''
    ignoreSavedFilters.value = true
    selectedKey.value = key
    fleetFocusKey.value = null
  }
  else if (!agentsLoading.value && !accountsLoading.value && remoteLoaded.value) {
    fleetFocusKey.value = null
  }
}, { immediate: true })

const autoApprovingStrip = ref<InstanceType<typeof AutoApprovingStrip> | null>(null)

const formsOpen = ref<'start' | 'import' | null>(null)
function toggleForm(which: 'start' | 'import') {
  formsOpen.value = formsOpen.value === which ? null : which
}

const refreshing = ref(false)
async function refreshAll() {
  if (refreshing.value)
    return
  refreshing.value = true
  try {
    await Promise.all([refreshAccounts(), refetchSessions(), refreshRemote()])
  }
  finally {
    refreshing.value = false
  }
}

// A tracked session whose spawner maps to no known account triggers one cached
// account fetch per spawner; never refresh=1, which only the Refresh button sends.
const checkedSpawnerIds = new Set<string>()
let accountFetchRunning = false
const knownSpawnerIds = computed(() => new Set(accounts.value.flatMap(a => a.spawners.map(s => s.id))))

async function refetchForUnknownSpawners() {
  if (accountFetchRunning || accountsLoading.value)
    return
  const unmapped = sessions.value
    .map(s => s.spawnerId)
    .filter(id => !knownSpawnerIds.value.has(id) && !checkedSpawnerIds.has(id))
  if (unmapped.length === 0)
    return
  accountFetchRunning = true
  unmapped.forEach(id => checkedSpawnerIds.add(id))
  try {
    await refetchAccounts()
  }
  finally {
    accountFetchRunning = false
  }
  await refetchForUnknownSpawners()
}
watch([sessions, accounts, accountsLoading], refetchForUnknownSpawners, { immediate: true })

const { homedir } = useServerConfig()
const CLAUDE_NOT_FOUND = 'Kontor can\'t find the claude CLI. Install Claude Code, or start Kontor once from a terminal.'
// One notice per account: both lists report the same lookup failure, so an error shows once.
const accountNotices = computed(() => {
  const dirs = new Set([...accounts.value.map(a => a.configDir), ...remoteAccounts.value.map(a => a.configDir)])
  return [...dirs].flatMap((dir) => {
    const account = accounts.value.find(a => a.configDir === dir)
    const remote = remoteAccounts.value.find(a => a.configDir === dir)
    const head = { key: dir, label: accountLabel(dir, homedir.value), title: dir || undefined, hint: '', message: '', alert: false }
    // Not signed in: the remote list's own "not signed in" error would only repeat it.
    if (account && !account.ready && !account.error)
      return [{ ...head, hint: account.loginHint }]
    const failed = account?.error ? account : remote?.error ? remote : undefined
    if (failed)
      return [{ ...head, alert: true, message: failed.errorCode === 'claude_not_found' ? CLAUDE_NOT_FOUND : failed.error! }]
    if (remote?.more)
      return [{ ...head, message: 'claude.ai holds more sessions than Kontor read.' }]
    return []
  })
})
</script>

<template>
  <div class="fleet" :class="{ 'has-session': selected }" data-testid="fleet-view" @keydown.esc="onEscape">
    <!-- Hidden, not removed: closing a session finds the filter, the open form and the scroll position as they were. -->
    <!-- Not v-show: that shows the list only after the watcher above has restored its scroll position. -->
    <div :style="selected ? 'display: none' : undefined" class="fleet__main">
      <p v-if="unknown" data-testid="triage-not-clear" class="small text-fg-soft flex flex-wrap items-center gap-3">
        {{ unknown }}
        <button v-if="loadState === 'failed'" type="button" data-testid="triage-retry" class="k-btn k-btn--secondary k-btn--sm" @click="load?.retry()">
          Try again
        </button>
      </p>
      <AgentTriageBand
        :agents="bandAgents"
        :hide-all-clear="needsYou.length > 0 || loadState !== 'ready'"
        :permission-items="permissionItems"
        :capability-decisions="pendingCapabilityDecisions"
        :focused-session-id="focusedSessionId"
        @select="(a: Agent) => selectedKey = a.sessionId"
        @remembered="autoApprovingStrip?.load()"
        @approve="(taskId, ids, remember) => emit('approve', taskId, ids, remember)"
        @deny="(taskId, ids) => emit('deny', taskId, ids)"
        @decide="(taskId, ids, decision) => emit('decide', taskId, ids, decision)"
      />
      <AutoApprovingStrip ref="autoApprovingStrip" />

      <FleetChips ref="chips" v-model="filter" :counts="counts" />
      <FleetToolbar
        v-model:query="query"
        v-model:show-archived="showArchived"
        :spawner="dashboardSpawner"
        :project="dashboardProject"
        :sort-by="dashboardSort"
        :group-by="dashboardGroup"
        :project-options="projectOptions"
        :spawner-options="spawnerOptions"
        :total="rows.length"
        :shown="shown.length"
        :refreshing="refreshing"
        @update:spawner="dashboardSpawner = $event; ignoreSavedFilters = false"
        @update:project="dashboardProject = $event; ignoreSavedFilters = false"
        @update:sort-by="dashboardSort = $event"
        @update:group-by="setDashboardGroup($event)"
        @refresh="refreshAll"
        @new-cloud="toggleForm('start')"
        @import-link="toggleForm('import')"
      />

      <p v-if="sessionsError" role="alert" class="text-danger-text text-sm" data-testid="sessions-error">
        Could not load cloud sessions: {{ sessionsError }}
      </p>
      <p v-if="accountsError" role="alert" class="text-danger-text text-sm" data-testid="accounts-error">
        Could not load accounts: {{ accountsError }}
      </p>
      <p v-if="remoteError" role="alert" class="text-danger-text text-sm" data-testid="remote-error">
        Could not list sessions on claude.ai: {{ remoteError }}
      </p>

      <CloudStartForm v-if="formsOpen === 'start'" :spawners="spawners" />
      <FleetImportForm v-else-if="formsOpen === 'import'" :spawners="spawners" />

      <div v-for="n in accountNotices" :key="n.key" class="k-notice k-notice--info" :role="n.alert ? 'alert' : undefined" data-testid="fleet-account-notice">
        <span class="flex-1">
          <span :title="n.title">{{ n.label }}</span>:
          <template v-if="n.hint">not signed in with claude.ai. Run: <code class="mono-small">{{ n.hint }}</code></template>
          <template v-else>{{ n.message }}</template>
        </span>
      </div>
      <div v-if="filter === 'cloud'" class="k-notice k-notice--info" data-testid="fleet-cloud-notice">
        <span class="flex-1">Kontor lists cloud sessions it started or imported, plus the ones claude.ai lists for each signed-in account.</span>
        <button type="button" class="k-btn k-btn--secondary k-btn--sm" @click="toggleForm('import')">
          Import session
        </button>
      </div>

      <div ref="listEl" class="fleet__scroll" tabindex="-1" data-testid="fleet-list">
        <div v-if="chipEmptied" role="status" class="fleet-empty">
          <p class="body text-fg-soft">
            No sessions match this filter.
          </p>
          <button type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="fleet-show-all" @click="showAll">
            Show all
          </button>
        </div>
        <div v-else-if="shown.length === 0" class="k-card fleet-empty" data-testid="empty-state">
          <p class="heading">
            {{ query ? 'No session matches your search' : 'No sessions yet' }}
          </p>
          <p class="body text-fg-soft">
            Start one with New agent or in any terminal.
          </p>
        </div>
        <div v-else class="k-card" style="padding: var(--space-8)">
          <template v-for="g in groups" :key="g.key">
            <h3 v-if="g.label" class="fleet-group" :title="g.derivedFrom">
              <span class="label text-fg-mute">{{ g.label }}</span>
              <span class="small text-fg-mute">{{ g.items.length }}</span>
            </h3>
            <ul class="fleet-rows">
              <FleetListRow v-for="r in g.items" :key="r.key" :row="r" :show-project="g.label === null || dashboardGroup !== 'project'" :selected="r.key === selectedKey" @select="selectedKey = $event" />
            </ul>
          </template>
        </div>
        <ChannelScriptCallout />
      </div>
    </div>
    <nav v-if="selected" class="fleet-switch" aria-label="Sessions" data-testid="fleet-switch">
      <button v-for="r in shown" :key="r.key" type="button" class="fleet-switch__row" :aria-current="r.key === selectedKey || undefined" @click="selectedKey = r.key">
        <span class="body-strong truncate">{{ rowName(r) }}</span>
        <span v-if="r.title" class="small text-fg-mute truncate">{{ r.project }}</span>
        <span class="k-pill justify-self-start" :class="`k-pill--${r.status}`">{{ FLEET_STATUS_LABEL[r.status] }}</span>
      </button>
    </nav>
    <FleetDetail v-if="selected" :key="selected.key" :row="selected" @close="closeDetail" @removed="onRemoved" @navigate="emit('navigate', $event)" />
  </div>
</template>
