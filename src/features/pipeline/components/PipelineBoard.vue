<script setup lang="ts">
import type { Agent, PipelineTask } from '@/types'
import type { BoardColumn, BoardColumnId } from '@/utils/stageLabels'
import { computed, ref } from 'vue'
import { useProjects } from '@/composables/useProjects'
import SortableTaskList from '@/features/pipeline/components/SortableTaskList.vue'
import TaskCard from '@/features/pipeline/components/TaskCard.vue'
import { byActivityDesc, useTasks } from '@/features/pipeline/composables/useTasks'
import { triggerDownload } from '@/utils/download'
import { BOARD_COLUMNS } from '@/utils/stageLabels'

const props = withDefaults(defineProps<{ agents?: Agent[] }>(), { agents: () => [] })

const emit = defineEmits<{
  select: [task: PipelineTask]
  openChat: [task: PipelineTask]
  navigateAgent: [sessionId: string]
}>()

const { pipelineTasks: allTasks, tasksByStageMap } = useTasks()
const { projects } = useProjects()

const projectById = computed(() => {
  const map = new Map<string, typeof projects.value[number]>()
  for (const p of projects.value)
    map.set(p.id, p)
  return map
})

// Multi-select project filter: empty set means "show all"
const selectedProjectIds = ref<Set<string>>(new Set())

function toggleProjectFilter(projectId: string) {
  const next = new Set(selectedProjectIds.value)
  if (next.has(projectId))
    next.delete(projectId)
  else
    next.add(projectId)
  selectedProjectIds.value = next
}

function clearProjectFilter() {
  selectedProjectIds.value = new Set()
}

function isFilteredByProject(task: PipelineTask): boolean {
  if (selectedProjectIds.value.size === 0)
    return true
  // Tasks with no projectId are shown when "no project" chip is selected
  if (task.projectId == null)
    return selectedProjectIds.value.has('__none__')
  return selectedProjectIds.value.has(task.projectId)
}

// Projects that actually have tasks (for filter chip display)
const projectsWithTasks = computed(() => {
  const projectIdsInUse = new Set(allTasks.value.map(t => t.projectId).filter(Boolean) as string[])
  const hasUnassigned = allTasks.value.some(t => t.projectId == null)
  return {
    projects: projects.value.filter(p => projectIdsInUse.has(p.id)),
    hasUnassigned,
  }
})

interface Epic {
  parent: PipelineTask
  children: PipelineTask[]
  doneCount: number
  totalCount: number
  completionPct: number
}

const epics = computed((): Epic[] => {
  const parentIds = new Set(allTasks.value.filter(t => t.parentTaskId).map(t => t.parentTaskId!))
  return [...parentIds].map((parentId) => {
    const parent = allTasks.value.find(t => t.id === parentId)
    if (!parent)
      return null
    const children = allTasks.value.filter(t => t.parentTaskId === parentId)
    const doneCount = children.filter(c => c.currentStage === 'done').length
    return {
      parent,
      children,
      doneCount,
      totalCount: children.length,
      completionPct: children.length > 0 ? Math.round((doneCount / children.length) * 100) : 0,
    }
  }).filter(Boolean) as Epic[]
})

const epicExpanded = ref<Record<string, boolean>>({})
function toggleEpic(id: string) {
  epicExpanded.value[id] = !epicExpanded.value[id]
}

function exportTasks(format: 'json' | 'csv') {
  triggerDownload(`/api/tasks/export?format=${format}`, `tasks.${format}`)
}

// Backlog and Ready keep manual rank order (drag to reorder); the rest follow activity.
const SORTABLE_COLUMNS = new Set<BoardColumnId>(['backlog', 'ready'])

function tasksForColumn(col: BoardColumn): PipelineTask[] {
  const all: PipelineTask[] = []
  for (const stage of col.stages) {
    for (const task of tasksByStageMap.value[stage] || []) {
      if (isFilteredByProject(task))
        all.push(task)
    }
  }
  return SORTABLE_COLUMNS.has(col.id) ? all : all.sort(byActivityDesc)
}

const columnsWithTasks = computed(() =>
  BOARD_COLUMNS.map(col => ({ col, tasks: tasksForColumn(col), sortable: SORTABLE_COLUMNS.has(col.id) })),
)

// O(1) lookup for epic membership — avoids O(N²) .some() in template
const epicParentIds = computed(() => new Set(epics.value.map(e => e.parent.id)))

// taskId → agent currently working that task; prefer active status when multiple agents map to one task
const workingAgentByTask = computed(() => {
  const map = new Map<string, Agent>()
  for (const agent of props.agents) {
    if (!agent.pipelineTaskId)
      continue
    const existing = map.get(agent.pipelineTaskId)
    if (!existing || (agent.status === 'active' && existing.status !== 'active'))
      map.set(agent.pipelineTaskId, agent)
  }
  return map
})

</script>

<template>
  <div class="flex flex-col h-full min-h-0" data-testid="pipeline-board">
    <div class="flex items-center gap-2 mb-4 flex-shrink-0 flex-wrap">
      <!-- Project filter chips -->
      <template v-if="projectsWithTasks.projects.length > 0 || projectsWithTasks.hasUnassigned">
        <span class="small muted">Project</span>
        <button
          v-for="p in projectsWithTasks.projects"
          :key="p.id"
          type="button"
          class="k-chip"
          :aria-pressed="selectedProjectIds.has(p.id)"
          @click="toggleProjectFilter(p.id)"
        >
          <span v-if="p.color" class="inline-block w-2 h-2 rounded-full" :style="{ backgroundColor: p.color }" aria-hidden="true" />
          {{ p.name }}
        </button>
        <button
          v-if="projectsWithTasks.hasUnassigned"
          type="button"
          class="k-chip"
          :aria-pressed="selectedProjectIds.has('__none__')"
          @click="toggleProjectFilter('__none__')"
        >
          No project
        </button>
        <button
          v-if="selectedProjectIds.size > 0"
          type="button"
          class="k-btn k-btn--ghost k-btn--sm"
          @click="clearProjectFilter"
        >
          Clear
        </button>
      </template>
      <span class="grow" />
      <span class="small muted">Export</span>
      <button type="button" class="k-btn k-btn--secondary k-btn--sm" @click="exportTasks('json')">
        JSON
      </button>
      <button type="button" class="k-btn k-btn--secondary k-btn--sm" @click="exportTasks('csv')">
        CSV
      </button>
    </div>
    <div class="grid gap-4 overflow-x-auto flex-1 min-h-0 items-stretch" style="grid-template-columns: repeat(5, minmax(220px, 1fr))">
      <section
        v-for="{ col, tasks, sortable } in columnsWithTasks"
        :key="col.id"
        :data-testid="`board-col-${col.id}`"
        :aria-label="col.label"
        class="flex flex-col min-w-0 min-h-0 gap-2"
      >
        <div class="flex items-center gap-2 flex-shrink-0">
          <h3 class="label muted">
            {{ col.label }}
          </h3>
          <!-- Gold only where a plan waits for the user -->
          <span class="k-count" :class="{ 'k-count--signal': col.id === 'plan_review' && tasks.length > 0 }">{{ tasks.length }}</span>
        </div>
        <div class="flex flex-col gap-2 overflow-y-auto min-h-0 pb-2">
          <template v-for="epic in epics" :key="epic.parent.id">
            <div
              v-if="tasks.some(t => t.parentTaskId === epic.parent.id)"
              class="k-card overflow-hidden"
            >
              <button
                type="button"
                class="w-full flex items-center gap-2 px-3 py-2 bg-info-soft text-left"
                :aria-expanded="!!epicExpanded[epic.parent.id]"
                :aria-controls="`epic-children-${epic.parent.id}`"
                @click="toggleEpic(epic.parent.id)"
              >
                <svg
                  width="24"
                  height="24"
                  viewBox="0 0 24 24"
                  class="flex-shrink-0"
                  aria-hidden="true"
                  focusable="false"
                >
                  <circle cx="12" cy="12" r="9" fill="none" stroke="var(--line)" stroke-width="3" />
                  <circle
                    cx="12" cy="12" r="9" fill="none"
                    stroke="var(--info)"
                    stroke-width="3"
                    stroke-dasharray="56.55"
                    :stroke-dashoffset="56.55 * (1 - epic.completionPct / 100)"
                    stroke-linecap="round"
                    transform="rotate(-90 12 12)"
                  />
                </svg>
                <span class="small text-fg-soft truncate flex-1">{{ epic.parent.title }}</span>
                <span class="mono-small text-fg-mute flex-shrink-0">{{ epic.doneCount }}/{{ epic.totalCount }} ({{ epic.completionPct }}%)</span>
                <span class="small text-fg-mute" aria-hidden="true">{{ epicExpanded[epic.parent.id] ? '▲' : '▼' }}</span>
              </button>
              <div
                v-if="epicExpanded[epic.parent.id]"
                :id="`epic-children-${epic.parent.id}`"
                class="pl-3 pr-2 pb-2 pt-1 space-y-1.5"
              >
                <TaskCard
                  v-for="child in epic.children.filter(c => tasks.some(t => t.id === c.id))"
                  :key="child.id"
                  :task="child"
                  :project="child.projectId ? projectById.get(child.projectId) ?? null : null"
                  :working-agent="workingAgentByTask.get(child.id) ?? null"
                  @select="emit('select', child)"
                  @open-chat="emit('openChat', child)"
                  @navigate-agent="(sid) => emit('navigateAgent', sid)"
                />
              </div>
            </div>
          </template>
          <SortableTaskList
            :tasks="tasks.filter(t => !t.parentTaskId || !epicParentIds.has(t.parentTaskId))"
            :project-by-id="projectById"
            :working-agent-by-task="workingAgentByTask"
            :sortable="sortable"
            @select="(t) => emit('select', t)"
            @open-chat="(t) => emit('openChat', t)"
            @navigate-agent="(sid) => emit('navigateAgent', sid)"
          />
          <p
            v-if="tasks.length === 0"
            class="text-center small muted py-5"
          >
            —
          </p>
        </div>
      </section>
    </div>
  </div>
</template>
