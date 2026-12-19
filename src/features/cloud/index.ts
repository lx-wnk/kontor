// Cloud sessions render inside Fleet; the routines section renders on Schedules.
// Components are async so importing a composable from this barrel pulls in none of them.
import { defineAsyncComponent } from 'vue'

export const CloudRoutinesPanel = defineAsyncComponent(() => import('./CloudRoutinesPanel.vue'))
export const CloudRoutinesSection = defineAsyncComponent(() => import('./CloudRoutinesSection.vue'))
export const CloudStartForm = defineAsyncComponent(() => import('./CloudStartForm.vue'))
export { useClaudeSpawnerPicker } from './claudeSpawners'
export { isCloudUrl } from './cloudUrl'
export type { CloudAccount, CloudSessionView, RemoteCloudAccount, RemoteCloudSession } from './composables/useCloudSessions'
export { importSession, removeSession, sendMessage, useCloudAccounts, useCloudSessions, useRemoteCloudSessions } from './composables/useCloudSessions'
