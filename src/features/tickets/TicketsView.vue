<script setup lang="ts">
import type { JiraTicket, JiraTicketList } from './ticketsApi'
import type { PipelineTask } from '@/types'
import { watchDebounced } from '@vueuse/core'
import { computed, inject, onMounted, ref, shallowRef, watch } from 'vue'
import { OPEN_SETTINGS, OPEN_TASK } from '@/composables/openTask'
import { useTasks } from '@/features/pipeline'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate } from '@/utils/format'
import { STAGE_LABELS } from '@/utils/stageLabels'
import { fetchTickets } from './ticketsApi'

defineEmits<{ createTask: [ticket: JiraTicket] }>()

const openSettings = inject(OPEN_SETTINGS, undefined)
const openTask = inject(OPEN_TASK, undefined)
const { tasks } = useTasks({ autoStart: false })

const everyone = ref(false)
const text = ref('')
const list = shallowRef<JiraTicketList | null>(null)
const loading = ref(false)
const error = ref('')

let latest = 0
async function load(): Promise<void> {
  const mine = ++latest
  loading.value = true
  error.value = ''
  try {
    const result = await fetchTickets(everyone.value, text.value.trim())
    if (mine === latest)
      list.value = result
  }
  catch (e) {
    if (mine === latest)
      error.value = errorMessage(e, 'Could not load the tickets')
  }
  finally {
    if (mine === latest)
      loading.value = false
  }
}
onMounted(load)
watch(everyone, load)
watchDebounced(text, load, { debounce: 400 })

const tickets = computed(() => list.value?.tickets ?? [])
const severalConnections = computed(() => new Set(tickets.value.map(t => t.connectionId)).size > 1)

const tasksByTicket = computed(() => {
  const map = new Map<string, PipelineTask[]>()
  for (const task of tasks.value) {
    if (!task.ticket)
      continue
    const id = `${task.ticket.connectionId}/${task.ticket.key}`
    map.set(id, [...map.get(id) ?? [], task])
  }
  return map
})
const tasksOf = (t: JiraTicket) => tasksByTicket.value.get(`${t.connectionId}/${t.key}`) ?? []

const STATUS_TONES: Record<string, string> = { indeterminate: 'k-pill--working', done: 'k-pill--plain' }
</script>

<template>
  <section class="tk-page" data-testid="tickets-view" aria-labelledby="tickets-view-title">
    <h2 id="tickets-view-title" class="sr-only">
      Tickets
    </h2>

    <div v-if="list && !list.configured" class="k-card tk-empty" data-testid="tickets-unconfigured">
      <p class="heading">
        No Jira connection yet
      </p>
      <p class="body soft">
        Add one to see your open tickets here and to start tasks from them.
      </p>
      <button v-if="openSettings" type="button" class="k-btn k-btn--secondary" @click="openSettings('tracker')">
        Open settings
      </button>
    </div>

    <template v-else>
      <div class="tk-head">
        <div class="tk-chips" role="group" aria-label="Whose tickets">
          <button type="button" class="k-chip" :aria-pressed="!everyone" data-testid="tickets-mine" @click="everyone = false">
            Assigned to me
          </button>
          <button type="button" class="k-chip" :aria-pressed="everyone" data-testid="tickets-everyone" @click="everyone = true">
            Everyone's
          </button>
        </div>
        <input
          v-model="text"
          type="search"
          class="k-input tk-search"
          aria-label="Search tickets"
          placeholder="Search open tickets, or KEY-123"
          data-testid="tickets-search"
        >
        <button type="button" class="k-btn k-btn--secondary" :disabled="loading" data-testid="tickets-refresh" @click="load">
          {{ loading ? 'Loading…' : 'Refresh' }}
        </button>
      </div>

      <p v-if="error" class="k-notice k-notice--danger" role="alert" data-testid="tickets-error">
        {{ error }}
      </p>
      <p v-for="f in list?.failures ?? []" :key="f.connectionName" class="k-notice k-notice--danger" role="alert" data-testid="tickets-failure">
        {{ f.connectionName }}: {{ f.message }}. Its tickets are missing here.
      </p>

      <ul v-if="tickets.length" class="k-card tk-list" :aria-busy="loading">
        <li v-for="t in tickets" :key="`${t.connectionId}/${t.key}`" class="k-row tk-row" :data-testid="`ticket-${t.key}`">
          <div class="min-w-0">
            <div class="k-row__title">
              <a :href="t.url" target="_blank" rel="noopener noreferrer" class="tk-title">{{ t.title }}</a>
            </div>
            <div class="k-row__meta">
              <span class="mono-small">{{ t.key }}</span>
              <span v-if="severalConnections">{{ t.connectionName }}</span>
              <span v-if="t.type">{{ t.type }}</span>
              <span v-if="t.priority">{{ t.priority }}</span>
              <span v-if="everyone || text">{{ t.assignee || 'Unassigned' }}</span>
              <span>{{ formatRelativeThenDate(t.updated) }}</span>
            </div>
          </div>
          <div class="k-row__aside tk-aside">
            <span v-if="t.status" class="k-pill" :class="STATUS_TONES[t.statusCategory] ?? 'k-pill--idle'">{{ t.status }}</span>
            <button
              v-for="task in tasksOf(t)"
              :key="task.id"
              type="button"
              class="k-btn k-btn--ghost k-btn--sm"
              :title="task.title"
              :aria-label="`Open task ${task.title}, ${STAGE_LABELS[task.currentStage]}`"
              data-testid="ticket-task"
              @click="openTask?.(task.id)"
            >
              Task: {{ STAGE_LABELS[task.currentStage] }}
            </button>
            <button
              type="button"
              class="k-btn k-btn--sm"
              :class="tasksOf(t).length ? 'k-btn--ghost' : 'k-btn--secondary'"
              :aria-label="`New task for ${t.key}`"
              data-testid="ticket-new-task"
              @click="$emit('createTask', t)"
            >
              New task
            </button>
          </div>
        </li>
      </ul>
      <div v-else-if="!error" class="k-card tk-empty" role="status" data-testid="tickets-empty">
        <p class="body soft">
          {{ loading || !list ? 'Loading…' : list.failures.length ? 'No tickets from the other connections.' : text.trim() ? 'No ticket matches.' : 'No open tickets.' }}
        </p>
      </div>
      <p v-if="list?.more" class="body soft" data-testid="tickets-more">
        These are the 50 most recently changed tickets of each connection. Search to find others.
      </p>
    </template>
  </section>
</template>

<style scoped>
.tk-page { width: 100%; max-width: 1200px; margin-inline: auto; display: flex; flex-direction: column; gap: var(--space-24); }
.tk-head { display: flex; align-items: center; gap: var(--space-8); flex-wrap: wrap; }
.tk-chips { display: flex; gap: var(--space-8); }
.tk-search { flex: 1; min-width: 200px; }
.tk-list { list-style: none; margin: 0; padding: var(--space-8); display: flex; flex-direction: column; }
.tk-row { grid-template-columns: minmax(0, 1fr) auto; }
.tk-title { color: var(--ink); text-decoration: none; }
.tk-title:hover { text-decoration: underline; }
.tk-aside { flex-wrap: wrap; }
.tk-empty { padding: var(--space-24); display: flex; flex-direction: column; align-items: center; gap: var(--space-8); text-align: center; }
@media (max-width: 720px) { .tk-row { grid-template-columns: minmax(0, 1fr); } }
</style>
