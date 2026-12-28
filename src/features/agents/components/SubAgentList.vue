<script setup lang="ts">
import type { SubAgent } from '@/types'
import { computed } from 'vue'
import { countOf } from '../chatEntries'
import ChatFold from './ChatFold.vue'
import SubAgentListItem from './SubAgentListItem.vue'

const props = defineProps<{ subagents: SubAgent[] }>()
defineEmits<{ open: [subagent: SubAgent] }>()

const working = computed(() => props.subagents.filter(sa => sa.status === 'active').length)
</script>

<template>
  <ChatFold v-if="subagents.length > 0" :label="countOf(subagents.length, 'subagent')" data-testid="subagents">
    <template #aside>
      <span class="k-pill" :class="working ? 'k-pill--working' : 'k-pill--idle'" data-testid="subagents-state">{{ working ? `${working} working` : 'Done' }}</span>
    </template>
    <SubAgentListItem v-for="sa in subagents" :key="sa.id" :subagent="sa" @open="$emit('open', sa)" />
  </ChatFold>
</template>
