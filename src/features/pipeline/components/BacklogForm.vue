<script setup lang="ts">
import type { JiraChoice, TrackerIssue } from '@/composables/useTrackerImport'
import type { JiraTicket } from '@/features/tickets'
import type { PipelineTask, Project, ProjectFolder, TaskAutonomy } from '@/types'
import { computed, onMounted, ref, watch } from 'vue'
import ApplicationPicker from '@/components/ApplicationPicker.vue'
import JiraChoices from '@/components/JiraChoices.vue'
import PairingHint from '@/components/PairingHint.vue'
import PermissionTemplatePicker from '@/components/PermissionTemplatePicker.vue'
import QuickCreateProjectPanel from '@/components/QuickCreateProjectPanel.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppFieldLabel from '@/components/ui/AppFieldLabel.vue'
import AppInput from '@/components/ui/AppInput.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { usePairing } from '@/composables/usePairing'
import { suggestFolders } from '@/composables/useProjectFolders'
import { useProjects } from '@/composables/useProjects'
import { useSpawners } from '@/composables/useSpawners'
import { toast } from '@/composables/useToast'
import { JiraChoiceError, linkTicket, useTrackerImport } from '@/composables/useTrackerImport'
import { createTask, refreshTask, setTaskApplications } from '@/features/pipeline/composables/useTasks'
import { errorMessage } from '@/utils/errorMessage'
import { derivedSlugHint } from '@/utils/slugHint'
import { TASK_AUTONOMY_OPTIONS, TASK_PRIORITY_OPTIONS } from '@/utils/taskOptions'
import { slugFollowingName } from '@/utils/validation'

/** The ticket from the ticket list that this task is for. */
const props = defineProps<{ ticket?: JiraTicket }>()
const emit = defineEmits<{
  createdAndRefine: [task: PipelineTask]
}>()

type PermissionTemplateId = 'research_only' | 'test_only' | 'review_only' | 'feature_implementation'

const { projects, refetch } = useProjects()
const { spawners } = useSpawners()

const projectChoice = ref<string>('')
const showCreate = ref(false)
const title = ref('')
const slug = ref('')
const slugTouched = ref(false)
const description = ref('')
const cwd = ref('')
const priority = ref<'high' | 'medium' | 'low'>('medium')
const selectedTemplate = ref<PermissionTemplateId | null>('feature_implementation')
const selectedSpawnerId = ref<string>('')
const autonomy = ref<TaskAutonomy>('spec_gated')
const selectedApplications = ref<string[]>([])
const { paired } = usePairing()
const folderSuggestions = ref<ProjectFolder[]>([])
const isSubmitting = ref(false)
const importRef = ref('')
const isImporting = ref(false)
const jiraChoices = ref<JiraChoice[]>([])
const { fetchIssue } = useTrackerImport()
// The ticket the new task gets linked to.
const linked = ref<TrackerIssue | null>(null)

const sortedProjects = computed(() =>
  projects.value.slice().sort((a, b) => a.name.localeCompare(b.name)),
)

const projectOptions = computed(() => [
  ...sortedProjects.value.map(p => ({ value: p.id, label: p.name })),
  { value: '__create__', label: '+ Create new project…' },
])

const spawnerOptions = computed(() => [
  { value: '', label: projectChoice.value && projectChoice.value !== '__create__' ? 'Project default' : 'Claude default' },
  ...spawners.value.map(s => ({ value: s.id, label: `${s.name}${s.builtIn ? ' (built-in)' : ''}` })),
])

const canSubmit = computed(() =>
  !!title.value.trim()
  && !!slug.value.trim()
  && !!cwd.value.trim()
  && !!projectChoice.value
  && projectChoice.value !== '__create__'
  && !isSubmitting.value,
)

watch(projectChoice, async (v) => {
  if (v === '__create__') {
    showCreate.value = true
    return
  }
  showCreate.value = false
  if (!v) {
    folderSuggestions.value = []
    return
  }
  try {
    const suggestions = await suggestFolders(v)
    folderSuggestions.value = suggestions
    const def = suggestions.find(f => f.isDefault) ?? suggestions[0]
    if (def && !cwd.value.trim())
      cwd.value = def.path
  }
  catch {
    folderSuggestions.value = []
  }
})

// Watching the flag too is what hands the slug back when the field is emptied.
// Both sources flush together, after the input event's own v-model write, which
// runs before the handler on a native input and after it on AppInput.
watch([title, slugTouched], ([v, touched]) => {
  slug.value = slugFollowingName(v, slug.value, touched)
})

function onSlugInput(e: Event): void {
  slugTouched.value = (e.target as HTMLInputElement).value.length > 0
}

const slugHint = derivedSlugHint('title')

// Which connections fit depends on both.
watch([importRef, projectChoice], () => {
  jiraChoices.value = []
})

async function importFromIssue(connectionId?: string): Promise<void> {
  const ref = importRef.value.trim()
  if (!ref || isImporting.value)
    return
  isImporting.value = true
  jiraChoices.value = []
  try {
    const projectId = projectChoice.value === '__create__' ? '' : projectChoice.value
    const iss = await fetchIssue(ref, projectId || undefined, connectionId)
    slugTouched.value = false
    title.value = iss.title
    linked.value = iss
    const sourceLink = `\n\nSource: ${iss.url}`
    description.value = iss.body ? iss.body + sourceLink : iss.url
  }
  catch (err: unknown) {
    if (err instanceof JiraChoiceError)
      jiraChoices.value = err.choices
    else
      toast.error(errorMessage(err, 'Failed to fetch issue'))
  }
  finally {
    isImporting.value = false
  }
}

const waitsForProject = ref(false)
onMounted(() => {
  if (!props.ticket)
    return
  importRef.value = props.ticket.url
  const allowed = props.ticket.allowedProjects
  waitsForProject.value = allowed.length > 0
  if (allowed.length === 1)
    projectChoice.value = allowed[0]
  else if (!allowed.length)
    void importFromIssue(props.ticket.connectionId)
})
watch(projectChoice, (id) => {
  if (!waitsForProject.value || !props.ticket?.allowedProjects.includes(id))
    return
  waitsForProject.value = false
  void importFromIssue(props.ticket.connectionId)
})

function onProjectCreated(p: Project): void {
  showCreate.value = false
  void refetch?.()
  projectChoice.value = p.id
}

function onQuickCreateCancel(): void {
  showCreate.value = false
  projectChoice.value = ''
}

async function buildTask(): Promise<PipelineTask | null> {
  if (isSubmitting.value)
    return null
  const t = title.value.trim()
  const s = slug.value.trim()
  const c = cwd.value.trim()
  if (!t || !s) {
    toast.error('Title and slug are required, and a project must be selected.')
    return null
  }
  if (!c) {
    toast.error('Selected project has no folder configured.')
    return null
  }
  isSubmitting.value = true
  try {
    const projectId = projectChoice.value
    const task = await createTask({
      slug: s,
      title: t,
      description: description.value.trim() || undefined,
      cwd: c,
      priority: priority.value,
      template: selectedTemplate.value ?? undefined,
      projectId,
      autonomy: autonomy.value,
      ...(selectedSpawnerId.value ? { spawnerId: selectedSpawnerId.value } : {}),
    })
    if (selectedApplications.value.length) {
      // The task exists by now, so a failure here must not look like a failed create.
      await setTaskApplications(task.id, selectedApplications.value).catch((err: unknown) =>
        toast.error(`The task was created without its applications: ${errorMessage(err)}. Tick them in its Details.`))
    }
    if (linked.value) {
      await linkTicket(task.id, linked.value.url, linked.value.connectionId).then(() => refreshTask(task.id)).catch((err: unknown) =>
        toast.error(`The task was created without its ticket: ${errorMessage(err)}. Link it in its Details.`))
    }
    return task
  }
  catch (err: unknown) {
    toast.error(errorMessage(err, 'Failed to create task'))
    return null
  }
  finally {
    isSubmitting.value = false
  }
}

async function onCreateAndRefine(): Promise<void> {
  const task = await buildTask()
  if (task)
    emit('createdAndRefine', task)
}
</script>

<template>
  <form data-testid="backlog-form" class="space-y-4" @submit.prevent="onCreateAndRefine">
    <div class="flex flex-col gap-1">
      <AppFieldLabel for="backlog-project">
        Project
      </AppFieldLabel>
      <AppSelect
        id="backlog-project"
        v-model="projectChoice"
        :options="projectOptions"
        placeholder="Choose a project"
        data-testid="backlog-project-select"
        class="w-full"
      />
    </div>

    <div v-if="showCreate" data-testid="quick-create-panel">
      <QuickCreateProjectPanel
        :spawners="spawners"
        @created="onProjectCreated"
        @cancel="onQuickCreateCancel"
      />
    </div>

    <div class="flex flex-col gap-1">
      <AppFieldLabel for="backlog-import">
        Import from issue
      </AppFieldLabel>
      <div class="flex gap-2 items-stretch">
        <AppInput
          id="backlog-import"
          v-model="importRef"
          placeholder="github.com/owner/repo/issues/1 · KEY-123 · owner/repo#1"
          class="flex-1"
          data-testid="import-ref-input"
        />
        <AppButton
          type="button"
          variant="secondary"
          :disabled="!importRef.trim() || isImporting"
          :aria-busy="isImporting"
          data-testid="import-ref-fetch"
          @click="importFromIssue()"
        >
          {{ isImporting ? 'Fetching…' : 'Fetch' }}
        </AppButton>
      </div>
      <JiraChoices :choices="jiraChoices" @choose="importFromIssue" />
      <p v-if="linked" class="k-field__hint flex items-center gap-2" role="status" data-testid="import-linked">
        <span>The task will be linked to <a :href="linked.url" target="_blank" rel="noopener noreferrer" class="underline">{{ linked.key }}</a>.</span>
        <AppButton size="sm" data-testid="import-unlink" @click="linked = null">
          Don't link
        </AppButton>
      </p>
      <p v-else-if="waitsForProject" class="k-field__hint" role="status" data-testid="import-waits">
        Choose a project to import {{ ticket?.key }}. Its Jira connection is limited to some projects.
      </p>
    </div>

    <div class="flex flex-col gap-1">
      <AppFieldLabel for="details-title">
        Title
      </AppFieldLabel>
      <AppInput
        id="details-title"
        v-model="title"
        data-testid="details-title"
        placeholder="What should the agent do?"
      />
    </div>

    <div class="flex flex-col gap-1">
      <AppFieldLabel for="details-slug">
        Slug
      </AppFieldLabel>
      <AppInput
        id="details-slug"
        v-model="slug"
        data-testid="details-slug"
        aria-describedby="details-slug-hint"
        placeholder="task-slug"
        class="font-mono"
        @input="onSlugInput"
      />
      <p id="details-slug-hint" data-testid="details-slug-hint" class="text-[0.6875rem] text-fg-faint">
        {{ slugHint }}
      </p>
    </div>

    <AppInput v-model="description" type="textarea" :rows="3" label="Description" placeholder="Additional context (optional)" />

    <div class="grid grid-cols-2 gap-3">
      <div class="flex flex-col gap-1">
        <AppFieldLabel for="details-priority">
          Priority
        </AppFieldLabel>
        <AppSelect
          id="details-priority"
          v-model="priority"
          :options="TASK_PRIORITY_OPTIONS"
          class="w-full"
        />
      </div>

      <div class="flex flex-col gap-1">
        <AppFieldLabel for="details-spawner">
          Spawner
        </AppFieldLabel>
        <AppSelect
          id="details-spawner"
          v-model="selectedSpawnerId"
          :options="spawnerOptions"
          class="w-full"
        />
      </div>
    </div>

    <div class="flex flex-col gap-1">
      <AppFieldLabel for="details-autonomy">
        Autonomy
      </AppFieldLabel>
      <AppSelect
        id="details-autonomy"
        v-model="autonomy"
        :options="TASK_AUTONOMY_OPTIONS"
        data-testid="details-autonomy"
        class="w-full"
      />
    </div>

    <PermissionTemplatePicker v-model="selectedTemplate" />

    <ApplicationPicker
      v-model="selectedApplications"
      :disabled="!paired"
      hint="MCP servers this task may use, such as a mailbox. Its stages get them, the refinement chat does not."
    >
      <PairingHint v-if="paired === false" neutral instead="Only a paired browser can choose them." />
    </ApplicationPicker>

    <div class="flex justify-end">
      <AppButton
        variant="primary"
        :disabled="!canSubmit"
        :aria-busy="isSubmitting"
        data-testid="details-submit-refine"
        @click="onCreateAndRefine"
      >
        {{ isSubmitting ? 'Creating…' : 'Create & Refine' }}
      </AppButton>
    </div>
  </form>
</template>
