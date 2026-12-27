<script setup lang="ts">
import type { ProjectSuggestion } from '@/composables/projectSuggestions'
import { computed, onMounted, ref } from 'vue'
import { createProjectWithFolder, fetchProjectSuggestions, projectForFolder } from '@/composables/projectSuggestions'
import { useProjects } from '@/composables/useProjects'
import { useServerConfig } from '@/composables/useServerConfig'
import { toast } from '@/composables/useToast'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate, homeRelative } from '@/utils/format'
import AppButton from './ui/AppButton.vue'

/** Folders of past Claude Code sessions to add as projects. The slot shows when there are none. */
defineProps<{ collapsed?: boolean }>()

const { projects, refetch } = useProjects({ autoStart: false })
const { homedir, loadServerConfig } = useServerConfig()

const suggestions = ref<ProjectSuggestion[]>([])
const loading = ref(true)
const error = ref('')
const picked = ref<string[]>([])
const adding = ref(false)

const addLabel = computed(() => {
  if (adding.value)
    return 'Adding...'
  const n = picked.value.length
  return n === 0 ? 'Add projects' : `Add ${n} ${n === 1 ? 'project' : 'projects'}`
})

async function load(): Promise<void> {
  try {
    suggestions.value = await fetchProjectSuggestions()
    error.value = ''
  }
  catch (e) {
    error.value = errorMessage(e)
  }
  finally {
    loading.value = false
  }
}

async function add(): Promise<void> {
  adding.value = true
  const known: { name: string, slug: string }[] = [...projects.value]
  for (const s of suggestions.value.filter(s => picked.value.includes(s.path))) {
    const project = projectForFolder(s, known)
    try {
      await createProjectWithFolder(project, s.path)
      known.push(project)
      picked.value = picked.value.filter(p => p !== s.path)
    }
    catch (e) {
      toast.error(`${s.name} was not added: ${errorMessage(e)}`)
    }
  }
  await Promise.all([load(), refetch()])
  adding.value = false
}

onMounted(() => {
  void load()
  void loadServerConfig()
})
</script>

<template>
  <p v-if="loading" class="text-xs text-fg-mute" role="status">
    Looking through your Claude sessions...
  </p>
  <p v-else-if="error" class="text-xs text-danger-text" role="alert">
    The folders of your Claude sessions could not be read: {{ error }}
  </p>
  <slot v-else-if="suggestions.length === 0" />
  <details v-else :open="!collapsed" data-testid="project-suggestions" class="text-[0.8125rem]">
    <summary class="cursor-pointer text-fg">
      {{ suggestions.length === 1 ? '1 folder' : `${suggestions.length} folders` }} from your Claude sessions not in a project yet
    </summary>
    <form class="flex flex-col gap-3 mt-3" @submit.prevent="add">
      <ul class="list-none m-0 p-0 max-h-52 overflow-y-auto border border-line rounded">
        <li v-for="s in suggestions" :key="s.path" class="border-b border-line last:border-b-0">
          <label class="flex items-start gap-2.5 px-3 py-2 cursor-pointer hover:bg-info-soft">
            <input v-model="picked" type="checkbox" :value="s.path" :disabled="adding" class="mt-1 accent-accent shrink-0">
            <span class="min-w-0 flex-1">
              <span class="block font-semibold text-fg truncate">{{ s.name }}</span>
              <span class="block font-mono text-xs text-fg-mute break-all">{{ homeRelative(s.path, homedir) }}</span>
            </span>
            <span class="text-xs text-fg-mute text-right shrink-0">
              {{ s.sessions === 1 ? '1 session' : `${s.sessions} sessions` }}<br>{{ formatRelativeThenDate(s.lastUsed) }}
            </span>
          </label>
        </li>
      </ul>
      <p class="text-xs text-fg-mute">
        As soon as there is a project, Kontor starts agents only in project folders.
      </p>
      <div>
        <AppButton type="submit" variant="primary" data-testid="project-suggestions-add" :disabled="adding || picked.length === 0">
          {{ addLabel }}
        </AppButton>
      </div>
    </form>
  </details>
</template>
