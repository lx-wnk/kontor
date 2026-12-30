<script setup lang="ts">
import type { DraftFolder, ProjectDraft } from '../projectDrafts'
import type { Project, PullRequestMerge, TicketUpdates } from '@/types'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import ChooseFolders from '@/components/ChooseFolders.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { createFolder, deleteFolder, fetchProjectFolders, updateFolder } from '@/composables/useProjectFolders'
import { deleteProject, updateProject, useProjects } from '@/composables/useProjects'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSpawners } from '@/composables/useSpawners'
import { toast } from '@/composables/useToast'
import { useProjectPipelineConfig } from '@/features/pipeline'
import { errorMessage } from '@/utils/errorMessage'
import { homeRelative } from '@/utils/format'
import { SLUG_FORMAT_HINT } from '@/utils/slugHint'
import { MAX_DESCRIPTION_CHARS, MAX_PROJECT_NAME_CHARS } from '@/utils/validation'
import { projectDrafts } from '../projectDrafts'
import StageSettings from './StageSettings.vue'

const props = defineProps<{ project: Project }>()
const emit = defineEmits<{ back: [], deleted: [] }>()

const { refetch } = useProjects({ autoStart: false })
const { spawners } = useSpawners()
const { homedir } = useServerConfig()
const pipeline = useProjectPipelineConfig()

function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T
}
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

const TABS = ['general', 'folders', 'pipeline'] as const
type Tab = typeof TABS[number]
const TAB_LABELS: Record<Tab, string> = { general: 'General', folders: 'Folders', pipeline: 'Pipeline' }
const tab = ref<Tab>('general')
const tabButtons = ref<HTMLButtonElement[]>([])

const saved = ref<ProjectDraft | null>(null)
const draft = ref<ProjectDraft | null>(null)
const loadError = ref('')
const saving = ref(false)
const confirmingDelete = ref(false)

const dirty = computed(() => !same(draft.value, saved.value))
const spawnerOptions = computed(() => [
  { value: '', label: 'Kontor\'s default' },
  ...spawners.value.map(s => ({ value: s.id, label: s.name })),
])
const TICKET_UPDATE_OPTIONS: { value: TicketUpdates, label: string }[] = [
  { value: '', label: 'Write nothing' },
  { value: 'comments', label: 'Comment the pull request and the merge' },
  { value: 'full', label: 'Comment, and change the status' },
]
const PR_MERGE_OPTIONS: { value: PullRequestMerge, label: string }[] = [
  { value: '', label: 'Never' },
  { value: 'squash', label: 'After my approval, squash into one commit' },
  { value: 'merge', label: 'After my approval, with a merge commit' },
  { value: 'rebase', label: 'After my approval, rebase' },
]
const ALLOW_PUSH_OPTIONS = [
  { value: '', label: 'Follow the setting git.allowPush' },
  { value: 'true', label: 'Open automatically' },
  { value: 'false', label: 'Only when I click' },
]

async function load() {
  const kept = projectDrafts[props.project.id]
  if (kept) {
    saved.value = clone(kept.saved)
    draft.value = clone(kept.draft)
    return
  }
  loadError.value = ''
  try {
    const p = props.project
    const [folders] = await Promise.all([fetchProjectFolders(p.id), pipeline.fetch(p.id)])
    if (!pipeline.config.value)
      throw new Error(pipeline.error.value ?? 'no answer from Kontor')
    saved.value = {
      form: {
        name: p.name,
        slug: p.slug,
        description: p.description ?? '',
        color: p.color ?? '',
        defaultSpawnerId: p.defaultSpawnerId ?? '',
        setupCommand: p.setupCommand ?? '',
        checkCommand: p.checkCommand ?? '',
        startCommand: p.startCommand ?? '',
        vaultFolder: p.vaultFolder ?? '',
        ticketUpdates: p.ticketUpdates ?? '',
        prMerge: p.prMerge ?? '',
        allowPush: p.allowPush == null ? '' : p.allowPush ? 'true' : 'false',
      },
      folders: folders.map(f => ({ id: f.id, path: f.path, label: f.label ?? '', isDefault: f.isDefault })),
      stages: { stageModels: pipeline.config.value.stageModels, stageSpawners: pipeline.config.value.stageSpawners },
    }
    draft.value = clone(saved.value)
  }
  catch (e) {
    loadError.value = errorMessage(e)
  }
}

function keepDraft() {
  if (draft.value && saved.value && dirty.value)
    projectDrafts[props.project.id] = { draft: clone(draft.value), saved: clone(saved.value) }
  else
    delete projectDrafts[props.project.id]
}
watch([draft, saved], keepDraft, { deep: true })

function selectTabByKey(e: KeyboardEvent, i: number) {
  const next = ({ ArrowRight: (i + 1) % TABS.length, ArrowLeft: (i + TABS.length - 1) % TABS.length } as Record<string, number | undefined>)[e.key]
  if (next === undefined)
    return
  e.preventDefault()
  tab.value = TABS[next]
  void nextTick(() => tabButtons.value[next]?.focus())
}

function addFolders(paths: string[]) {
  const folders = draft.value!.folders
  for (const path of paths) {
    if (folders.some(f => f.path === path)) {
      toast.info(`${homeRelative(path, homedir.value)} is in this project already.`)
      continue
    }
    folders.push({ path, label: '', isDefault: folders.length === 0 })
  }
}

function setDefault(folder: DraftFolder) {
  for (const f of draft.value!.folders)
    f.isDefault = f === folder
}

function removeFolder(folder: DraftFolder) {
  const rest = draft.value!.folders.filter(f => f !== folder)
  if (folder.isDefault && rest[0])
    rest[0].isDefault = true
  draft.value!.folders = rest
}

// Each step moves what it stored into `saved`, so after a failure only the rest is still unsaved.
async function saveForm(d: ProjectDraft, s: ProjectDraft) {
  const { name, slug, allowPush, ...optional } = d.form
  const changes: Parameters<typeof updateProject>[1] = {}
  if (name.trim() !== s.form.name)
    changes.name = name.trim()
  if (slug.trim() !== s.form.slug)
    changes.slug = slug.trim()
  if (allowPush !== s.form.allowPush)
    changes.allowPush = allowPush === '' ? null : allowPush === 'true'
  for (const key of Object.keys(optional) as (keyof typeof optional)[]) {
    if (optional[key].trim() !== s.form[key])
      changes[key] = optional[key].trim() || null
  }
  if (Object.keys(changes).length > 0)
    await updateProject(props.project.id, changes)
  for (const key of ['name', 'slug', ...Object.keys(optional)] as ('name' | 'slug' | keyof typeof optional)[])
    d.form[key] = d.form[key].trim()
  s.form = clone(d.form)
}

async function saveFolders(d: ProjectDraft, s: ProjectDraft) {
  for (const gone of s.folders.filter(f => !d.folders.some(x => x.id === f.id))) {
    await deleteFolder(props.project.id, gone.id!)
    s.folders = s.folders.filter(f => f !== gone)
  }
  for (const f of d.folders) {
    const before = s.folders.find(x => x.id === f.id)
    if (f.id && same(before, f))
      continue
    f.label = f.label.trim()
    const input = { path: f.path, label: f.label || null, isDefault: f.isDefault }
    if (f.id)
      await updateFolder(props.project.id, f.id, input)
    else
      f.id = (await createFolder(props.project.id, input)).id
    if (before)
      Object.assign(before, f)
    else
      s.folders.push({ ...f })
  }
  s.folders = clone(d.folders)
}

async function save() {
  const d = draft.value!
  const s = saved.value!
  if (!d.form.name.trim() || !d.form.slug.trim()) {
    tab.value = 'general'
    toast.error('Name and slug are required.')
    return
  }
  saving.value = true
  try {
    await saveForm(d, s)
    await saveFolders(d, s)
    if (!same(d.stages, s.stages)) {
      await pipeline.save(props.project.id, d.stages)
      if (pipeline.error.value)
        throw new Error(pipeline.error.value)
      s.stages = clone(d.stages)
    }
    toast.success(`Project ${d.form.name} saved.`)
  }
  catch (e) {
    toast.error(`Not everything was saved: ${errorMessage(e)}`)
  }
  finally {
    saving.value = false
    // The watcher is gone when the user left meanwhile.
    keepDraft()
  }
  await refetch()
}

async function remove() {
  try {
    await deleteProject(props.project.id)
    delete projectDrafts[props.project.id]
    draft.value = saved.value = null
    toast.success(`Project ${props.project.name} deleted.`)
    emit('deleted')
  }
  catch (e) {
    confirmingDelete.value = false
    toast.error(errorMessage(e))
  }
}

onMounted(load)
</script>

<template>
  <div class="flex flex-col gap-6 flex-1" :inert="saving">
    <div>
      <button type="button" class="k-btn k-btn--ghost -ml-2" data-testid="proj-back" @click="emit('back')">
        <span aria-hidden="true">‹</span> All projects
      </button>
      <h3 class="title mt-2">
        {{ project.name }}
      </h3>
    </div>
    <div v-if="loadError" class="k-notice k-notice--danger items-center" role="alert">
      <span class="flex-1">The project could not be read: {{ loadError }}</span>
      <AppButton size="sm" @click="load">
        Try again
      </AppButton>
    </div>
    <p v-else-if="!draft" class="small muted" role="status">
      Loading…
    </p>
    <template v-else>
      <div role="tablist" aria-label="Project settings" class="flex gap-1 border-b border-line">
        <button
          v-for="(t, i) in TABS"
          :id="`proj-tab-${t}`"
          :key="t"
          ref="tabButtons"
          type="button"
          role="tab"
          :data-testid="`proj-tab-${t}`"
          :aria-selected="tab === t"
          aria-controls="proj-panel"
          :tabindex="tab === t ? 0 : -1"
          class="px-3 py-2 text-sm border-b-2 -mb-px cursor-pointer"
          :class="tab === t ? 'border-accent text-fg font-medium' : 'border-transparent text-fg-mute hover:text-fg'"
          @click="tab = t"
          @keydown="selectTabByKey($event, i)"
        >
          {{ TAB_LABELS[t] }}<template v-if="t === 'folders'">
            ({{ draft.folders.length }})
          </template>
        </button>
      </div>

      <div id="proj-panel" role="tabpanel" :aria-labelledby="`proj-tab-${tab}`" class="flex flex-col gap-4 flex-1">
        <template v-if="tab === 'general'">
          <div class="proj-grid">
            <label class="k-field">
              <span class="k-field__label">Name</span>
              <input id="proj-name" v-model="draft.form.name" class="k-input" data-testid="proj-name" required :maxlength="MAX_PROJECT_NAME_CHARS">
            </label>
            <div class="k-field">
              <label class="k-field__label" for="proj-spawner">Default spawner</label>
              <AppSelect id="proj-spawner" v-model="draft.form.defaultSpawnerId" :options="spawnerOptions" class="w-full" />
            </div>
          </div>
          <label class="k-field">
            <span class="k-field__label">Description</span>
            <input id="proj-desc" v-model="draft.form.description" class="k-input" :maxlength="MAX_DESCRIPTION_CHARS">
          </label>
          <div class="k-field">
            <label class="k-field__label" for="proj-setup">Setup command</label>
            <input id="proj-setup" v-model="draft.form.setupCommand" class="k-input k-input--mono" placeholder="pnpm install" aria-describedby="proj-setup-hint">
            <span id="proj-setup-hint" class="k-field__hint">Runs once in every new worktree. Empty: nothing runs.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-check">Check command</label>
            <input id="proj-check" v-model="draft.form.checkCommand" class="k-input k-input--mono" data-testid="proj-check" placeholder="pnpm lint && pnpm test" aria-describedby="proj-check-hint">
            <span id="proj-check-hint" class="k-field__hint">Kontor runs it itself after every implementation, in the task's folder. The review starts only once it passes; what it printed goes back to the agent. Empty: the agent's word counts.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-start">Start command</label>
            <input id="proj-start" v-model="draft.form.startCommand" class="k-input k-input--mono" data-testid="proj-start" placeholder="pnpm dev --port $PORT" aria-describedby="proj-start-hint">
            <span id="proj-start-hint" class="k-field__hint">Starts the app after every implementation, so the task can show a picture of the result. The app has to answer on the port in $PORT; Kontor stops it afterwards. Empty: no picture.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-tickets">Tickets</label>
            <AppSelect id="proj-tickets" v-model="draft.form.ticketUpdates" :options="TICKET_UPDATE_OPTIONS" class="w-full" />
            <span class="k-field__hint">What Kontor writes into the Jira ticket or GitHub issue a task is linked to, for work that starts from now on. With the status, a ticket is in progress once the work begins and finished after the merge, when no other task for it is open.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-allow-push">Pull request of a finished task</label>
            <AppSelect id="proj-allow-push" v-model="draft.form.allowPush" :options="ALLOW_PUSH_OPTIONS" class="w-full" />
            <span class="k-field__hint">Automatically: Kontor pushes the branch and opens the pull request when a task finishes, and the project's agents may run git push. It does not merge.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-pr-merge">Merge pull requests on GitHub</label>
            <AppSelect id="proj-pr-merge" v-model="draft.form.prMerge" :options="PR_MERGE_OPTIONS" class="w-full" />
            <span class="k-field__hint">You approve each pull request in its task. Kontor merges it with your gh login once all checks are green, and only the commits you approved.</span>
          </div>
          <div class="k-field">
            <label class="k-field__label" for="proj-vault-folder">Vault folder</label>
            <input id="proj-vault-folder" v-model="draft.form.vaultFolder" class="k-input k-input--mono" data-testid="proj-vault-folder" placeholder="work/my-project" aria-describedby="proj-vault-hint">
            <span id="proj-vault-hint" class="k-field__hint">Where this project's agents stand in the hub, as category/project. Empty: Kontor matches by name, then by folder.</span>
          </div>
          <div class="proj-grid">
            <div class="k-field">
              <label class="k-field__label" for="proj-slug">Slug</label>
              <input id="proj-slug" v-model="draft.form.slug" class="k-input k-input--mono" data-testid="proj-slug" required aria-describedby="proj-slug-hint">
              <span id="proj-slug-hint" class="k-field__hint" data-testid="proj-slug-hint">This project's lookup key: other records already point at it. {{ SLUG_FORMAT_HINT }}</span>
            </div>
            <div class="k-field">
              <label class="k-field__label" for="proj-color">Color</label>
              <input id="proj-color" type="color" class="h-8 w-12 rounded border border-line bg-card cursor-pointer p-0.5" :value="draft.form.color || '#3b82f6'" @input="draft.form.color = ($event.target as HTMLInputElement).value">
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-2 pt-4 border-t border-line">
            <template v-if="confirmingDelete">
              <span class="flex-1 basis-60">Delete {{ project.name }}? Its folders on disk stay.</span>
              <AppButton @click="confirmingDelete = false">
                Cancel
              </AppButton>
              <AppButton variant="danger" data-testid="proj-delete-confirm" @click="remove">
                Delete project
              </AppButton>
            </template>
            <AppButton v-else variant="outline" class="text-danger-text!" data-testid="proj-delete" @click="confirmingDelete = true">
              Delete project…
            </AppButton>
          </div>
        </template>

        <template v-else-if="tab === 'folders'">
          <p v-if="draft.folders.length === 0" class="muted">
            No folders. Agents need at least one to work in.
          </p>
          <ul v-else class="k-list" aria-label="Folders">
            <li v-for="f in draft.folders" :key="f.path" class="k-list__row flex-wrap">
              <AppIcon name="folder" />
              <span class="mono flex-1 basis-60 min-w-0 break-all">{{ homeRelative(f.path, homedir) }}</span>
              <input v-model="f.label" class="k-input w-36" placeholder="Label" :aria-label="`Label of ${f.path}`">
              <label class="flex items-center gap-2 cursor-pointer">
                <input type="radio" :name="`folder-default-${project.id}`" :checked="f.isDefault" class="accent-accent" @change="setDefault(f)">
                Default
              </label>
              <button type="button" class="k-btn k-btn--ghost k-btn--icon" :aria-label="`Remove ${f.path}`" title="Remove from the project" @click="removeFolder(f)">
                <AppIcon name="x" />
              </button>
            </li>
          </ul>
          <ChooseFolders @chosen="addFolders" />
        </template>

        <template v-else>
          <p class="text-[var(--ink-soft)]">
            Only what differs from the pipeline defaults. A model counts only for Claude spawners.
          </p>
          <StageSettings
            v-model:models="draft.stages.stageModels"
            v-model:spawners="draft.stages.stageSpawners"
            :id-prefix="`pp-${project.id}`"
            inherit-spawner="Inherit"
            inherit-model="Inherit"
          />
        </template>
      </div>

      <div v-if="dirty" class="set-save" role="region" aria-label="Unsaved changes">
        <span class="flex-1">Unsaved changes</span>
        <AppButton variant="ghost" :disabled="saving" @click="draft = clone(saved!)">
          Discard
        </AppButton>
        <AppButton variant="primary" data-testid="proj-save" :disabled="saving" @click="save">
          {{ saving ? 'Saving…' : 'Save' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>

<style scoped>
.proj-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(240px, 100%), 1fr)); gap: var(--space-16); }
.set-save { position: sticky; bottom: 0; z-index: 1; display: flex; align-items: center; gap: var(--space-8); margin: 0 calc(var(--space-16) * -1); padding: var(--space-16); background: var(--surface-1); border: 1px solid var(--line-strong); border-radius: var(--radius-lg); }
</style>
