<script setup lang="ts">
import { computed } from 'vue'
import { renderMarkdownPreview, renderPlainMarkdown } from '@/utils/markdown'

/**
 * Text an agent or the user wrote, with its Markdown applied. Not for what the user approves
 * (commands, mails, capability values): that has to stay as it is written.
 */
const props = defineProps<{
  text: string
  /** One run of text without blocks or links, for rows, buttons and clamped lines. */
  preview?: boolean
}>()
const html = computed(() => props.preview ? renderMarkdownPreview(props.text) : renderPlainMarkdown(props.text))
</script>

<template>
  <!-- eslint-disable vue/no-v-html -- both renderers sanitize with DOMPurify -->
  <span v-if="preview" class="markdown-preview" v-html="html" />
  <div v-else class="markdown-body" v-html="html" />
</template>
