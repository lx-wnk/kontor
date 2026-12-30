<script setup lang="ts">
import type { Agent, PipelineTask } from './types'
import type { NextThing } from '@/features/mission'
import type { JiraTicket } from '@/features/tickets'
import { computed, defineAsyncComponent, nextTick, onMounted, onUnmounted, provide, ref, shallowRef, watch, watchEffect } from 'vue'
import { useAgents } from '@/features/agents/composables/useAgents'
import { findOrFetchTask, useTasks } from '@/features/pipeline/composables/useTasks'
import LoginPage from './components/LoginPage.vue'
import ServerReconnectOverlay from './components/ServerReconnectOverlay.vue'
import AppShell from './components/shell/AppShell.vue'
import AppSidebar from './components/shell/AppSidebar.vue'
import AppStatusBar from './components/shell/AppStatusBar.vue'
import AppTopbar from './components/shell/AppTopbar.vue'
import PageLoadError from './components/shell/PageLoadError.vue'
import SkeletonCard from './components/shell/SkeletonCard.vue'
import SpotlightSearch from './components/SpotlightSearch.vue'
import ToastHost from './components/ToastHost.vue'
import AppIcon from './components/ui/AppIcon.vue'
import AppModal from './components/ui/AppModal.vue'
import AppModalHeader from './components/ui/AppModalHeader.vue'
import { fleetFocusKey, noteFocusPath } from './composables/crossLinks'
import { useKontorDock } from './composables/kontorDock'
import { bandAgents, fleetSessionOpen, needsYouPlacement, triageKeysActive, triageListFor } from './composables/needsYouPlacement'
import { AGENT_INJECTED, FINISHED, NEEDS_YOU, NEEDS_YOU_FOCUS, NEEDS_YOU_LOAD, NEEDS_YOU_QUEUES, OPEN_SETTINGS, OPEN_TASK, PAGE_COVERED, PENDING_PERMISSIONS } from './composables/openTask'
import { requestPrimary } from './composables/primaryAction'
import { leaveSafeStart, safeStart } from './composables/safeStart'
import { reconnectSse } from './composables/sseConnection'
import { useInstallPrompt } from './composables/useInstallPrompt'
import { useOnboarding } from './composables/useOnboarding'
import { startPairing } from './composables/usePairing'
import { followPendingMails, usePendingMails } from './composables/usePendingMails'
import { usePendingPermissions } from './composables/usePendingPermissions'
import { usePermissionResolve } from './composables/usePermissionResolve'
import { useServerConfig } from './composables/useServerConfig'
import { useSidebar } from './composables/useSidebar'
import { useTheme } from './composables/useTheme'
import { toast } from './composables/useToast'
import { useTodayCost } from './composables/useTodayCost'
import { useUsage } from './composables/useUsage'
import { useUser } from './composables/useUser'
import { pageIdOf, resolveView, useViewState } from './composables/useViewState'
import { agentOutcome, markOutcomeSeen, markSeen, NeedsYouQueue, rankNextThings, useAttentionMarks, useNeedsYouTriage, visibleNextThings } from './features/mission'
import { offerHooksUpdate, useSettingChanges, useUpdate } from './features/settings'
import { failedWidgets, HUB_WIDGET, useOwnTiles, useWorkspace, watchExternalChanges, ZENTRALE_PAGE_ID } from './features/workspace'
import { isOwnWindow } from './utils/desktopShell'
import { formatCost } from './utils/format'
import { isTypingTarget } from './utils/isTypingTarget'
import { viewForDigit, viewTitle } from './utils/navConfig'
import { OPEN_EVENT, openKeyFromUrl, openPlaceOf, parseOpenKey, takeOpenKey } from './utils/openTarget'
import { openTaskCount } from './utils/stageLabels'
import { SW_MSG_OPEN } from './utils/swConstants'

const DIGIT_RE = /^[1-9]$/

// PERF-BUNDLE1: AgentModal is only ever rendered on agent selection — split into its own chunk
const AgentModal = defineAsyncComponent(() => import('@/features/agents/components/AgentModal.vue'))
// F-PERF-019: top-level heavy views loaded on demand — each becomes its own chunk
// A failed chunk stays failed until a reload: defineAsyncComponent caches the rejection.
const workspaceChunkFailed = ref(false)
const WorkspacePage = defineAsyncComponent({
  loader: () => import('@/features/workspace/components/WorkspacePage.vue').catch((err) => {
    workspaceChunkFailed.value = true
    throw err
  }),
  errorComponent: PageLoadError,
})
// Every view and the dock load on demand: a static import keeps a view's whole
// subtree in the entry chunk, which has a size budget CI enforces.
const ZentraleView = defineAsyncComponent(() => import('@/features/zentrale/ZentraleView.vue'))
const FleetView = defineAsyncComponent(() => import('@/features/fleet/FleetView.vue'))
const KnowHowView = defineAsyncComponent(() => import('@/features/knowhow/KnowHowView.vue'))
const GitHubView = defineAsyncComponent(() => import('@/features/github/GitHubView.vue'))
const TicketsView = defineAsyncComponent(() => import('@/features/tickets/TicketsView.vue'))
const HistoryView = defineAsyncComponent(() => import('@/features/history/HistoryView.vue'))
const KontorDock = defineAsyncComponent(() => import('@/features/dock/KontorDock.vue'))
const NavCountsSource = defineAsyncComponent(() => import('./components/shell/NavCountsSource.vue'))
const InsightsView = defineAsyncComponent(() => import('@/features/insights/components/InsightsView.vue'))
const PipelineBoard = defineAsyncComponent(() => import('@/features/pipeline/components/PipelineBoard.vue'))
const SchedulesView = defineAsyncComponent(() => import('./components/SchedulesView.vue'))
// Heavy modal loaded on demand — split into its own chunk (includes DependencyGraph + StageCostWaterfall).
const TaskModal = defineAsyncComponent(() => import('@/features/pipeline/components/TaskModal.vue'))
// Modal/panel components that drag in marked + dompurify (RefinementChat) and diff (EditGateModal) —
// load on demand so those libs stay out of the first-load entry chunk.
const RefinementChat = defineAsyncComponent(() => import('@/features/pipeline/components/RefinementChat.vue'))
const PlanReviewPanel = defineAsyncComponent(() => import('@/features/pipeline/components/PlanReviewPanel.vue'))
const EditGateModal = defineAsyncComponent(() => import('./components/EditGateModal.vue'))
const BacklogForm = defineAsyncComponent(() => import('@/features/pipeline/components/BacklogForm.vue'))
const SpawnDialog = defineAsyncComponent(() => import('./components/SpawnDialog.vue'))
const OnboardingFlow = defineAsyncComponent(() => import('./components/onboarding/OnboardingFlow.vue'))
// The settings panel and its tabs are the largest module reachable from the entry chunk — load on demand.
const SettingsView = defineAsyncComponent(() => import('@/features/settings/SettingsView.vue'))
const OwnTileReview = defineAsyncComponent(() => import('@/features/workspace/components/OwnTileReview.vue'))
const UpdateDialog = defineAsyncComponent(() => import('@/features/settings/components/UpdateDialog.vue'))
const { dialogOpen: showUpdate } = useUpdate()

const { user, authEnabled, loaded, loadUser } = useUser()
const { loadServerConfig } = useServerConfig()
const { status: onboardingStatus, fetchStatus: fetchOnboardingStatus, visible: showOnboarding, show: showOnboardingFlow, hide: hideOnboardingFlow } = useOnboarding()
const showLogin = computed(() => authEnabled.value && !user.value)
const loginPageRef = ref<InstanceType<typeof LoginPage> | null>(null)
// Move focus to the login control when the auth gate appears (SC 2.4.3)
watch(showLogin, (visible) => {
  if (visible)
    nextTick(() => loginPageRef.value?.focusLogin())
})
const { canInstall, promptInstall } = useInstallPrompt()
const { theme, toggleTheme } = useTheme()

const { activeView, focusAfterNavigation, editAfterNavigation } = useViewState()
const workspace = useWorkspace()
let stopWatching: (() => void) | undefined
onMounted(() => {
  stopWatching = watchExternalChanges()
})
onUnmounted(() => stopWatching?.())
const { handleShortcut: handleSidebarShortcut } = useSidebar()
const { resolveAgent, approveAll } = usePermissionResolve()

onMounted(() => {
  loadUser()
  void loadServerConfig()
})

const { agents, costTrend, attentionAgents, pendingCapabilityDecisions, decisionsState, selectedAgent, isLoading, error, refetch: refetchAgents, selectAgent, selectAgentWhenAvailable, startStream: startAgents } = useAgents({ autoStart: false })
const { tasks, selectedTask, selectTask, isLoading: tasksLoading, error: tasksError, refetch: refetchTasks, startStream: startTasks } = useTasks({ autoStart: false })
// The one usePendingPermissions(tasks) instance — provided below so every
// consumer (the needs-you queue, the title count) reads the same cache.
const pendingPermissions = usePendingPermissions(tasks, agents)
provide(PENDING_PERMISSIONS, pendingPermissions)
const { items: permissionItems, approve: approvePermission, deny: denyPermission, decide: decidePermission } = pendingPermissions
// Today's persisted spend — reuses the shared cost-summary logic so the footer
// and Cost view agree. Distinct from totalCost (cost of agents running now).
const { todayUsd, costUnknown: todayCostUnknown, start: startTodayCost } = useTodayCost()

const { marks, baseline, failed: marksFailed, refetch: refetchMarks, start: startMarks } = useAttentionMarks()
const { mails, state: mailsState, refetch: refetchMails } = usePendingMails()
followPendingMails()
// Ranked once per tick and provided, so every queue and the hub core share one ranking instead of re-ranking per SSE tick.
const ranked = computed(() => rankNextThings(permissionItems.value, tasks.value, agents.value, pendingCapabilityDecisions.value, mails.value))
const listed = computed(() => visibleNextThings(ranked.value, marks.value, baseline.value))
const needsYou = computed(() => listed.value.filter(t => t.kind !== 'finished'))
const fleetBand = computed(() => bandAgents(attentionAgents.value, ranked.value))
watch(
  () => selectedAgent.value && `${selectedAgent.value.sessionId}|${selectedAgent.value.lastActivity}|${agentOutcome(selectedAgent.value)}`,
  () => {
    const a = selectedAgent.value
    if (a)
      seeFinished(t => t.sessionId === a.sessionId || (!!t.taskId && t.taskId === a.pipelineTaskId))
  },
)
watch(() => selectedTask.value?.id, id => id && seeFinished(t => t.taskId === id))
function seeFinished(match: (t: NextThing) => boolean) {
  const item = ranked.value.find(t => t.kind === 'finished' && match(t))
  if (item)
    void markSeen(item.key, item.since)
}
provide(NEEDS_YOU, needsYou)
provide(FINISHED, computed(() => listed.value.filter(t => t.kind === 'finished')))
provide(NEEDS_YOU_LOAD, {
  state: computed(() => {
    if (error.value || tasksError.value || marksFailed.value || decisionsState.value === 'failed' || mailsState.value === 'failed')
      return 'failed'
    return isLoading.value || tasksLoading.value || baseline.value === null || decisionsState.value === 'loading' || mailsState.value === 'loading' ? 'loading' : 'ready'
  }),
  retry: () => {
    reconnectSse()
    void refetchAgents()
    void refetchTasks()
    void refetchMarks()
    void refetchMails()
  },
})
const needsYouCount = computed(() => needsYou.value.length)
// Reported by NavCountsSource, which mounts with the authenticated shell.
const sourceCounts = ref({ fleetTotal: 0, githubFresh: 0 })
const BASE_TITLE = document.title
watchEffect(() => {
  document.title = needsYouCount.value ? `(${needsYouCount.value}) ${BASE_TITLE}` : BASE_TITLE
})

// Start data streams and fetch onboarding status only after auth is confirmed —
// avoids 401 flood while login page is shown (onboarding status is behind the
// same JWT-protected route group).
watch(loaded, (isLoaded) => {
  if (isLoaded && !showLogin.value) {
    void startPairing()
    startAgents()
    startMarks()
    useSettingChanges().start()
    startTasks()
    startTodayCost()
    void offerHooksUpdate()
    // Here, not only when a workspace page mounts: page titles and palette entries are needed on every view.
    void useWorkspace().load()
    fetchOnboardingStatus().then(() => {
      if (onboardingStatus.value && !onboardingStatus.value.completed)
        showOnboardingFlow()
    })
  }
}, { immediate: true })

// Sole owner of post-navigation focus and (default-off) edit mode; #main-content is the fallback focus target per SC 2.4.3.
watch(activeView, () => {
  workspace.wide.value = null
  workspace.editing.value = editAfterNavigation.value
  editAfterNavigation.value = false
  const target = focusAfterNavigation.value
  focusAfterNavigation.value = null
  nextTick(() => {
    const el = (target && document.querySelector<HTMLElement>(target)) || document.getElementById('main-content')
    el?.focus()
  })
})

// A wide tile would hide most of the page's tiles from the editor.
watch(() => workspace.editing.value, (e) => {
  if (e)
    workspace.wide.value = null
})

const live = computed(() => !error.value)

// Live burn-rate over the last 5 minutes, computed time-based from the
// client-side cost-trend ring buffer (see useAgents). Falls back to null until
// there are at least two samples spanning a measurable interval.
const BURN_WINDOW_MS = 5 * 60 * 1000
const costDelta = computed(() => {
  const pts = costTrend.value
  if (pts.length < 2)
    return null
  const last = pts[pts.length - 1]
  const cutoff = last.t - BURN_WINDOW_MS
  // Earliest sample at or after the cutoff is the window baseline.
  const baseline = pts.find(p => p.t >= cutoff) ?? pts[0]
  if (baseline.t === last.t)
    return null
  return last.cost - baseline.cost
})

const todayCostLabel = computed(() => (todayUsd.value === null ? '—' : formatCost(todayUsd.value, todayCostUnknown.value)))

const showSpawnDialog = ref(false)
const activeConceptTask = ref<PipelineTask | null>(null)
const showRefinementChat = ref(false)
const showPlanReview = ref(false)
const activePlanTask = ref<PipelineTask | null>(null)
const showBacklogForm = ref(false)
// Settings take the page's place; the view behind them stays mounted, with what was typed there. null = closed.
const settings = shallowRef<{ section?: string } | null>(null)
provide(PAGE_COVERED, computed(() => settings.value !== null))
const dock = useKontorDock()
const spotlight = ref<InstanceType<typeof SpotlightSearch> | null>(null)

const newTaskTicket = shallowRef<JiraTicket>()
function openNewTask(ticket?: JiraTicket) {
  newTaskTicket.value = ticket
  showBacklogForm.value = true
}

// One primary action per page (02-data.js ROUTES); views without one get none.
function openSpawnDialog() {
  showSpawnDialog.value = true
}
const NEW_AGENT = { label: 'New agent', run: openSpawnDialog }
const primary = computed(() => {
  switch (activeView.value) {
    case 'zentrale':
    case 'fleet':
    case `page:${ZENTRALE_PAGE_ID}`:
      return NEW_AGENT
    case 'knowhow':
      return { label: 'New note', run: () => requestPrimary('knowhow') }
    case 'pipeline':
      return { label: 'New task', run: () => openNewTask() }
    case 'schedules':
      return { label: 'New schedule', run: () => requestPrimary('schedules') }
    default:
      return null
  }
})

// Fleet: what needs you (the visible needs-you list) when anything does, else how
// many agents and cloud sessions Fleet lists. The sidebar hides zero counts.
const navCounts = computed(() => ({
  fleet: needsYouCount.value > 0
    ? { n: needsYouCount.value, tone: 'signal' as const }
    : { n: sourceCounts.value.fleetTotal, tone: 'neutral' as const },
  // Fresh = updated since your last visit, not "needs you": neutral (spec principle 2).
  github: { n: sourceCounts.value.githubFresh, tone: 'neutral' as const },
  pipeline: { n: openTaskCount(tasks.value), tone: 'neutral' as const },
}))

function openChat(task: PipelineTask) {
  activeConceptTask.value = task
  showRefinementChat.value = true
}

function onCreateTaskAndRefine(task: PipelineTask) {
  showBacklogForm.value = false
  openChat(task)
}

const currentPageId = computed(() => pageIdOf(activeView.value))
const { reviewing: reviewingTile } = useOwnTiles()
const pageHasHub = computed(() => currentPageId.value !== null && !workspaceChunkFailed.value && !failedWidgets.has(HUB_WIDGET) && !!workspace.page(currentPageId.value)?.tiles.some(t => t.widget === HUB_WIDGET))
const needsYouPlace = computed(() => needsYouPlacement({ view: activeView.value, pageHasHub: pageHasHub.value, error: !!error.value }))
// These pages centre their content at 1200px; the strip lines up with it.
const CENTRED_VIEWS: readonly string[] = ['github', 'schedules', 'tickets', 'insights', 'history']
const triageList = computed(() => triageListFor(needsYou.value, needsYouPlace.value))
const triage = useNeedsYouTriage(triageList, pendingPermissions.refresh, () => activeView.value)
provide(NEEDS_YOU_FOCUS, triage.focusedKey)
const needsYouQueues = ref(0)
provide(NEEDS_YOU_QUEUES, needsYouQueues)

// Keyboard focus for the triage band: `n` cycles attention agents (wrapping).
const focusedSessionId = ref<string | null>(null)
// Guards the keyboard resolve shortcuts (a/d/⇧A) against rapid double-fire.
const kbResolving = ref(false)

// Fleet: through the triage band's agents, then the task rows above it.
function focusNextAttention() {
  const band = fleetBand.value.map(a => a.sessionId)
  const stops = [...band, ...triageList.value.map(t => t.key)]
  if (!stops.length)
    return
  const at = stops.indexOf(triage.focusedKey.value ?? focusedSessionId.value ?? '')
  const next = stops[(at + 1) % stops.length]
  focusedSessionId.value = band.includes(next) ? next : null
  triage.focusedKey.value = band.includes(next) ? null : next
}

function resolveFocused(outcome: 'granted' | 'denied') {
  if (kbResolving.value)
    return
  const focused = attentionAgents.value.find(a => a.sessionId === focusedSessionId.value)
  if (!focused?.pipelineTaskId || !focused.pendingPermissions?.length)
    return
  kbResolving.value = true
  void resolveAgent(focused, outcome).then((err) => {
    if (err)
      toast.error(err)
  }).finally(() => { kbResolving.value = false })
}

function handleTriageKey(e: KeyboardEvent, key: string) {
  if (!triageKeysActive(needsYouQueues.value, triageList.value))
    return
  if (e.repeat && (key === 'n' || key === 'a' || key === 'd'))
    return
  if (key === 'n') {
    e.preventDefault()
    triage.focusNext()
    return
  }
  if (key !== 'a' && key !== 'd')
    return
  e.preventDefault()
  if (kbResolving.value)
    return
  kbResolving.value = true
  const done = key === 'a' && e.shiftKey ? triage.approveAll(triageList.value) : triage.decide(key === 'a' ? 'allow' : 'deny')
  void done.then((err) => {
    if (err)
      toast.error(err)
  }).finally(() => {
    kbResolving.value = false
  })
}

// Global shortcuts first, then n/a/d/⇧A on the Fleet triage band or the needs-you list.
function handleKeydown(e: KeyboardEvent) {
  handleSidebarShortcut(e)

  const isTyping = isTypingTarget(e.target)
  // key normalised so CapsLock doesn't break the lower-case shortcuts
  const key = e.key.toLowerCase()
  // Any open modal/dialog (incl. Spotlight) suppresses the dock toggle and the single-key shortcuts.
  const overlayOpen = selectedAgent.value || showSpawnDialog.value
    || showBacklogForm.value || showRefinementChat.value || activeConceptTask.value || showPlanReview.value || activePlanTask.value
    || document.querySelector('[role="dialog"], [aria-modal="true"]') !== null

  if (key === 'j' && (e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && !isTyping && !overlayOpen) {
    e.preventDefault()
    dock.toggle()
    return
  }

  const command = (e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey
  if (command && key === ',' && !overlayOpen) {
    e.preventDefault()
    settings.value ??= {}
    return
  }
  // In a browser these switch its own tabs.
  if (command && DIGIT_RE.test(key) && !overlayOpen && isOwnWindow()) {
    const view = viewForDigit(Number(key), useWorkspace().layout.value.pages)
    if (view) {
      e.preventDefault()
      activeView.value = view
      settings.value = null
    }
    return
  }

  if (key === 'd' && e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && !isTyping) {
    toggleTheme()
    return
  }

  if (overlayOpen || settings.value || isTyping || e.ctrlKey || e.metaKey || e.altKey)
    return

  if (activeView.value !== 'fleet' || fleetSessionOpen.value) {
    handleTriageKey(e, key)
    return
  }

  if (key === 'n') {
    e.preventDefault()
    focusNextAttention()
  }
  else if (key === 'a' && e.shiftKey) {
    e.preventDefault()
    if (kbResolving.value)
      return
    kbResolving.value = true
    void approveAll(attentionAgents.value.filter(a => a.pipelineTaskId && a.pendingPermissions?.length)).then((err) => {
      if (err)
        toast.error(err)
    }).finally(() => { kbResolving.value = false })
  }
  else if (key === 'a') {
    e.preventDefault()
    resolveFocused('granted')
  }
  else if (key === 'd') {
    e.preventDefault()
    resolveFocused('denied')
  }
}

onMounted(() => window.addEventListener('keydown', handleKeydown))
onUnmounted(() => window.removeEventListener('keydown', handleKeydown))

let navigationSeq = 0
function navigateTo(target: { agent?: Agent, taskId?: string }, open = openTask) {
  const seq = ++navigationSeq
  selectAgent(null)
  selectTask(null)
  nextTick(() => {
    if (target.agent)
      selectAgent(target.agent)
    if (target.taskId) {
      void findOrFetchTask(target.taskId).then((task) => {
        // A later navigation won while the fetch was in flight.
        if (seq !== navigationSeq)
          return
        if (task) {
          open(task)
        }
        else {
          console.warn('[navigateTo] task not found after refetch:', target.taskId)
          toast.error('Task not found on this machine.')
        }
      }).catch((err: unknown) => {
        console.warn('[navigateTo] refetch failed:', err)
        toast.error('Could not load the task.')
      })
    }
  })
}

// Widgets open a task through this — App.vue owns navigation.
provide(AGENT_INJECTED, (agent: Agent) => {
  void markOutcomeSeen(agent, 'failed')
})
provide(OPEN_TASK, (taskId: string) => navigateTo({ taskId }, openWhereItWaits))

function openWhereItWaits(task: PipelineTask) {
  const { place, agent } = openPlaceOf(task, agents.value)
  if (place === 'chat')
    openChat(task)
  else if (agent)
    selectAgent(agent)
  else
    openTask(task)
}

// The notification that was clicked: in the link this page was opened with, from the service worker, or from the desktop app.
const clicked = ref(takeOpenKey())
function onWorkerMessage(e: MessageEvent) {
  if (e.data?.type === SW_MSG_OPEN)
    clicked.value = openKeyFromUrl(e.data.url)
}
function onDesktopOpen(e: Event) {
  clicked.value = (e as CustomEvent<string>).detail
}
onMounted(() => {
  navigator.serviceWorker?.addEventListener('message', onWorkerMessage)
  window.addEventListener(OPEN_EVENT, onDesktopOpen)
})
onUnmounted(() => {
  navigator.serviceWorker?.removeEventListener('message', onWorkerMessage)
  window.removeEventListener(OPEN_EVENT, onDesktopOpen)
})
// Not before the agents are there: only then is it known which session a task waits in.
watch([clicked, isLoading], () => {
  if (!clicked.value || isLoading.value)
    return
  const target = parseOpenKey(clicked.value)
  clicked.value = null
  // These would cover what opens; none of them loses what was typed.
  showRefinementChat.value = false
  showPlanReview.value = false
  settings.value = null
  const agent = target?.kind === 'session' ? agents.value.find(a => a.sessionId === target.id) : undefined
  if (target?.kind === 'task')
    navigateTo({ taskId: target.id }, openWhereItWaits)
  else if (agent)
    navigateTo({ agent })
  else
    activeView.value = 'zentrale' // it lists everything that still waits
}, { immediate: true })
// `section`: what the caller asks for, e.g. 'obsidian' from the Know-how card.
provide(OPEN_SETTINGS, (section?: string) => {
  settings.value = { section }
})
// The links count too: the view they lead to may be the one behind the settings.
watch([activeView, fleetFocusKey, noteFocusPath], () => {
  settings.value = null
})

// Before the layout has loaded a page id cannot be judged missing; loaded is a
// source of its own because a failed load flips it without replacing layout.
watch([activeView, workspace.layout, workspace.loaded], () => {
  if (workspace.loaded.value)
    activeView.value = resolveView(activeView.value, workspace.layout.value.pages.map(p => p.id))
}, { immediate: true })

// The toggle's own click, not a watcher on workspace.editing: that ref also flips on
// navigation (activeView watcher above) and on create-page, which already owns focus
// through focusAfterNavigation — a watcher here would fight that declaration.
async function enterEditLayout() {
  workspace.editing.value = true
  await nextTick()
  document.querySelector<HTMLElement>('[data-testid="workspace-done"]')?.focus()
}

// Single routing rule: plan_review tasks open the plan panel, all others the generic modal.
function openTask(t: PipelineTask) {
  if (t.currentStage === 'plan_review') {
    activePlanTask.value = t
    showPlanReview.value = true
    return
  }
  selectTask(t)
}

const usageComposable = useUsage()
onMounted(() => usageComposable.start())
</script>

<template>
  <LoginPage v-if="loaded && showLogin" ref="loginPageRef" />
  <div v-else-if="loaded">
    <NavCountsSource @counts="(fleetTotal, githubFresh) => sourceCounts = { fleetTotal, githubFresh }" />
    <AppShell :covered="settings !== null">
      <template #sidebar>
        <AppSidebar
          :nav-counts="navCounts"
          :live="live"
          :theme="theme"
          :can-install="canInstall"
          :settings-open="settings !== null"
          @toggle-theme="toggleTheme"
          @install="promptInstall"
          @open-settings="settings ??= {}"
          @navigate="settings = null"
        />
      </template>

      <template #topbar>
        <AppTopbar
          :title="settings ? 'Settings' : viewTitle(activeView, workspace.layout.value.pages)"
          :dock-open="dock.open.value"
          @open-search="spotlight?.open()"
          @toggle-dock="dock.toggle()"
        >
          <template #cta>
            <button
              v-if="primary && !settings"
              type="button"
              data-testid="topbar-primary"
              class="k-btn k-btn--primary"
              @click="primary.run()"
            >
              {{ primary.label }}
            </button>
            <button
              v-if="!settings && currentPageId !== null && !error && !workspaceChunkFailed && workspace.loaded.value && !workspace.locked.value && !workspace.editing.value"
              type="button"
              data-testid="workspace-edit-toggle"
              class="k-btn k-btn--secondary shrink-0 max-[800px]:w-8 max-[800px]:px-0 max-[800px]:justify-center"
              title="Edit layout"
              @click="enterEditLayout"
            >
              <AppIcon name="pencil" class="min-[801px]:hidden" /><span class="max-[800px]:sr-only">Edit layout</span>
            </button>
          </template>
        </AppTopbar>
      </template>

      <template #cover>
        <SettingsView v-if="settings" :target="settings" @close="settings = null" />
      </template>

      <div class="p-5 flex flex-col min-h-full" :class="{ 'h-full': currentPageId !== null }">
        <div v-if="safeStart" role="status" data-testid="safe-start" class="mb-3 flex flex-wrap items-center gap-2 rounded-md bg-warning-soft px-3 py-2 text-[0.78125rem] text-warning-text">
          <p class="m-0">
            Kontor started without your own tiles and plugin add-ons{{ safeStart === 'stuck' ? ', because the last start with them did not finish' : '' }}.
          </p>
          <button type="button" class="rounded-md border border-line-strong px-2.5 py-1" @click="leaveSafeStart">
            Start with them
          </button>
          <button type="button" class="rounded-md border border-line-strong px-2.5 py-1" @click="settings = { section: 'ownTiles' }">
            Own tiles
          </button>
        </div>
        <NeedsYouQueue v-if="needsYouPlace.strip" variant="strip" :kinds="needsYouPlace.kinds" class="mb-3" :class="{ 'max-w-[1200px] mx-auto w-full': CENTRED_VIEWS.includes(activeView) }" />
        <div v-if="isLoading && activeView === 'fleet'" class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
          <SkeletonCard v-for="n in 6" :key="n" />
        </div>
        <p v-else-if="error" class="text-center py-12 text-danger-text">
          Error: {{ error }}
        </p>

        <WorkspacePage v-else-if="currentPageId !== null" :key="currentPageId" :page-id="currentPageId" class="min-h-0 flex-1" />

        <ZentraleView v-else-if="activeView === 'zentrale'" />
        <FleetView
          v-else-if="activeView === 'fleet'"
          :band-agents="fleetBand"
          :permission-items="permissionItems"
          :focused-session-id="focusedSessionId"
          @approve="(taskId, ids, remember) => approvePermission(taskId, ids, remember)"
          @deny="(taskId, ids) => denyPermission(taskId, ids)"
          @decide="(taskId, ids, decision) => decidePermission(taskId, ids, decision)"
          @navigate="(taskId: string) => navigateTo({ taskId })"
        />

        <PipelineBoard
          v-else-if="activeView === 'pipeline'"
          :agents="agents"
          @select="openTask"
          @open-chat="openChat"
          @navigate-agent="(sessionId) => { const a = agents.find(x => x.sessionId === sessionId); if (a) selectAgent(a) }"
        />
        <InsightsView
          v-else-if="activeView === 'insights'"
          :live-session-ids="agents.map(a => a.sessionId)"
          @navigate="(sessionId) => { const a = agents.find(x => x.sessionId === sessionId); if (a) selectAgent(a) }"
        />
        <KnowHowView v-else-if="activeView === 'knowhow'" />
        <GitHubView v-else-if="activeView === 'github'" />
        <SchedulesView v-else-if="activeView === 'schedules'" />
        <TicketsView v-else-if="activeView === 'tickets'" @create-task="openNewTask" />
        <HistoryView v-else-if="activeView === 'history'" />
      </div>

      <template #dock>
        <KontorDock v-if="dock.open.value" />
      </template>

      <template #statusbar>
        <AppStatusBar :cost-delta="costDelta" :today-cost-label="todayCostLabel" :usage-data="usageComposable.data.value" />
      </template>
    </AppShell>

    <AgentModal :agent="selectedAgent" @close="selectAgent(null)" @navigate="(taskId: string) => navigateTo({ taskId })" />
    <TaskModal
      :task="selectedTask"
      @close="selectTask(null)"
      @navigate="(agent: Agent) => navigateTo({ agent })"
      @navigate-task="(taskId: string) => navigateTo({ taskId })"
      @open-chat="(t) => { selectTask(null); openChat(t) }"
    />

    <!-- PWA update banner: shown when a new service worker is waiting to activate. -->
    <!-- F-UIUX-016: role="status" + aria-live rendered unconditionally so screen readers
         announce the content when it is inserted (ARIA live regions must exist in the DOM
         before content changes to be reliably announced). -->
    <div role="status" aria-live="polite" aria-atomic="true" class="pointer-events-none">
      <Transition name="toast" />
    </div>
    <ToastHost />
    <SpawnDialog :open="showSpawnDialog" @close="showSpawnDialog = false" @spawned="selectAgentWhenAvailable" />
    <RefinementChat
      :open="showRefinementChat"
      :task="activeConceptTask"
      @close="showRefinementChat = false; activeConceptTask = null"
      @confirmed="showRefinementChat = false; activeConceptTask = null"
    />
    <PlanReviewPanel
      :open="showPlanReview"
      :task="activePlanTask"
      @close="showPlanReview = false; activePlanTask = null"
      @approved="showPlanReview = false; activePlanTask = null"
      @rejected="showPlanReview = false; activePlanTask = null"
    />
    <AppModal :open="showBacklogForm" width="560px" labelled-by="new-task-title" @close="showBacklogForm = false">
      <AppModalHeader id="new-task-title" title="New Task" @close="showBacklogForm = false" />
      <div class="flex-1 min-h-0 overflow-y-auto p-5">
        <BacklogForm :ticket="newTaskTicket" @created-and-refine="onCreateTaskAndRefine" />
      </div>
    </AppModal>
    <OwnTileReview v-if="reviewingTile" :key="reviewingTile" :tile="reviewingTile" @close="reviewingTile = null" />
    <UpdateDialog v-if="showUpdate" />
    <OnboardingFlow :open="showOnboarding" @close="hideOnboardingFlow" @spawned="selectAgentWhenAvailable" />
    <EditGateModal />
    <ServerReconnectOverlay />
    <SpotlightSearch
      ref="spotlight"
      @navigate-task="task => openTask(task)"
      @navigate-agent="agent => selectAgent(agent)"
      @new-agent="openSpawnDialog"
      @navigate="settings = null"
    />
  </div>
  <div v-else class="min-h-dvh bg-app" />
</template>

<style>
.toast-enter-active, .toast-leave-active { transition: opacity 0.2s, transform 0.2s; }
.toast-enter-from, .toast-leave-to { opacity: 0; transform: translateX(-50%) translateY(8px); }
</style>
