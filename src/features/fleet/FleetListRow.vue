<script setup lang="ts">
import type { FleetRow } from './fleetRows'
import { computed } from 'vue'
import { usePermissionResolve } from '@/composables/usePermissionResolve'
import { toast } from '@/composables/useToast'
import { formatCost } from '@/utils/format'
import FleetBadges from './FleetBadges.vue'
import { FLEET_STATUS_LABEL, rowName } from './fleetRows'

const props = defineProps<{ row: FleetRow, selected: boolean, showProject?: boolean }>()
const emit = defineEmits<{ select: [key: string] }>()

const { resolving, resolveAgent } = usePermissionResolve()
const busy = computed(() => Boolean(props.row.agent && resolving.value[props.row.agent.sessionId]))
const name = computed(() => rowName(props.row))
const dotClass = computed(() => ({ working: 'k-dot--working', waiting: 'k-dot--waiting', error: 'k-dot--error', idle: '' })[props.row.status])
const pillClass = computed(() => `k-pill--${props.row.status}`)

async function resolve(outcome: 'granted' | 'denied') {
  if (!props.row.agent)
    return
  const err = await resolveAgent(props.row.agent, outcome, false)
  if (err)
    toast.error(err)
}
</script>

<template>
  <li class="k-row fleet-row" :aria-selected="selected || undefined" data-testid="fleet-row" :data-key="row.key">
    <span class="k-dot" :class="dotClass" role="img" :aria-label="FLEET_STATUS_LABEL[row.status]" />
    <div class="min-w-0">
      <div class="k-row__title">
        <button type="button" class="fleet-open" :aria-current="selected || undefined" data-testid="fleet-row-open" @click="emit('select', row.key)">
          {{ name }}
        </button>
      </div>
      <div class="k-row__meta">
        <FleetBadges :row="row" :show-project="showProject" />
        <span v-if="row.doing !== FLEET_STATUS_LABEL[row.status]" class="fleet-doing">{{ row.doing }}</span>
      </div>
    </div>
    <div class="k-row__aside">
      <span class="mono-small fleet-cost" :title="row.costUnknown ? 'Cost unknown' : undefined">{{ row.costUnknown ? '?' : (row.cost === null ? '' : formatCost(row.cost)) }}</span>
      <span class="fleet-act">
        <template v-if="row.action?.kind === 'permission'">
          <button type="button" class="k-btn k-btn--ghost k-btn--sm" :disabled="busy" :aria-label="`Deny permission for ${name}`" data-testid="fleet-row-deny" @click="resolve('denied')">
            Deny
          </button>
          <button type="button" class="k-btn k-btn--secondary k-btn--sm" :disabled="busy" :aria-label="`Allow permission for ${name}`" data-testid="fleet-row-allow" @click="resolve('granted')">
            Allow
          </button>
        </template>
        <button v-else-if="row.action" type="button" class="k-btn k-btn--secondary k-btn--sm" :aria-label="`${row.action.label}: ${name}`" data-testid="fleet-row-action" @click="emit('select', row.key)">
          {{ row.action.label }}
        </button>
        <span v-else class="k-pill" :class="pillClass" data-testid="fleet-row-status">{{ FLEET_STATUS_LABEL[row.status] }}</span>
      </span>
    </div>
  </li>
</template>
