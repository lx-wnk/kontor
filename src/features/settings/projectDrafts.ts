import type { ProjectPipelineConfig } from '@/features/pipeline'
import { reactive } from 'vue'

export interface DraftFolder { id?: string, path: string, label: string, isDefault: boolean }

export interface ProjectDraft {
  form: { name: string, slug: string, description: string, color: string, defaultSpawnerId: string, setupCommand: string, checkCommand: string, startCommand: string, vaultFolder: string, ticketUpdates: string, prMerge: string, allowPush: '' | 'true' | 'false' }
  folders: DraftFolder[]
  stages: ProjectPipelineConfig
}

/** Unsaved changes per project. Kept until saved or discarded, so another page of the app does not cost them. */
export const projectDrafts = reactive<Record<string, { draft: ProjectDraft, saved: ProjectDraft }>>({})
