<script setup lang="ts">
import type { ScheduleView } from '../composables/useSchedules'
import { computed, onMounted, ref, watch } from 'vue'
import { CloudRoutinesSection } from '@/features/cloud'
import { useTasks } from '@/features/pipeline/composables/useTasks'
import { useSettings } from '@/features/settings/composables/useSettings'
import { PREVIEW_FEATURES_KEY } from '@/features/settings/settingLabels'
import { parseBool } from '@/utils/parseBool'
import { onPrimary } from '../composables/primaryAction'
import { deleteSchedule, runScheduleNow, updateSchedule, useSchedules } from '../composables/useSchedules'
import { toast } from '../composables/useToast'
import { formatDateTime } from '../utils/format'
import { scheduleLastResult } from '../utils/scheduleResult'
import RoutineGrants from './RoutineGrants.vue'
import RoutineRuns from './RoutineRuns.vue'
import ScheduleForm from './ScheduleForm.vue'
import AppButton from './ui/AppButton.vue'
import AppModal from './ui/AppModal.vue'

const { schedules, isLoading, error } = useSchedules()
const { tasks } = useTasks({ autoStart: false })

const { items: settingItems, loading: settingsLoading, refetch: refetchSettings } = useSettings()
onMounted(refetchSettings)
const previewEnabled = computed(() => parseBool(settingItems.value.find(i => i.key === PREVIEW_FEATURES_KEY)?.value))

const taskById = computed(() => new Map(tasks.value.map(t => [t.id, t])))
function lastResult(s: ScheduleView) {
  return scheduleLastResult(s.lastRunAt, s.lastTaskId ? taskById.value.get(s.lastTaskId) : undefined)
}

// Surface async load failures as toasts; the view keeps its empty/loading state.
watch(error, (msg) => {
  if (msg)
    toast.error(msg)
})

const showForm = ref(false)
const editTarget = ref<ScheduleView | null>(null)

// The topbar's primary button runs this; the page itself has no create button.
onPrimary('schedules', openCreate)

function openCreate() {
  editTarget.value = null
  showForm.value = true
}

function openEdit(s: ScheduleView) {
  editTarget.value = s
  showForm.value = true
}

function onSaved() {
  showForm.value = false
  editTarget.value = null
}

function onCancel() {
  showForm.value = false
  editTarget.value = null
}

async function onToggleEnabled(s: ScheduleView) {
  try {
    await updateSchedule(s.id, { enabled: !s.enabled })
  }
  catch (err) {
    toast.error((err as Error).message)
  }
}

async function onRunNow(s: ScheduleView) {
  try {
    await runScheduleNow(s.id)
  }
  catch (err) {
    toast.error((err as Error).message)
  }
}

async function onDelete(s: ScheduleView) {
  // eslint-disable-next-line no-alert -- native confirm guard for a destructive delete
  if (!globalThis.confirm(`Delete schedule "${s.name}"?`))
    return
  try {
    await deleteSchedule(s.id)
  }
  catch (err) {
    toast.error((err as Error).message)
  }
}

const expandedRuns = ref<Set<string>>(new Set())

function toggleRuns(id: string) {
  const next = new Set(expandedRuns.value)
  if (next.has(id))
    next.delete(id)
  else
    next.add(id)
  expandedRuns.value = next
}
</script>

<template>
  <div class="flex flex-col gap-6 max-w-[1200px] mx-auto w-full" data-testid="schedules-view">
    <div v-if="isLoading" class="small muted">
      Loading schedules…
    </div>

    <p v-else-if="schedules.length === 0" class="small muted" data-testid="schedules-empty">
      No schedules yet. Use “New schedule” to create one.
    </p>

    <div v-else class="k-card p-2">
      <ul class="flex flex-col list-none p-0">
        <li v-for="s in schedules" :key="s.id" class="flex flex-col">
          <div class="k-row !grid-cols-[minmax(0,1fr)_auto] max-md:!grid-cols-1">
            <div class="min-w-0">
              <div class="flex items-center gap-2 min-w-0">
                <span class="k-row__title">{{ s.name }}</span>
                <span v-if="!s.enabled" class="k-pill k-pill--idle shrink-0">Disabled</span>
                <span :data-testid="`schedule-run-mode-${s.id}`" class="k-pill k-pill--idle shrink-0">
                  {{ s.runMode === 'pipeline' ? 'Pipeline task' : 'Job' }}
                </span>
              </div>
              <div class="k-row__meta">
                <span>{{ s.human }}</span>
                <span class="mono-small" :title="s.timezone">{{ s.cronExpr }}</span>
                <span v-if="s.skippedCount > 0" :data-testid="`schedule-skipped-${s.id}`" class="text-warning-text">
                  Skipped {{ s.skippedCount }} times, last {{ formatDateTime(s.lastSkippedAt) }}
                </span>
              </div>
            </div>

            <div class="k-row__aside flex-wrap gap-x-6 max-md:justify-start">
              <span class="inline-flex items-center gap-2" :data-testid="`schedule-last-${s.id}`">
                <span class="k-pill" :class="`k-pill--${lastResult(s).tone}`" :title="lastResult(s).title">{{ lastResult(s).label }}</span>
                <span v-if="s.lastRunAt" class="small muted">{{ formatDateTime(s.lastRunAt) }}</span>
              </span>
              <span class="small muted">Next: {{ s.enabled ? formatDateTime(s.nextRunAt) : '—' }}</span>
              <AppButton variant="secondary" size="sm" :data-testid="`schedule-run-now-${s.id}`" @click="onRunNow(s)">
                Run now
              </AppButton>
              <AppButton
                variant="ghost"
                size="sm"
                :aria-label="s.enabled ? 'Disable schedule' : 'Enable schedule'"
                @click="onToggleEnabled(s)"
              >
                {{ s.enabled ? 'Disable' : 'Enable' }}
              </AppButton>
              <AppButton
                variant="ghost"
                size="sm"
                :aria-expanded="expandedRuns.has(s.id)"
                :aria-controls="`schedule-runs-${s.id}`"
                @click="toggleRuns(s.id)"
              >
                Runs
              </AppButton>
              <AppButton variant="ghost" size="sm" @click="openEdit(s)">
                Edit
              </AppButton>
              <AppButton variant="danger" size="sm" @click="onDelete(s)">
                Delete
              </AppButton>
            </div>
          </div>

          <div v-if="expandedRuns.has(s.id)" :id="`schedule-runs-${s.id}`" class="px-4 pb-3">
            <RoutineRuns :schedule-id="s.id" />
            <div class="mt-3 pt-3 border-t border-line">
              <RoutineGrants :schedule-id="s.id" />
            </div>
          </div>
        </li>
      </ul>
    </div>

    <section aria-labelledby="cloud-routines-h" data-testid="schedules-cloud-routines" class="flex flex-col gap-2">
      <h2 id="cloud-routines-h" class="heading">
        Cloud routines
      </h2>
      <CloudRoutinesSection v-if="previewEnabled" />
      <p v-else-if="!settingsLoading" class="small muted" data-testid="cloud-routines-hint">
        Cloud routines are a preview feature. Turn on Preview features in Settings › Advanced to use them.
      </p>
    </section>

    <AppModal :open="showForm" labelled-by="schedule-form-title" @close="onCancel">
      <div class="bg-raised px-4 py-3 flex items-center justify-between border-b border-line shrink-0">
        <h2 id="schedule-form-title" class="heading">
          {{ editTarget ? 'Edit schedule' : 'New schedule' }}
        </h2>
        <button
          type="button"
          class="k-btn k-btn--ghost k-btn--icon"
          aria-label="Close"
          @click="onCancel"
        >
          ✕
        </button>
      </div>
      <div class="flex-1 overflow-y-auto p-4">
        <ScheduleForm
          :schedule="editTarget"
          @saved="onSaved"
          @cancel="onCancel"
        />
      </div>
    </AppModal>
  </div>
</template>
