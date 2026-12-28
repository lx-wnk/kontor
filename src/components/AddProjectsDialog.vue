<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { createProjectWithFolders, fetchProjectSuggestions, freeSlug, projectForFolder } from '@/composables/projectSuggestions'
import { useProjects } from '@/composables/useProjects'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSpawners } from '@/composables/useSpawners'
import { toast } from '@/composables/useToast'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate, homeRelative } from '@/utils/format'
import { MAX_PROJECT_NAME_CHARS } from '@/utils/validation'
import ChooseFolders from './ChooseFolders.vue'
import AppButton from './ui/AppButton.vue'
import AppIcon from './ui/AppIcon.vue'
import AppModal from './ui/AppModal.vue'
import AppModalHeader from './ui/AppModalHeader.vue'
import AppSelect from './ui/AppSelect.vue'

/** Two steps: which folders, then what the projects are called. Mounted while open. */
const emit = defineEmits<{ close: [], added: [count: number] }>()

// `suggested`: the name Kontor gave; one the user typed stays.
interface Row { path: string, name: string, suggested: string, detail: string, on: boolean }

const { projects, refetch } = useProjects({ autoStart: false })
const { spawners } = useSpawners()
const { homedir, loadServerConfig } = useServerConfig()

const step = ref<1 | 2>(1)
const rows = ref<Row[]>([])
const loading = ref(true)
const error = ref('')
const together = ref(false)
const sharedName = ref('')
let suggestedShared = ''
const spawnerId = ref('')
const adding = ref(false)
const body = ref<HTMLElement | null>(null)

const picked = computed(() => rows.value.filter(r => r.on))
const count = computed(() => together.value ? 1 : picked.value.length)
const named = computed(() => together.value ? !!sharedName.value.trim() : picked.value.every(r => r.name.trim()))
const spawnerOptions = computed(() => [
  { value: '', label: 'Kontor\'s default' },
  ...spawners.value.map(s => ({ value: s.id, label: s.name })),
])

const folderName = (path: string) => path.split('/').at(-1) || path

async function load() {
  try {
    const found = await fetchProjectSuggestions()
    rows.value.push(...found.filter(s => !rows.value.some(r => r.path === s.path)).map(s => ({
      path: s.path,
      name: s.name,
      suggested: s.name,
      detail: `${formatRelativeThenDate(s.lastUsed)}, ${s.sessions === 1 ? '1 session' : `${s.sessions} sessions`}`,
      on: false,
    })))
  }
  catch (e) {
    error.value = errorMessage(e)
  }
  finally {
    loading.value = false
  }
}

function addChosen(paths: string[]) {
  for (const path of paths) {
    const owner = projects.value.find(p => p.folders?.some(f => f.path === path))
    if (owner) {
      toast.info(`${homeRelative(path, homedir.value)} is in ${owner.name} already.`)
      continue
    }
    const known = rows.value.find(r => r.path === path)
    if (known)
      known.on = true
    else
      rows.value.unshift({ path, name: folderName(path), suggested: folderName(path), detail: 'chosen by you', on: true })
  }
}

function toNames() {
  // Told apart from each other and from the projects there are.
  const taken: { name: string, slug: string }[] = [...projects.value]
  for (const r of picked.value) {
    const p = projectForFolder({ name: folderName(r.path), path: r.path }, taken)
    if (r.name === r.suggested)
      r.name = p.name
    r.suggested = p.name
    taken.push(p)
  }
  if (sharedName.value === suggestedShared)
    sharedName.value = picked.value[0].name
  suggestedShared = picked.value[0].name
  step.value = 2
}

async function add() {
  adding.value = true
  const known: { slug: string }[] = [...projects.value]
  const jobs = together.value
    ? [{ name: sharedName.value.trim(), rows: picked.value }]
    : picked.value.map(r => ({ name: r.name.trim(), rows: [r] }))
  let added = 0
  for (const job of jobs) {
    const slug = freeSlug(job.name, known)
    try {
      await createProjectWithFolders({ name: job.name, slug, defaultSpawnerId: spawnerId.value || null }, job.rows.map(r => r.path))
      known.push({ slug })
      added++
      rows.value = rows.value.filter(r => !job.rows.includes(r))
    }
    catch (e) {
      toast.error(`${job.name} was not added: ${errorMessage(e)}`)
    }
  }
  await refetch()
  adding.value = false
  if (added > 0) {
    toast.success(added === 1 ? 'Project added.' : `${added} projects added.`)
    emit('added', added)
  }
  // What failed stays in the dialog.
  if (added === jobs.length)
    emit('close')
}

// The button that was pressed is gone in the other step, and with it the focus.
watch(step, () => nextTick(() => body.value?.focus()))

onMounted(() => {
  void load()
  void loadServerConfig()
})
</script>

<template>
  <AppModal open width="640px" :z-index="210" labelled-by="add-projects-title" @close="emit('close')">
    <AppModalHeader id="add-projects-title" :title="step === 1 ? 'Which folders?' : count === 1 ? 'Your new project' : `Your ${count} new projects`" @close="emit('close')" />
    <div ref="body" class="k-dialog__body pt-4 outline-none" tabindex="-1" data-testid="add-projects">
      <template v-if="step === 1">
        <p class="text-[var(--ink-soft)]">
          As soon as there is a project, Kontor starts agents only in project folders.
        </p>
        <ChooseFolders @chosen="addChosen" />
        <p v-if="error" class="k-field__error" role="alert">
          The folders of your Claude sessions could not be read: {{ error }}
        </p>
        <p v-else-if="loading" class="small muted" role="status">
          Looking through your Claude sessions…
        </p>
        <p v-else-if="rows.length === 0" class="small muted">
          Your Claude sessions hold no folder that is not in a project already.
        </p>
        <ul v-if="rows.length > 0" class="k-list" aria-label="Folders">
          <li v-for="r in rows" :key="r.path">
            <label class="k-list__row cursor-pointer">
              <input v-model="r.on" type="checkbox" class="accent-accent shrink-0">
              <span class="min-w-0 flex-1">
                <span class="block mono break-all">{{ homeRelative(r.path, homedir) }}</span>
                <span class="block small muted">{{ r.detail }}</span>
              </span>
            </label>
          </li>
        </ul>
      </template>
      <template v-else>
        <div v-if="picked.length > 1" class="flex flex-wrap gap-2" role="group" aria-label="Projects from these folders">
          <button type="button" class="k-chip" :aria-pressed="!together" @click="together = false">
            One project per folder
          </button>
          <button type="button" class="k-chip" :aria-pressed="together" data-testid="add-projects-together" @click="together = true">
            All folders in one project
          </button>
        </div>
        <label v-if="together" class="k-field">
          <span class="k-field__label">Name</span>
          <input v-model="sharedName" class="k-input" :maxlength="MAX_PROJECT_NAME_CHARS">
        </label>
        <ul class="k-list" aria-label="Projects">
          <li v-for="r in picked" :key="r.path" class="k-list__row flex-wrap">
            <input
              v-if="!together"
              v-model="r.name"
              class="k-input flex-1 basis-40"
              :maxlength="MAX_PROJECT_NAME_CHARS"
              :aria-label="`Name for ${homeRelative(r.path, homedir)}`"
            >
            <AppIcon v-else name="folder" />
            <span class="mono muted flex-1 basis-40 break-all">{{ homeRelative(r.path, homedir) }}</span>
          </li>
        </ul>
        <div class="k-field">
          <label class="k-field__label" for="add-projects-spawner">Default spawner</label>
          <AppSelect id="add-projects-spawner" v-model="spawnerId" :options="spawnerOptions" class="w-full" />
          <span class="k-field__hint">The agent that works there. You can change everything later.</span>
        </div>
      </template>
    </div>
    <div class="k-dialog__foot items-center">
      <template v-if="step === 1">
        <span class="mr-auto text-[var(--ink-soft)]" role="status">{{ picked.length }} selected</span>
        <AppButton variant="ghost" @click="emit('close')">
          Cancel
        </AppButton>
        <AppButton variant="primary" data-testid="add-projects-next" :disabled="picked.length === 0" @click="toNames">
          Next
        </AppButton>
      </template>
      <template v-else>
        <AppButton variant="ghost" class="mr-auto" :disabled="adding" @click="step = 1">
          Back
        </AppButton>
        <AppButton variant="primary" data-testid="add-projects-add" :disabled="adding || !named || picked.length === 0" @click="add">
          {{ adding ? 'Adding…' : count === 1 ? 'Add project' : `Add ${count} projects` }}
        </AppButton>
      </template>
    </div>
  </AppModal>
</template>
