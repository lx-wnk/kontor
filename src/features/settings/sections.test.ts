import { describe, expect, it } from 'vitest'
import { groupId, groupMatches, groupVisible, resolveSection, SECTIONS } from './sections'

// Every id the previous SECTIONS array carried, minus `analytics` (moved to Insights).
const OLD_IDS = ['appearance', 'apiKeys', 'grants', 'registry', 'applications', 'memory', 'remotes', 'permissionPresets', 'systemPrompts', 'plugins', 'notifications', 'providers', 'tracker', 'projects', 'spawners', 'pipelineConfig', 'server', 'obsidian', 'github', 'hooks', 'updates']

describe('resolveSection', () => {
  it.each(OLD_IDS)('maps old id %s to an existing group', (id) => {
    const { section, group } = resolveSection(id)
    const s = SECTIONS.find(x => x.id === section)!
    expect(s.groups.map(groupId)).toContain(group)
  })

  it('keeps the ids the callers use', () => {
    expect(resolveSection('updates')).toEqual({ section: 'general', group: 's-updates' })
    expect(resolveSection('obsidian')).toEqual({ section: 'integrations', group: 's-obsidian' })
    expect(resolveSection('github')).toEqual({ section: 'integrations', group: 's-github' })
  })

  it('accepts a new section id and falls back to General', () => {
    expect(resolveSection('access')).toEqual({ section: 'access' })
    expect(resolveSection('analytics')).toEqual({ section: 'general' })
    expect(resolveSection(undefined)).toEqual({ section: 'general' })
  })
})

describe('groupVisible', () => {
  it.each([['Remotes', true], ['Calendar', false]])('shows %s only when a login is on: %s', (group, withLogin) => {
    expect(groupVisible(group, true)).toBe(withLogin)
    expect(groupVisible(group, false)).toBe(!withLogin)
  })

  it('always shows the others', () => {
    expect([groupVisible('GitHub', true), groupVisible('GitHub', false)]).toEqual([true, true])
  })
})

describe('groupMatches', () => {
  it('finds Applications by what people connect there', () => {
    for (const query of ['mail', 'Mailbox', 'e-mail', 'imap'])
      expect(groupMatches('Integrations', 'Applications', query)).toBe(true)
    expect(groupMatches('Integrations', 'GitHub', 'mail')).toBe(false)
  })
})
