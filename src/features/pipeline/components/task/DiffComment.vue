<script setup lang="ts">
import type { DraftComment } from '@/features/pipeline/composables/useLineComments'
import { computed, nextTick, useTemplateRef } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useInjectedTaskWork } from '@/features/pipeline/composables/taskModalContext'

const props = defineProps<{
  taskId: string
  comment: DraftComment
  label: string
  /** Shown with the label and the quoted line, for a comment that is not under its line. */
  detached?: boolean
  outdated?: boolean
}>()
/** The field or the comment is gone, and the focus with it. */
const emit = defineEmits<{ closed: [] }>()

const { comments } = useInjectedTaskWork()
const field = useTemplateRef<HTMLTextAreaElement>('field')

const isEditing = computed(() => props.comment.draft !== undefined)
// Stored on every key, so that neither a reload nor a closed dialog costs the text.
const text = computed({
  get: () => props.comment.draft ?? '',
  set: draft => comments.put(props.taskId, { ...props.comment, draft }),
})

async function edit(): Promise<void> {
  text.value = props.comment.text
  await nextTick()
  field.value?.focus()
}

function close(result: string): void {
  if (result)
    comments.put(props.taskId, { ...props.comment, text: result, draft: undefined })
  else
    comments.remove(props.taskId, props.comment.id)
  emit('closed')
}
function save(): void {
  if (text.value.trim())
    close(text.value.trim())
}

// Escape would close the whole dialog; it ends the field only when that loses nothing.
function onEscape(): void {
  if (!text.value.trim() || text.value.trim() === props.comment.text)
    close(props.comment.text)
}
</script>

<template>
  <div class="flex flex-col gap-1.5 rounded-md border border-line-strong bg-card px-3 py-2 font-sans text-xs" :data-comment="comment.id" data-testid="diff-comment">
    <div v-if="detached" class="flex flex-col gap-1">
      <p class="font-mono text-[0.6875rem] text-fg-mute break-all">
        {{ label }}
      </p>
      <p v-if="outdated" class="text-[0.6875rem] text-warning-text">
        Written on an earlier version
      </p>
      <code class="block overflow-x-auto whitespace-pre font-mono text-[0.6875rem] text-fg-soft">{{ comment.quote }}</code>
    </div>
    <template v-if="isEditing">
      <textarea
        ref="field"
        v-model="text"
        rows="3"
        maxlength="2000"
        :aria-label="label"
        class="w-full resize-y rounded border border-line bg-raised px-2.5 py-1.5 text-xs text-fg placeholder:text-fg-mute"
        placeholder="What should change here?"
        @keydown.esc.stop="onEscape"
        @keydown.ctrl.enter="save"
        @keydown.meta.enter="save"
      />
      <div class="flex gap-2">
        <AppButton size="sm" variant="primary" :disabled="!text.trim()" @click="save">
          Save
        </AppButton>
        <AppButton size="sm" variant="ghost" @click="close(comment.text)">
          Cancel
        </AppButton>
      </div>
    </template>
    <template v-else>
      <p class="whitespace-pre-wrap break-words text-fg">
        {{ comment.text }}
      </p>
      <div class="flex gap-2">
        <AppButton size="sm" variant="ghost" :aria-label="`Edit: ${label}`" @click="edit">
          Edit
        </AppButton>
        <AppButton size="sm" variant="ghost" :aria-label="`Delete: ${label}`" @click="close('')">
          Delete
        </AppButton>
      </div>
    </template>
  </div>
</template>
