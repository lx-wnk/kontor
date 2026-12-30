<script setup lang="ts">
import type { JiraChoice } from '@/composables/useTrackerImport'
import { useId } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'

defineProps<{ choices: JiraChoice[] }>()
defineEmits<{ choose: [connectionId: string] }>()
const labelId = useId()
</script>

<template>
  <div v-if="choices.length" class="flex flex-wrap items-center gap-2" role="group" :aria-labelledby="labelId" data-testid="jira-choice">
    <span :id="labelId" class="k-field__hint" role="status">Several Jira connections fit. Fetch from:</span>
    <AppButton v-for="c in choices" :key="c.id" size="sm" :title="c.baseUrl" @click="$emit('choose', c.id)">
      {{ c.name }}
    </AppButton>
  </div>
</template>
