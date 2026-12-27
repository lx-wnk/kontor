import type { CreateProjectInput } from './useProjects'
import type { Project } from '@/types'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'
import { slugify } from '@/utils/validation'
import { createFolder } from './useProjectFolders'
import { createProject, deleteProject } from './useProjects'

/** A folder with past Claude Code sessions in no project yet. Hand-kept parity with Go `suggestionView`. */
export interface ProjectSuggestion {
  path: string
  name: string
  sessions: number
  lastUsed: string
}

export async function fetchProjectSuggestions(): Promise<ProjectSuggestion[]> {
  const res = await fetchWithRateLimitRetry('/api/projects/suggestions')
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`)
  return res.json() as Promise<ProjectSuggestion[]>
}

/** Creates the project with `path` as its default folder; without the folder there is no project either. */
export async function createProjectWithFolder(input: CreateProjectInput, path: string): Promise<Project> {
  const project = await createProject(input)
  try {
    const folder = await createFolder(project.id, { path, isDefault: true })
    return { ...project, folders: [folder] }
  }
  catch (e) {
    await deleteProject(project.id).catch(() => {})
    throw e
  }
}

/** Name and slug for a suggested folder, told apart from the projects there are by its parent folder. */
export function projectForFolder(s: Pick<ProjectSuggestion, 'name' | 'path'>, existing: Pick<Project, 'name' | 'slug'>[]): { name: string, slug: string } {
  const parent = s.path.split('/').at(-2)
  const name = parent && existing.some(p => p.name === s.name) ? `${s.name} (${parent})` : s.name
  const base = slugify(name) || 'project'
  let slug = base
  for (let n = 2; existing.some(p => p.slug === slug); n++)
    slug = `${base.slice(0, 60)}-${n}`
  return { name, slug }
}
