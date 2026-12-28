<script setup lang="ts">
import { computed, inject, ref, watchEffect } from 'vue'
import { CURRENT_GROUP, groupId } from '../sections'

const props = defineProps<{ title: string }>()

// Settings show one group at a time. One that was open stays mounted, with what was typed there.
const current = inject(CURRENT_GROUP, undefined)
const shown = computed(() => !current || current.value === groupId(props.title))
const visited = ref(false)
watchEffect(() => {
  visited.value ||= shown.value
})
</script>

<template>
  <section v-if="visited" v-show="shown" :id="groupId(title)" class="set-grp">
    <h2 class="title set-grp__title">
      {{ title }}
    </h2>
    <slot />
  </section>
</template>
