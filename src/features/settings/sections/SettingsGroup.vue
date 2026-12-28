<script setup lang="ts">
import { computed, inject } from 'vue'
import { CURRENT_GROUP, groupId } from '../sections'

const props = defineProps<{ title: string }>()

// Settings show one group at a time.
const current = inject(CURRENT_GROUP, undefined)
const shown = computed(() => !current || current.value === groupId(props.title))
</script>

<template>
  <section v-if="shown" :id="groupId(title)" class="set-grp">
    <h2 class="title set-grp__title">
      {{ title }}
    </h2>
    <slot />
  </section>
</template>
