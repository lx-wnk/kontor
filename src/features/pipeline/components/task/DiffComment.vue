<script setup lang="ts">
import type { DraftComment } from '@/features/pipeline/composables/useLineComments'
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'

const props = defineProps<{
  /** An empty text means it is being written for the first time. */
  comment: DraftComment
  label: string
  /** Shown with the label and the quoted line, for a comment that is not under its line. */
  detached?: boolean
  outdated?: boolean
}>()
const emit = defineEmits<{ save: [text: string], cancel: [], remove: [] }>()

const editing = ref(!props.comment.text)
const text = ref(props.comment.text)
const field = useTemplateRef<HTMLTextAreaElement>('field')

const isDirty = () => !!text.value.trim() && text.value.trim() !== props.comment.text

async function edit(): Promise<void> {
  text.value = props.comment.text
  editing.value = true
  await nextTick()
  field.value?.focus()
}

function save(): void {
  if (!text.value.trim())
    return
  editing.value = false
  emit('save', text.value.trim())
}

function cancel(): void {
  editing.value = false
  emit('cancel')
}

// Escape would close the whole dialog; it ends the field only when that loses nothing.
function onEscape(): void {
  if (!isDirty())
    cancel()
}

onMounted(() => {
  if (editing.value)
    field.value?.focus()
})

// Another tab, a closed dialog or a reloaded diff must not cost the text.
onBeforeUnmount(() => {
  if (!editing.value)
    return
  if (isDirty())
    emit('save', text.value.trim())
  else
    emit('cancel')
})
</script>

<template>
  <div class="flex flex-col gap-1.5 rounded-md border border-line-strong bg-card px-3 py-2 font-sans text-xs" data-testid="diff-comment">
    <div v-if="detached" class="flex flex-col gap-1">
      <p class="font-mono text-[0.6875rem] text-fg-mute break-all">
        {{ label }}
      </p>
      <p v-if="outdated" class="text-[0.6875rem] text-warning-text">
        Written on an earlier version
      </p>
      <code class="block overflow-x-auto whitespace-pre font-mono text-[0.6875rem] text-fg-soft">{{ comment.quote }}</code>
    </div>
    <template v-if="editing">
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
        <AppButton size="sm" variant="ghost" @click="cancel">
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
        <AppButton size="sm" variant="ghost" :aria-label="`Delete: ${label}`" @click="emit('remove')">
          Delete
        </AppButton>
      </div>
    </template>
  </div>
</template>
