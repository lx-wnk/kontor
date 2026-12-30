<script setup lang="ts">
defineProps<{
  for?: string
}>()
</script>

<template>
  <label
    :for="$props.for"
    class="k-field__label block mb-1"
  ><slot /></label>
</template>
