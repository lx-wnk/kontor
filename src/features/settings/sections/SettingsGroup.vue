<script setup lang="ts">
import { onBeforeUnmount, onMounted, useTemplateRef } from 'vue'
import { groupId } from '../sections'

const props = defineProps<{ title: string }>()
const root = useTemplateRef<HTMLElement>('root')
let observer: MutationObserver | undefined

// The panels inside carry their own title; where it repeats the group title, drop it so a group reads once.
function hideRepeatedTitle() {
  for (const h of root.value?.querySelectorAll<HTMLElement>('h3:not(.set-grp__title)') ?? []) {
    if (h.textContent?.trim().toLowerCase() === props.title.toLowerCase())
      h.hidden = true
  }
}

onMounted(() => {
  hideRepeatedTitle()
  if (root.value) {
    observer = new MutationObserver(hideRepeatedTitle)
    observer.observe(root.value, { childList: true, subtree: true })
  }
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <section :id="groupId(title)" ref="root" class="set-grp">
    <h3 class="heading set-grp__title">
      {{ title }}
    </h3>
    <slot />
  </section>
</template>
