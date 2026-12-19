<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { usePromptTemplates } from '../composables/usePromptTemplates'
import { fillPlaceholders, parsePlaceholders } from '../utils/promptTemplate'
import AppSelect from './ui/AppSelect.vue'

defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const { templates } = usePromptTemplates()
const selectedId = ref('')
const fills = ref<Record<string, string>>({})

const selected = computed(() => templates.value.find(t => t.id === selectedId.value) ?? null)
const placeholders = computed(() => selected.value ? parsePlaceholders(selected.value.body) : [])
const templateOptions = computed(() => [
  { value: '', label: 'Choose…' },
  ...templates.value.map(t => ({ value: t.id, label: t.name })),
])

watch(selectedId, () => {
  fills.value = {}
})

function apply() {
  if (!selected.value)
    return
  const text = fillPlaceholders(selected.value.body, fills.value)
  emit('update:modelValue', text)
  selectedId.value = ''
}
</script>

<template>
  <div v-if="templates.length > 0" class="flex flex-wrap items-center gap-2 text-[0.75rem]">
    <span class="text-fg-mute text-[0.6875rem]">Template:</span>
    <AppSelect
      v-model="selectedId"
      :options="templateOptions"
      title="Insert a saved prompt template"
      aria-label="Insert a saved prompt template"
      size="compact"
    />
    <template v-if="placeholders.length">
      <input
        v-for="ph in placeholders"
        :key="ph"
        v-model="fills[ph]"
        :placeholder="ph"
        :data-placeholder="ph"
        class="bg-raised border border-line rounded px-2 py-1 text-fg text-[0.75rem] font-mono w-28 focus-visible:outline-none focus-visible:ring-[2px] focus-visible:ring-accent"
      >
    </template>
    <button
      v-if="selectedId"
      type="button"
      data-apply
      class="px-2 py-1 bg-accent text-accent-contrast rounded text-[0.75rem] cursor-pointer hover:brightness-110 border-none"
      @click="apply"
    >
      Insert
    </button>
  </div>
</template>
