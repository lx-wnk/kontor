<script setup lang="ts">
import type { DraftComment } from '@/features/pipeline/composables/useLineComments'
import { computed, onMounted } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import DiffComment from '@/features/pipeline/components/task/DiffComment.vue'
import DiffFile from '@/features/pipeline/components/task/DiffFile.vue'
import { useInjectedTaskWork } from '@/features/pipeline/composables/taskModalContext'

const props = defineProps<{ taskId: string }>()

const { changes: { changes, loading, error, refresh, markSeen }, comments } = useInjectedTaskWork()

onMounted(markSeen)

const commitCount = computed(() => {
  const n = changes.value?.commits.length ?? 0
  return n === 100 ? '100 or more commits' : `${n} commit${n === 1 ? '' : 's'}`
})
// Comments whose file is no longer among the changes.
const orphans = computed(() => changes.value
  ? comments.drafts.value.comments.filter(c => !changes.value!.files.some(f => f.path === c.path))
  : [])
const orphanLabel = (c: DraftComment) => `${c.path}, ${c.side === 'old' ? 'removed ' : ''}line ${c.line}`
</script>

<template>
  <section class="flex flex-col gap-3 p-5 text-xs" data-testid="task-changes">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <template v-if="changes?.available">
        <span class="break-all font-mono text-fg">{{ changes.branch }}<template v-if="changes.target"> → {{ changes.target }}</template></span>
        <span class="text-fg-mute">{{ commitCount }}</span>
        <span :class="changes.dirtyCount ? 'text-warning-text' : 'text-fg-mute'">{{ changes.dirtyCount }} uncommitted file{{ changes.dirtyCount === 1 ? '' : 's' }}</span>
      </template>
      <AppButton size="sm" variant="outline" class="ml-auto" :disabled="loading" @click="refresh">
        {{ loading ? 'Loading…' : 'Refresh' }}
      </AppButton>
    </div>

    <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2 text-danger-text">
      Could not load the changes: {{ error }}
      <AppButton size="sm" variant="outline" @click="refresh">
        Try again
      </AppButton>
    </div>

    <div v-if="orphans.length" class="flex flex-col gap-2" data-testid="orphan-comments">
      <p class="text-fg-mute">
        Comments on files that are no longer in the changes. They are still sent.
      </p>
      <DiffComment
        v-for="c in orphans"
        :key="c.id"
        :comment="c"
        :label="orphanLabel(c)"
        detached
        outdated
        @save="text => comments.put(props.taskId, { ...c, text })"
        @remove="comments.remove(props.taskId, c.id)"
      />
    </div>

    <p v-if="!changes && !error" class="text-fg-mute">
      Loading the changes…
    </p>
    <p v-else-if="changes && !changes.available" class="text-fg-soft" data-testid="changes-unavailable">
      {{ changes.reason }}
    </p>
    <template v-else-if="changes">
      <p v-if="!changes.target" class="text-fg-mute">
        {{ changes.reason || 'The target branch is not known, so only uncommitted changes are shown.' }}
      </p>
      <p v-if="!changes.files.length" class="text-fg-soft">
        No changes.
      </p>
      <template v-else>
        <p class="text-fg-mute">
          Select a line number to comment on it; the arrow keys move between lines. Comments stay in this browser until you send them with Request changes.
        </p>
        <ul class="flex flex-col gap-2">
          <DiffFile v-for="file in changes.files" :key="file.path" :task-id="taskId" :changes="changes" :file="file" />
        </ul>
        <p v-if="changes.truncated" class="text-warning-text">
          Only the first {{ changes.files.length }} files are listed.
        </p>
      </template>
      <p class="text-fg-mute">
        Ignored files and untracked files under node_modules are not shown.
      </p>
    </template>
  </section>
</template>
