import type { OutputMessage } from '@/types'
import { describe, expect, it } from 'vitest'
import { changedFiles, groupMessages, summarizeCalls, tasksLabel } from './chatEntries'

const call = (toolName: string, over: Partial<OutputMessage> = {}): OutputMessage => ({ role: 'tool_call', content: toolName, toolName, ...over })
function summary(...messages: OutputMessage[]) {
  const [entry] = groupMessages(messages)
  return entry?.kind === 'tool_group' ? summarizeCalls(entry.calls) : ''
}

describe('groupMessages', () => {
  it('makes one group of everything between two messages', () => {
    const entries = groupMessages([
      { role: 'human', content: 'Go' },
      call('Read', { timestamp: 't1' }),
      { role: 'tool_result', content: 'x', timestamp: 't2' },
      { role: 'subagent', content: 'Check callers', timestamp: 't3' },
      { role: 'task', content: 'Ship it', timestamp: 't4' },
      { role: 'assistant', content: 'Done' },
      call('Bash'),
    ])
    expect(entries.map(e => e.kind)).toEqual(['message', 'tool_group', 'message', 'tool_group'])
    expect(entries[1]).toMatchObject({ start: 't1', end: 't4', calls: [{ result: 'x' }, { activity: 'subagent' }, { activity: 'task' }] })
  })

  it('gives results of parallel calls to the call they belong to', () => {
    const [group] = groupMessages([
      call('Read', { toolUseId: 'a' }),
      call('Bash', { toolUseId: 'b' }),
      { role: 'tool_result', content: 'of b', toolUseId: 'b' },
      { role: 'tool_result', content: 'of a', toolUseId: 'a' },
    ])
    expect(group).toMatchObject({ calls: [{ result: 'of a' }, { result: 'of b' }] })
  })

  it('drops a result whose call is not in the part of the transcript that was read', () => {
    expect(groupMessages([{ role: 'tool_result', content: 'x', toolUseId: 'gone' }])).toEqual([])
  })
})

describe('summarizeCalls', () => {
  it('says what happened, counting a file once', () => {
    expect(summary(
      ...['a', 'b', 'a'].map(detail => call('Read', { detail })),
      call('Bash', { detail: 'ls' }),
      call('Bash', { detail: 'ls' }),
      call('Edit', { detail: 'a' }),
    )).toBe('Read 2 files, ran 2 commands, edited 1 file')
  })

  it('names a single other tool and counts several', () => {
    expect(summary(call('mcp__kontor__list_tasks'))).toBe('Used kontor list_tasks')
    expect(summary(call('WebFetch'), call('Skill'), call('Grep'))).toBe('Used 2 tools, searched once')
  })
})

it('lists each edited file once, never a file that was only read', () => {
  expect(changedFiles(groupMessages([
    call('Read', { filePath: '/r/a' }),
    call('Edit', { filePath: '/r/b' }),
    { role: 'assistant', content: 'And' },
    call('Write', { filePath: '/r/c' }),
    call('Edit', { filePath: '/r/b' }),
  ]))).toEqual(['/r/b', '/r/c'])
})

it('counts the tasks that are done', () => {
  expect(tasksLabel([{ status: 'completed' }, { status: 'pending' }])).toBe('Tasks, 1 of 2 done')
})
