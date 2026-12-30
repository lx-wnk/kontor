<script setup lang="ts">
import type { EntryDraft } from '@/features/settings/serverEntry'
import { computed } from 'vue'

defineProps<{ testid: (field: string) => string }>()
const draft = defineModel<EntryDraft>({ required: true })

const TYPES = [
  { value: 'stdio', label: 'Command on this computer' },
  { value: 'http', label: 'HTTP' },
  { value: 'sse', label: 'SSE (older servers)' },
]
/** A definition imported from Claude Code can hold another type; it stays selectable. */
const types = computed(() => TYPES.some(t => t.value === draft.value.type)
  ? TYPES
  : [...TYPES, { value: draft.value.type, label: draft.value.type }])

const LABEL = 'block text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-1'
const FIELD = 'border border-line rounded px-2 py-1 bg-raised w-full'
</script>

<template>
  <label>
    <span :class="LABEL">Connection</span>
    <select v-model="draft.type" :class="FIELD" :data-testid="testid('type')">
      <option v-for="t in types" :key="t.value" :value="t.value">
        {{ t.label }}
      </option>
    </select>
  </label>
  <template v-if="draft.type === 'stdio'">
    <label>
      <span :class="LABEL">Command</span>
      <input v-model="draft.command" type="text" :class="FIELD" :data-testid="testid('command')">
    </label>
    <label>
      <span :class="LABEL">Args</span>
      <input v-model="draft.args" type="text" :class="FIELD" :data-testid="testid('args')">
    </label>
    <label>
      <span :class="LABEL">Environment</span>
      <textarea v-model="draft.env" rows="3" :class="FIELD" :data-testid="testid('env')" />
    </label>
  </template>
  <template v-else>
    <label>
      <span :class="LABEL">Address</span>
      <input v-model="draft.url" type="text" placeholder="https://example.com/mcp" :class="FIELD" :data-testid="testid('url')">
    </label>
    <label>
      <span :class="LABEL">Headers</span>
      <textarea v-model="draft.headers" rows="3" placeholder="Authorization: Bearer ${API_TOKEN}" :class="FIELD" :data-testid="testid('headers')" />
      <span class="block text-xs text-fg-mute">
        One <code>Name: value</code> per line. Write a token as <code>${API_TOKEN}</code> and store its value under Secrets after saving.
      </span>
    </label>
  </template>
</template>
