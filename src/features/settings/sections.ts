import type { InjectionKey, Ref } from 'vue'

// SSOT for the Settings page: five sections, their groups (one page each), and the old
// section ids that `OPEN_SETTINGS(section)` callers still pass.
export const SECTIONS = [
  { id: 'general', label: 'General', groups: ['Appearance', 'Notifications', 'Updates', 'Session changes', 'Own tiles', 'Setup'] },
  { id: 'agents', label: 'Agents', groups: ['Projects', 'Spawners', 'Pipeline defaults', 'System prompts', 'Also watch'] },
  { id: 'integrations', label: 'Integrations', groups: ['GitHub', 'Claude Code hooks', 'Obsidian', 'Calendar', 'Tracker', 'New tasks', 'Plugins', 'Applications', 'Memory'] },
  { id: 'access', label: 'Access', groups: ['MCP keys', 'Grants', 'Saved permissions', 'Users', 'Remotes'] },
  { id: 'advanced', label: 'Advanced', groups: ['Preview features', 'Server', 'Raw keys'] },
] as const

export type SectionId = typeof SECTIONS[number]['id']

export function groupId(label: string): string {
  return `s-${label.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')}`
}

export interface SettingsTarget { section: SectionId, group?: string }

const t = (section: SectionId, group: string): SettingsTarget => ({ section, group: groupId(group) })

// Every id the old 22-entry dialog accepted. `analytics` (workflow patterns) moved to Insights.
const ALIASES: Readonly<Record<string, SettingsTarget>> = {
  'appearance': t('general', 'Appearance'),
  'notifications': t('general', 'Notifications'),
  'updates': t('general', 'Updates'),
  'ownTiles': t('general', 'Own tiles'),
  'setup': t('general', 'Setup'),
  'spawners': t('agents', 'Spawners'),
  'providers': t('agents', 'Also watch'),
  'projects': t('agents', 'Projects'),
  'systemPrompts': t('agents', 'System prompts'),
  'pipelineConfig': t('agents', 'Pipeline defaults'),
  'github': t('integrations', 'GitHub'),
  'hooks': t('integrations', 'Claude Code hooks'),
  'obsidian': t('integrations', 'Obsidian'),
  'calendar': t('integrations', 'Calendar'),
  'tracker': t('integrations', 'Tracker'),
  'plugins': t('integrations', 'Plugins'),
  'applications': t('integrations', 'Applications'),
  'registry': t('integrations', 'Applications'),
  'memory': t('integrations', 'Memory'),
  'apiKeys': t('access', 'MCP keys'),
  'grants': t('access', 'Grants'),
  'permissionPresets': t('access', 'Saved permissions'),
  'users': t('access', 'Users'),
  'remotes': t('access', 'Remotes'),
  'features.preview': t('advanced', 'Preview features'),
  'server': t('advanced', 'Server'),
}

/** Old id, new section id or nothing → where the dialog should open. */
export function resolveSection(id?: string): SettingsTarget {
  if (id && SECTIONS.some(s => s.id === id))
    return { section: id as SectionId }
  return (id && ALIASES[id]) || { section: 'general' }
}

// Groups only meaningful with auth on; the nav and the section body both ask here.
const AUTH_ONLY_GROUPS: readonly string[] = ['Users', 'Remotes']
// With a login every user would see the calendar of whoever runs Kontor, so the server has no routes for it.
const NO_AUTH_GROUPS: readonly string[] = ['Calendar']
export function groupVisible(label: string, authEnabled: boolean): boolean {
  return !(authEnabled ? NO_AUTH_GROUPS : AUTH_ONLY_GROUPS).includes(label)
}

/** The group the page shows, as `groupId`. */
export const CURRENT_GROUP: InjectionKey<Readonly<Ref<string>>> = Symbol('settingsGroup')

// What a group holds beyond its name, for the search.
const KEYWORDS: Readonly<Record<string, string>> = {
  'Appearance': 'theme dark light mode palette colour color',
  'Notifications': 'webhook slack desktop sound',
  'Updates': 'version release beta candidate',
  'Session changes': 'undo history kontor session layout theme',
  'Own tiles': 'kontor session build page widget approve version safe start',
  'Setup': 'wizard first run onboarding',
  'Projects': 'folder directory repository vault setup check test command slug ticket jira issue comment status pull request push merge',
  'Spawners': 'agent command model claude codex environment variables',
  'Pipeline defaults': 'stage model timeout parallel concept plan review',
  'System prompts': 'instructions',
  'Also watch': 'providers codex gemini',
  'GitHub': 'token pull request issues repository',
  'Claude Code hooks': 'permission bridge',
  'Obsidian': 'vault notes know-how index',
  'Calendar': 'ical ics outlook google icloud appointments',
  'Tracker': 'jira linear issues',
  'New tasks': 'mail inbox jira tickets rules automatic backlog',
  'Applications': 'registry mcp',
  'MCP keys': 'api key token',
  'Grants': 'capabilities permission',
  'Saved permissions': 'presets allow',
  'Users': 'admin role login account',
  'Server': 'port budget history import git push',
  'Raw keys': 'config',
}

const SPACE_RE = /\s+/
export function groupMatches(section: string, group: string, query: string): boolean {
  const text = `${section} ${group} ${KEYWORDS[group] ?? ''}`.toLowerCase()
  return query.toLowerCase().split(SPACE_RE).every(word => text.includes(word))
}
