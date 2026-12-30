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

  it('shows the picture of the started app only when there is one and it is asked for', () => {
    const tryResult: ProjectCheck = { status: 'passed', command: 'pnpm dev', path: '/users', startedAt: '2026-12-30T10:00:00Z', endedAt: '2026-12-30T10:00:42Z' }
    const app = (over: Partial<ProjectCheck>, picture = true) => mount(ProjectCheckResult, { props: { run: { taskId: 't1', status: 'done', tryResult: { ...tryResult, ...over } } as StageRun, tryOut: true, picture } })
    const img = app({}).get('img')
    expect(img.attributes('src')).toBe('/api/tasks/t1/screenshot?v=2026-12-30T10%3A00%3A42Z')
    expect(img.attributes('alt')).toBe('The app at /users')
    expect(app({}, false).find('img').exists()).toBe(false)
    const failed = app({ status: 'failed', detail: 'no answer' })
    expect(failed.find('img').exists()).toBe(false)
    expect(failed.text()).toContain('no answer')
    expect(failed.text()).toContain('did not start')
  })

  it('calls a check running only while its run is', () => {
    expect(show('running', { status: 'running', endedAt: null }).text()).toContain('running')
    expect(show('cancelled', { status: 'running', endedAt: null }).text()).toContain('stopped')
  })
})
