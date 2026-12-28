<script setup lang="ts">
import type { Project } from '@/types'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import AddProjectsDialog from '@/components/AddProjectsDialog.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { fetchProjectSuggestions } from '@/composables/projectSuggestions'
import { useProjects } from '@/composables/useProjects'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSpawners } from '@/composables/useSpawners'
import { toast } from '@/composables/useToast'
import { homeRelative } from '@/utils/format'
import { projectDrafts } from '../projectDrafts'
import ProjectEditor from './ProjectEditor.vue'

const { projects, isLoading, error, refetch } = useProjects()
const { spawners } = useSpawners()
const { homedir, loadServerConfig } = useServerConfig()

const openId = ref<string | null>(null)
const opened = computed(() => projects.value.find(p => p.id === openId.value))
const adding = ref(false)
const root = ref<HTMLElement | null>(null)
// The button that was pressed is gone in the other view, and with it the focus.
watch(openId, () => nextTick(() => root.value?.focus()))
const unassigned = ref(0)

watch(error, (msg) => {
  if (msg)
    toast.error(msg)
})

const folderLine = (p: Project) => (p.folders ?? []).map(f => homeRelative(f.path, homedir.value)).join(', ')
const spawnerName = (p: Project) => spawners.value.find(s => s.id === p.defaultSpawnerId)?.name

async function countUnassigned() {
  // Only a hint; the dialog reports a failure.
  unassigned.value = await fetchProjectSuggestions().then(s => s.length, () => 0)
}

async function onDeleted() {
  openId.value = null
  await refetch()
  void countUnassigned()
}

onMounted(() => {
  void loadServerConfig()
  void countUnassigned()
})
</script>

<template>
  <div ref="root" class="flex flex-col flex-1 outline-none" tabindex="-1">
    <ProjectEditor v-if="opened" :key="opened.id" :project="opened" @back="openId = null" @deleted="onDeleted" />
    <div v-else class="flex flex-col gap-4">
      <div class="flex flex-wrap items-start justify-between gap-4">
        <p class="text-[var(--ink-soft)] flex-1 basis-60">
          A project groups folders. Its settings apply to every agent that works there.
        </p>
        <AppButton variant="primary" data-testid="proj-new" @click="adding = true">
          Add projects…
        </AppButton>
      </div>
      <p v-if="isLoading" class="small muted" role="status">
        Loading projects…
      </p>
      <p v-else-if="projects.length === 0" class="muted">
        No projects yet.
      </p>
      <ul v-else class="k-list" aria-label="Projects">
        <li v-for="p in projects" :key="p.id">
          <button type="button" class="k-list__row cursor-pointer" :data-testid="`proj-edit-${p.slug}`" @click="openId = p.id">
            <span class="shrink-0" :style="p.color ? { color: p.color } : undefined"><AppIcon name="folder" /></span>
            <span class="min-w-0 flex-1">
              <span class="block font-medium truncate">{{ p.name }}</span>
              <span class="block mono-small muted truncate">{{ folderLine(p) || 'No folders' }}</span>
            </span>
            <span v-if="projectDrafts[p.id]" class="k-pill k-pill--waiting">Unsaved changes</span>
            <span v-if="spawnerName(p)" class="k-pill k-pill--plain max-[720px]:hidden">{{ spawnerName(p) }}</span>
            <span class="shrink-0 text-[var(--ink-mute)]"><AppIcon name="chevron" /></span>
          </button>
        </li>
      </ul>
      <div v-if="unassigned > 0" class="k-notice k-notice--info items-center" data-testid="proj-unassigned">
        <span class="flex-1">{{ unassigned === 1 ? '1 folder' : `${unassigned} folders` }} with past Claude sessions {{ unassigned === 1 ? 'is' : 'are' }} in no project yet.</span>
        <AppButton size="sm" @click="adding = true">
          Look at {{ unassigned === 1 ? 'it' : 'them' }}
        </AppButton>
      </div>
      <AddProjectsDialog v-if="adding" @close="adding = false" @added="countUnassigned" />
    </div>
  </div>
</template>
