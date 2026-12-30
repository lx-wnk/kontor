import type { ProjectCheck, StageRun, StageRunStatus } from '@/types'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ProjectCheckResult from './ProjectCheckResult.vue'

function show(status: StageRunStatus, over: Partial<ProjectCheck>) {
  const checkResult: ProjectCheck = { status: 'passed', command: 'pnpm test', startedAt: '2026-12-30T10:00:00Z', endedAt: '2026-12-30T10:00:42Z', ...over }
  return mount(ProjectCheckResult, { props: { run: { status, checkResult } as StageRun } })
}

describe('projectCheckResult', () => {
  it('shows what failed and why, with the output open', () => {
    const w = show('done', { status: 'failed', detail: 'exit code 1', output: '<b>2 tests failed</b>' })
    expect(w.text()).toContain('failed')
    expect(w.text()).toContain('pnpm test')
    expect(w.text()).toContain('exit code 1')
    expect(w.text()).toContain('42 s')
    expect(w.get('pre').text()).toBe('<b>2 tests failed</b>')
    expect(w.get('details').attributes('open')).toBeDefined()
  })

  it('keeps the output of a passed check folded', () => {
    expect(show('done', { output: 'ok' }).get('details').attributes('open')).toBeUndefined()
  })

  it('calls a check running only while its run is', () => {
    expect(show('running', { status: 'running', endedAt: null }).text()).toContain('running')
    expect(show('cancelled', { status: 'running', endedAt: null }).text()).toContain('stopped')
  })
})
