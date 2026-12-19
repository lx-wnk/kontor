import { defineAsyncComponent } from 'vue'

// Lazy so the Schedules page does not pull the cloud forms into its own chunk.
export const CloudRoutinesSection = defineAsyncComponent(() => import('./CloudRoutinesSection.vue'))
