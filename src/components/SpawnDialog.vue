<script setup lang="ts">
import type { Project } from '../types'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { fetchProjectFolders } from '../composables/useProjectFolders'
import { useProjects } from '../composables/useProjects'
import { useSpawnDialog } from '../composables/useSpawnDialog'
import { useSpawners } from '../composables/useSpawners'
import { errorMessage } from '../utils/errorMessage'
import { SPAWN_STATUS_POLL_MS } from '../utils/sse'
import { SPAWN_AUTOCLOSE_MS } from '../utils/timing'
import QuickCreateProjectPanel from './QuickCreateProjectPanel.vue'
import AppButton from './ui/AppButton.vue'
import AppFieldLabel from './ui/AppFieldLabel.vue'
import AppInput from './ui/AppInput.vue'
import AppModal from './ui/AppModal.vue'
import AppModalHeader from './ui/AppModalHeader.vue'
import AppSelect from './ui/AppSelect.vue'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [], spawned: [pid: number] }>()

const { projects, isLoading: projectsLoading } = useProjects()
const { spawners } = useSpawners()

const sortedProjects = computed(() =>
  projects.value.slice().sort((a, b) => a.name.localeCompare(b.name)),
)

const dlg = useSpawnDialog({
  fetchFolders: fetchProjectFolders,
  lookupSpawner: id => spawners.value.find(s => s.id === id),
})

const projectChoice = ref<string>('')
const showQuickCreate = ref(false)
const prompt = ref('')
const systemPrompt = ref('')
type PermissionMode = 'default' | 'plan' | 'acceptEdits' | 'auto' | 'bypassPermissions' | 'dontAsk'
const permissionMode = ref<PermissionMode>('default')
const bypassConfirmed = ref(false)
const isSpawning = ref(false)
const errorMsg = ref('')
const spawnStatusMsg = ref('')

let errorTimer: ReturnType<typeof setTimeout> | null = null
let statusPollTimer: ReturnType<typeof setTimeout> | null = null
let autoCloseTimer: ReturnType<typeof setTimeout> | null = null

const folderPickerVisible = computed(() => dlg.folders.value.length > 1)

// While the project fetch is in flight, projects.value is empty for the same
// reason it would be if there truly were no projects — surface the loading
// state as its own option rather than rendering an indistinguishable empty
// list (see git history: this component has shipped that bug twice already).
const projectOptions = computed(() => projectsLoading.value
  ? [{ value: '', label: 'Loading projects…', disabled: true }]
  : [
      ...sortedProjects.value.map(p => ({
        value: p.id,
        label: `${p.name}${p.folderCount === 0 ? ' — no folder, add one in /settings/projects' : ''}`,
        disabled: p.folderCount === 0,
      })),
      { value: '__create__', label: '+ Create new project…' },
    ])

const folderOptions = computed(() =>
  dlg.folders.value.map(f => ({
    value: f.id,
    label: `${f.label || f.path}${f.isDefault ? ' (default)' : ''}`,
  })),
)

const spawnerOptions = computed(() => [
  {
    value: '',
    label: projectChoice.value && projectChoice.value !== '__create__' ? 'Project default' : 'Claude default',
  },
  ...spawners.value.map(s => ({
    value: s.id,
    label: `${s.name}${s.builtIn ? ' (built-in)' : ''}`,
  })),
])

const permissionModeOptions: Array<{ value: PermissionMode, label: string }> = [
  { value: 'default', label: 'Ask for permission (default)' },
  { value: 'plan', label: 'Plan mode (read-only)' },
  { value: 'acceptEdits', label: 'Auto-accept edits' },
  { value: 'auto', label: 'Auto (smart approvals)' },
  { value: 'bypassPermissions', label: 'Bypass all permissions (dangerous)' },
  { value: 'dontAsk', label: 'Never ask (dangerous)' },
]

// Modes that skip every confirmation prompt are gated behind a click-again
// confirmation. 'auto' and 'plan' are not dangerous and need no gate.
const dangerousMode = computed(() =>
  permissionMode.value === 'bypassPermissions' || permissionMode.value === 'dontAsk')

function stopStatusPoll() {
  if (statusPollTimer) {
    clearTimeout(statusPollTimer)
    statusPollTimer = null
  }
}

function resetForm() {
  prompt.value = ''
  systemPrompt.value = ''
  permissionMode.value = 'default'
  bypassConfirmed.value = false
  isSpawning.value = false
  errorMsg.value = ''
  spawnStatusMsg.value = ''
  projectChoice.value = ''
  showQuickCreate.value = false
  dlg.clearProject()
  stopStatusPoll()
  if (errorTimer) {
    clearTimeout(errorTimer)
    errorTimer = null
  }
  if (autoCloseTimer) {
    clearTimeout(autoCloseTimer)
    autoCloseTimer = null
  }
}

watch(projectChoice, async (v) => {
  if (v === '__create__') {
    showQuickCreate.value = true
    return
  }
  showQuickCreate.value = false
  if (!v) {
    dlg.clearProject()
    return
  }
  const proj = projects.value.find(p => p.id === v)
  if (proj)
    await dlg.selectProject(proj)
})

watch(permissionMode, () => {
  bypassConfirmed.value = false
})

function onProjectCreated(p: Project) {
  showQuickCreate.value = false
  projectChoice.value = p.id
}

function onQuickCreateCancel() {
  showQuickCreate.value = false
  projectChoice.value = ''
}

async function pollSpawnStatus(pid: number, attempts = 0) {
  if (attempts > 15) {
    stopStatusPoll()
    return
  }
  try {
    const res = await fetch(`/api/agents/spawn/${pid}/status`)
    if (!res.ok)
      return
    const data = await res.json()
    if (data.status === 'running') {
      spawnStatusMsg.value = `Agent PID ${pid} running...`
      statusPollTimer = setTimeout(pollSpawnStatus, SPAWN_STATUS_POLL_MS, pid, attempts + 1)
    }
    // Interactive (tmux/pty) sessions yield no exit code; a null/undefined
    // exitCode means a clean end, not a failure. Only a non-zero code is an error.
    else if (data.status === 'exited' && data.exitCode != null && data.exitCode !== 0) {
      const stderr = data.stderr?.trim()
      errorMsg.value = `Agent exited with code ${data.exitCode}${stderr ? `: ${stderr.slice(-300)}` : ''}`
      spawnStatusMsg.value = ''
      isSpawning.value = false
    }
    else if (data.status === 'error') {
      errorMsg.value = data.stderr?.trim() || 'Spawn error'
      spawnStatusMsg.value = ''
      isSpawning.value = false
    }
    else if (data.status === 'exited') {
      // Interactive session ended cleanly (no exit code) — normal, not an error.
      spawnStatusMsg.value = 'Agent session ready'
      stopStatusPoll()
    }
    else {
      spawnStatusMsg.value = ''
      stopStatusPoll()
    }
  }
  catch {
    statusPollTimer = setTimeout(pollSpawnStatus, SPAWN_STATUS_POLL_MS, pid, attempts + 1)
  }
}

async function handleSpawn() {
  if (isSpawning.value || !prompt.value.trim() || !dlg.cwd.value.trim())
    return

  if (dangerousMode.value && !bypassConfirmed.value) {
    bypassConfirmed.value = true
    return
  }

  isSpawning.value = true
  errorMsg.value = ''
  spawnStatusMsg.value = ''

  const body: Record<string, unknown> = {
    prompt: prompt.value.trim(),
    cwd: dlg.cwd.value.trim(),
    enableChannel: true,
    permissionMode: permissionMode.value,
  }
  if (systemPrompt.value.trim())
    body.systemPrompt = systemPrompt.value.trim()
  if (dlg.spawnerId.value)
    body.spawnerId = dlg.spawnerId.value
  if (dlg.project.value?.id)
    body.projectId = dlg.project.value.id

  try {
    const res = await fetch('/api/agents/spawn', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    if (!res.ok) {
      const data = await res.json().catch(() => null)
      throw new Error(data?.error || `Server responded with ${res.status}`)
    }
    const data = await res.json()
    const pid = data.pid as number
    spawnStatusMsg.value = `Agent PID ${pid} spawned, verifying...`
    emit('spawned', pid)
    pollSpawnStatus(pid)
    autoCloseTimer = setTimeout(() => {
      if (isSpawning.value && !errorMsg.value) {
        resetForm()
        emit('close')
      }
    }, SPAWN_AUTOCLOSE_MS)
  }
  catch (err: unknown) {
    errorMsg.value = errorMessage(err, 'Failed to spawn agent')
    isSpawning.value = false
  }
}

watch(() => props.open, (isOpen) => {
  if (isOpen) {
    errorMsg.value = ''
    spawnStatusMsg.value = ''
    if (errorTimer) {
      clearTimeout(errorTimer)
      errorTimer = null
    }
  }
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open)
    emit('close')
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  stopStatusPoll()
  if (autoCloseTimer) {
    clearTimeout(autoCloseTimer)
    autoCloseTimer = null
  }
})
</script>

<template>
  <AppModal :open="open" width="560px" labelled-by="spawn-title" @close="emit('close')">
    <AppModalHeader id="spawn-title" title="New Agent" @close="emit('close')" />

    <form class="flex-1 min-h-0 overflow-y-auto p-5" @submit.prevent>
      <div class="mb-4">
        <AppFieldLabel for="spawn-prompt">
          Prompt
        </AppFieldLabel>
        <AppInput
          id="spawn-prompt"
          v-model="prompt"
          type="textarea"
          :rows="4"
          required
          placeholder="What should the agent do?"
          data-testid="spawn-prompt-wrap"
        />
      </div>

      <div class="mb-4">
        <AppFieldLabel for="spawn-project">
          Project
        </AppFieldLabel>
        <AppSelect
          id="spawn-project"
          v-model="projectChoice"
          :options="projectOptions"
          :disabled="projectsLoading"
          class="w-full"
        />
      </div>

      <QuickCreateProjectPanel
        v-if="showQuickCreate"
        :spawners="spawners"
        @created="onProjectCreated"
        @cancel="onQuickCreateCancel"
      />

      <div v-if="folderPickerVisible" class="mb-4">
        <AppFieldLabel for="spawn-folder">
          Folder
        </AppFieldLabel>
        <AppSelect
          id="spawn-folder"
          :model-value="dlg.selectedFolderId.value ?? ''"
          :options="folderOptions"
          class="w-full"
          @update:model-value="dlg.selectFolder($event)"
        />
      </div>

      <div class="mb-4">
        <AppFieldLabel for="spawn-spawner">
          Spawner
        </AppFieldLabel>
        <AppSelect
          id="spawn-spawner"
          :model-value="dlg.spawnerId.value ?? ''"
          :options="spawnerOptions"
          data-testid="spawn-spawner"
          class="w-full"
          @update:model-value="dlg.spawnerId.value = $event"
        />
      </div>

      <div class="mb-4">
        <AppFieldLabel for="spawn-system">
          System Prompt
        </AppFieldLabel>
        <AppInput
          id="spawn-system"
          v-model="systemPrompt"
          type="textarea"
          :rows="2"
          placeholder="Custom system instructions (optional)"
        />
      </div>

      <div class="mb-4">
        <AppFieldLabel for="spawn-permission-mode">
          Permissions
        </AppFieldLabel>
        <AppSelect
          id="spawn-permission-mode"
          v-model="permissionMode"
          :options="permissionModeOptions"
          data-testid="spawn-permission-mode"
          class="w-full"
        />
      </div>

      <div
        v-if="dangerousMode"
        data-testid="bypass-warning"
        class="bg-warning-soft border border-warning-line rounded p-2 px-3 text-xs leading-relaxed text-warning-text mb-3"
      >
        The agent will execute all tool calls without asking for confirmation. This includes file writes, deletions, git operations, and shell commands. Only use this in isolated environments or with trusted prompts.
      </div>

      <div v-if="bypassConfirmed" role="alert" data-testid="bypass-confirm-msg" class="text-xs text-danger-text font-semibold mb-2">
        Click "Spawn Agent" again to confirm.
      </div>

      <p v-if="spawnStatusMsg" class="text-xs text-success-text mt-1 leading-snug">
        {{ spawnStatusMsg }}
      </p>
      <p v-if="errorMsg" class="text-xs text-danger-text mt-1 leading-snug whitespace-pre-wrap break-words max-h-[120px] overflow-y-auto">
        {{ errorMsg }}
      </p>
    </form>

    <footer class="shrink-0 flex justify-end gap-2 px-5 py-3 border-t border-line">
      <AppButton variant="secondary" @click="emit('close')">
        Cancel
      </AppButton>
      <AppButton
        data-testid="spawn-btn"
        :variant="dangerousMode && bypassConfirmed ? 'danger' : 'primary'"
        :disabled="isSpawning || !prompt.trim() || !dlg.cwd.value.trim()"
        @click="handleSpawn"
      >
        {{ isSpawning ? 'Spawning...' : (dangerousMode && bypassConfirmed ? 'Confirm Spawn' : 'Spawn Agent') }}
      </AppButton>
    </footer>
  </AppModal>
</template>
