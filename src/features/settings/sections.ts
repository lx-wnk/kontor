// SSOT for the Settings dialog: five sections, their groups, and the old section ids
// that `OPEN_SETTINGS(section)` callers still pass.
export const SECTIONS = [
  { id: 'general', label: 'General', icon: 'sliders', groups: ['Appearance', 'Notifications', 'Updates', 'Setup'] },
  { id: 'agents', label: 'Agents', icon: 'bot', groups: ['Spawners', 'Also watch', 'Projects', 'System prompts', 'Pipeline defaults'] },
  { id: 'integrations', label: 'Integrations', icon: 'plug', groups: ['GitHub', 'Claude Code hooks', 'Obsidian', 'Tracker', 'Plugins', 'Applications', 'Memory'] },
  { id: 'access', label: 'Access', icon: 'lock', groups: ['MCP keys', 'Grants', 'Saved permissions', 'Remotes'] },
  { id: 'advanced', label: 'Advanced', icon: 'wrench', groups: ['Preview features', 'Server', 'Raw keys'] },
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
  'setup': t('general', 'Setup'),
  'spawners': t('agents', 'Spawners'),
  'providers': t('agents', 'Also watch'),
  'projects': t('agents', 'Projects'),
  'systemPrompts': t('agents', 'System prompts'),
  'pipelineConfig': t('agents', 'Pipeline defaults'),
  'github': t('integrations', 'GitHub'),
  'hooks': t('integrations', 'Claude Code hooks'),
  'obsidian': t('integrations', 'Obsidian'),
  'tracker': t('integrations', 'Tracker'),
  'plugins': t('integrations', 'Plugins'),
  'applications': t('integrations', 'Applications'),
  'registry': t('integrations', 'Applications'),
  'memory': t('integrations', 'Memory'),
  'apiKeys': t('access', 'MCP keys'),
  'grants': t('access', 'Grants'),
  'permissionPresets': t('access', 'Saved permissions'),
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

// Groups only meaningful with auth on; the nav, the chips and the section body all ask here.
const AUTH_ONLY_GROUPS: readonly string[] = ['Remotes']
export function groupVisible(label: string, authEnabled: boolean): boolean {
  return authEnabled || !AUTH_ONLY_GROUPS.includes(label)
}
