<script setup lang="ts">
import { groupId } from '../sections'

defineProps<{ title: string }>()
</script>

<template>
  <section :id="groupId(title)" class="set-grp">
    <h3 class="heading set-grp__title">
      {{ title }}
    </h3>
    <slot />
  </section>
</template>
