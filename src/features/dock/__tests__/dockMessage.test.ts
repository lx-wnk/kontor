import type { NextThing } from '@/features/mission'
import { describe, expect, it } from 'vitest'
import { composeMessage, kontorConfirms } from '../dockMessage'

describe('composeMessage', () => {
  it('sends the text unchanged when nothing is attached', () => {
    expect(composeMessage('What needs me?', [])).toBe('What needs me?')
  })

  it('prefixes attached refs as a short reference block', () => {
    expect(composeMessage('Add that tests run with -race', [
      { kind: 'note', id: 'Lessons/go.md', label: 'Go lessons' },
      { kind: 'agent', id: 'local:s1', label: 'kontor · fix/hooks' },
    ])).toBe('Context:\n- note: Go lessons (Lessons/go.md)\n- agent: kontor · fix/hooks (local:s1)\n\nAdd that tests run with -race')
  })

  it('does not repeat an id that is its own label', () => {
    expect(composeMessage('Summarise', [{ kind: 'note', id: 'a.md', label: 'a.md' }])).toBe('Context:\n- note: a.md\n\nSummarise')
  })

  it('names a page by its title only', () => {
    expect(composeMessage('Why is it red?', [
      { kind: 'page', id: 'page:zentrale', label: 'Zentrale' },
      { kind: 'note', id: 'a.md', label: 'A' },
    ])).toBe('Context:\n- page: Zentrale\n- note: A (a.md)\n\nWhy is it red?')
  })

  it('leaves a slash command bare, it would not run behind a prefix', () => {
    expect(composeMessage('/compact', [{ kind: 'note', id: 'a.md', label: 'A' }])).toBe('/compact')
  })
})

function thing(over: Partial<NextThing>): NextThing {
  return { kind: 'question', key: 'k', since: '', taskId: '', taskTitle: '', projectName: '', stage: '', why: '', ...over }
}

describe('kontorConfirms', () => {
  const agent = { pid: 7, sessionId: 's7', pipelineTaskId: undefined }

  it('keeps only what the Kontor session itself waits on', () => {
    const own = thing({ key: 'question:s7', pid: 7, sessionId: 's7' })
    const dialog = thing({ kind: 'dialog', key: 'dialog:s7', pid: 7, sessionId: 's7' })
    const other = thing({ key: 'question:s8', pid: 8, sessionId: 's8' })
    const finished = thing({ kind: 'finished', key: 'finished:s7', pid: 7, sessionId: 's7' })
    const blocked = thing({ kind: 'blocked', key: 'blocked:s7', pid: 7 })
    expect(kontorConfirms([own, other, dialog, finished, blocked], agent)).toEqual([own, dialog, blocked])
  })

  it('takes permissions of the task the session works on', () => {
    const perm = thing({ kind: 'permission', key: 'permission:r1', taskId: 't1' })
    expect(kontorConfirms([perm], agent)).toEqual([])
    expect(kontorConfirms([perm], { ...agent, pipelineTaskId: 't1' })).toEqual([perm])
  })

  it('is empty without a session', () => {
    expect(kontorConfirms([thing({ pid: 7 })], null)).toEqual([])
  })
})
