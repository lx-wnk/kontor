<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useClipboardCopy } from '../composables/useCopyId'
import { toast } from '../composables/useToast'
import { useWorktreeStatus } from '../composables/useWorktreeStatus'
import { EDITOR_SCHEMES, editorHref, loadEditorScheme, saveEditorScheme } from '../utils/worktree'
import AppSelect from './ui/AppSelect.vue'

const props = defineProps<{
  taskId: string
  worktreePath: string | null
  /** Tied to modal-open state by the caller so the 30 s poll only runs while open. */
  active: boolean
}>()

const emit = defineEmits<{ change: [] }>()

const taskIdRef = ref<string | null>(props.taskId)
watch(() => props.taskId, (v) => {
  taskIdRef.value = v
})
const activeRef = ref(props.active)
watch(() => props.active, (v) => {
  activeRef.value = v
})

const { status, isLoading, error, refresh, create, remove } = useWorktreeStatus(taskIdRef, activeRef)

// Surface async worktree load/action failures as toasts; the panel keeps its state.
watch(error, (msg) => {
  if (msg)
    toast.error(msg)
})

const editorScheme = ref(loadEditorScheme())
watch(editorScheme, v => saveEditorScheme(v))

const editorSchemeOptions = computed(() => EDITOR_SCHEMES.map(s => ({ value: s.id, label: s.label })))

const editorHrefComputed = computed(() => editorHref(props.worktreePath, editorScheme.value))

const { copy: copyToClipboard, copied: copySuccess } = useClipboardCopy()
const confirmingRemove = ref(false)

async function copyPath(): Promise<void> {
  if (!props.worktreePath)
    return
  await copyToClipboard(props.worktreePath)
}

async function handleRemove(): Promise<void> {
  if (status.value?.dirty) {
    confirmingRemove.value = true
    return
  }
  const code = await remove(false)
  if (code === 409) {
    confirmingRemove.value = true
    return
  }
  emit('change')
}

async function confirmRemove(): Promise<void> {
  confirmingRemove.value = false
  await remove(true)
  emit('change')
}

async function handleCreate(): Promise<void> {
  await create()
  emit('change')
}
</script>

<template>
  <section class="border-t border-line pt-3 flex flex-col gap-2" data-testid="worktree-panel">
    <div class="flex items-center justify-between">
      <h4 class="text-[0.6875rem] font-semibold uppercase tracking-[0.5px] text-fg-mute">
        Worktree
      </h4>
      <button
        type="button"
        class="text-[0.625rem] uppercase tracking-[0.5px] text-fg-mute hover:text-fg disabled:opacity-50"
        :disabled="isLoading"
        title="Refresh worktree status"
        @click="refresh"
      >
        {{ isLoading ? 'Refreshing…' : 'Refresh' }}
      </button>
    </div>

    <!-- No worktree yet — offer to create one -->
    <template v-if="!worktreePath">
      <p class="text-[0.6875rem] text-fg-mute italic">
        No worktree for this task.
      </p>
      <button
        type="button"
        class="self-start text-[0.6875rem] px-2 py-1 rounded border bg-raised text-fg-soft border-line hover:bg-slate-200 dark:hover:bg-slate-700 transition-colors disabled:opacity-50"
        :disabled="isLoading"
        data-testid="worktree-create-btn"
        @click="handleCreate"
      >
        {{ isLoading ? 'Creating…' : 'Create worktree' }}
      </button>
    </template>

    <template v-else>
      <p v-if="!status && !isLoading" class="text-[0.6875rem] text-fg-mute italic">
        No worktree status available.
      </p>

      <dl v-if="status" class="grid grid-cols-[auto_1fr] gap-y-1.5 gap-x-4 text-[0.8125rem]">
        <div class="contents">
          <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
            Branch
          </dt>
          <dd class="font-mono text-xs text-fg truncate" data-testid="worktree-panel-branch">
            {{ status.branch }}
          </dd>
        </div>
        <div class="contents">
          <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
            Ahead / Behind
          </dt>
          <dd class="font-mono text-xs text-fg" data-testid="worktree-panel-ahead-behind">
            <span v-if="status.ahead == null && status.behind == null" class="text-fg-mute italic">
              no base
            </span>
            <span v-else>
              <span class="text-success-text">↑ {{ status.ahead ?? 0 }}</span>
              <span class="mx-2 text-fg-mute">·</span>
              <span class="text-info-text">↓ {{ status.behind ?? 0 }}</span>
            </span>
          </dd>
        </div>
        <div class="contents">
          <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
            Files
          </dt>
          <dd class="text-fg" data-testid="worktree-panel-files">
            {{ status.fileCount }}
            <span
              v-if="status.dirty"
              class="ml-2 inline-flex items-center gap-1 text-[0.625rem] font-mono px-1.5 py-px rounded border bg-warning-soft text-warning-text border-warning-line"
            >
              <span aria-hidden="true">●</span> dirty
            </span>
            <span
              v-else
              class="ml-2 inline-flex items-center gap-1 text-[0.625rem] font-mono px-1.5 py-px rounded border bg-raised text-fg-mute border-line"
            >clean</span>
          </dd>
        </div>
        <div class="contents">
          <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
            Path
          </dt>
          <dd class="font-mono text-xs text-fg truncate">
            <a
              v-if="editorHrefComputed"
              :href="editorHrefComputed"
              class="hover:underline"
              target="_blank"
              rel="noopener noreferrer"
              :title="worktreePath ?? ''"
            >{{ worktreePath }}</a>
            <span v-else>{{ worktreePath }}</span>
          </dd>
        </div>
      </dl>

      <!-- Actions row -->
      <div class="flex flex-wrap items-center gap-1.5">
        <!-- Copy path -->
        <button
          type="button"
          class="text-[0.6875rem] px-2 py-1 rounded border bg-raised text-fg-soft border-line hover:bg-slate-200 dark:hover:bg-slate-700 transition-colors"
          aria-label="Copy worktree path"
          data-testid="worktree-copy-btn"
          @click="copyPath"
        >
          {{ copySuccess ? 'Copied' : 'Copy path' }}
        </button>

        <!-- Open in editor -->
        <a
          v-if="editorHrefComputed"
          :href="editorHrefComputed"
          target="_blank"
          rel="noopener noreferrer"
          class="text-[0.6875rem] px-2 py-1 rounded border bg-raised text-fg-soft border-line hover:bg-slate-200 dark:hover:bg-slate-700 transition-colors"
          data-testid="worktree-open-btn"
        >
          Open
        </a>
        <AppSelect
          v-model="editorScheme"
          :options="editorSchemeOptions"
          class="text-[0.6875rem]"
          aria-label="Editor scheme"
          data-testid="worktree-editor-scheme"
        />

        <!-- Remove worktree -->
        <template v-if="!confirmingRemove">
          <button
            type="button"
            class="text-[0.6875rem] px-2 py-1 rounded border bg-raised text-fg-soft border-line hover:bg-slate-200 dark:hover:bg-slate-700 transition-colors disabled:opacity-50"
            :disabled="isLoading"
            data-testid="worktree-remove-btn"
            @click="handleRemove"
          >
            Remove
          </button>
        </template>

        <!-- Dirty confirm prompt -->
        <template v-else>
          <span class="text-[0.6875rem] text-danger-text">
            <template v-if="status?.fileCount">Discard {{ status.fileCount }} uncommitted change{{ status.fileCount === 1 ? '' : 's' }}? If it has submodules, commits made only there are lost too.</template>
            <template v-else>Remove the worktree with its submodules? Changes and commits made only there are lost.</template>
          </span>
          <button
            type="button"
            class="text-[0.6875rem] px-2 py-1 rounded border bg-raised text-danger-text border-danger-line hover:bg-danger-soft transition-colors"
            data-testid="worktree-confirm-remove-btn"
            @click="confirmRemove"
          >
            Remove
          </button>
          <button
            type="button"
            class="text-[0.6875rem] px-2 py-1 rounded border bg-raised text-fg-soft border-line hover:bg-slate-200 dark:hover:bg-slate-700 transition-colors"
            data-testid="worktree-cancel-remove-btn"
            @click="confirmingRemove = false"
          >
            Cancel
          </button>
        </template>
      </div>

      <p
        v-if="status"
        class="text-[0.625rem] text-fg-mute"
      >
        Refreshes every 30 s while this modal is open.
      </p>
    </template>
  </section>
</template>
