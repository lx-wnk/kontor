import { computed } from 'vue'
import { useNow } from '@/composables/useNow'
import { useAgents } from '@/features/agents'
import { useCloudSessions } from '@/features/cloud'
import { fleetCounts } from '@/utils/agentGroup'
import { secondsSince } from '@/utils/format'
import { agentRow, cloudRows } from './fleetRows'

/**
 * What the sidebar shows next to Fleet. Reads the shared agent and cloud-session state
 * without starting a stream, so claude.ai sessions Kontor has not tracked are counted
 * only on the Fleet page itself, where they are listed.
 *
 * `needsYou` is the Fleet chip's count: local agents that wait on input. It is a Fleet row filter,
 * not the app-wide needs-you count (permission items, capability decisions, plans).
 */
export function useFleetCounts() {
  const { agents } = useAgents({ autoStart: false })
  const { sessions } = useCloudSessions({ autoStart: false })
  const { nowMs } = useNow()
  const counts = computed(() => fleetCounts([
    ...agents.value.map(a => agentRow(a, secondsSince(a.lastActivity, nowMs.value))),
    ...cloudRows(sessions.value, [], [], nowMs.value),
  ]))
  return {
    needsYou: computed(() => counts.value.needsYou),
    total: computed(() => counts.value.all),
  }
}
