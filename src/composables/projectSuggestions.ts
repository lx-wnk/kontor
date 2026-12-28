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

/** Opens the system's folder dialog. An empty list means the user cancelled. */
export async function chooseFolders(multiple: boolean): Promise<string[]> {
  const res = await fetch(`/api/projects/choose-folders${multiple ? '?multiple=1' : ''}`, { method: 'POST' })
  const body = await res.json().catch(() => ({})) as { paths?: string[], error?: string }
  if (!res.ok)
    throw new Error(body.error || `HTTP ${res.status}`)
  return body.paths ?? []
}

/** Creates the project with these folders, the first one its default; without its folders there is no project either. */
export async function createProjectWithFolders(input: CreateProjectInput, paths: string[]): Promise<Project> {
  const project = await createProject(input)
  try {
    const folders = []
    for (const [i, path] of paths.entries())
      folders.push(await createFolder(project.id, { path, isDefault: i === 0 }))
    return { ...project, folders }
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
  return { name, slug: freeSlug(name, existing) }
}

/** The slug of the name, with a number when a project has it already. */
export function freeSlug(name: string, existing: Pick<Project, 'slug'>[]): string {
  const base = slugify(name) || 'project'
  let slug = base
  for (let n = 2; existing.some(p => p.slug === slug); n++)
    slug = `${base.slice(0, 60)}-${n}`
  return slug
}
