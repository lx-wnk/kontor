import type { UpdateStatus } from '../composables/useUpdate'
import type { Agent, PipelineTask } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAgents } from '@/features/agents'
import { useTasks } from '@/features/pipeline'
import { useUpdate } from '../composables/useUpdate'
import UpdateDialog from './UpdateDialog.vue'

const latest = { version: '0.2.0', prerelease: false, notes: '### Added\n- a **thing**\n\n## Install\n\ncurl it', url: 'https://github.com/lx-wnk/kontor/releases/tag/v0.2.0', publishedAt: '' }
const idle: UpdateStatus = { current: '0.1.0', enabled: true, available: true, skipped: false, method: 'self', latest }

const calls: string[] = []
let server: UpdateStatus
let applyAnswer: () => Response

const el = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)
let wrapper: ReturnType<typeof mount>

function open(status: UpdateStatus) {
  server = status
  const update = useUpdate()
  update.status.value = status
  update.dialogOpen.value = true
  wrapper = mount(UpdateDialog, { attachTo: document.body })
}

describe('updateDialog', () => {
  beforeEach(() => {
    calls.length = 0
    applyAnswer = () => new Response('{}', { status: 202 })
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}${init?.body ? ` ${init.body}` : ''}`)
      if (url === '/api/update/apply')
        return Promise.resolve(applyAnswer())
      if (url === '/api/settings/updates.skipped')
        return Promise.resolve(new Response('{"key":"updates.skipped","value":"0.2.0","applied":"live"}'))
      return Promise.resolve(new Response(JSON.stringify(server)))
    }))
  })
  afterEach(() => {
    wrapper.unmount()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    useUpdate().status.value = null
    useAgents({ autoStart: false }).agents.value = []
    useTasks({ autoStart: false }).tasks.value = []
  })

  it('shows the notes as rendered text, without the install commands of the release page', () => {
    open(idle)
    expect(document.querySelector('#update-title')!.textContent).toContain('Kontor 0.2.0')
    expect(document.body.textContent).toContain('You are running 0.1.0')
    expect(el('update-notes')!.querySelector('strong')!.textContent).toBe('thing')
    expect(el('update-notes')!.textContent).not.toContain('curl it')
    expect(el('update-agents')).toBeNull()
  })

  it('says what the restart does to running work', async () => {
    useAgents({ autoStart: false }).agents.value = [{ sessionId: 'a', status: 'active', working: true }] as Agent[]
    useTasks({ autoStart: false }).tasks.value = [
      { id: 'own process', latestStageRunStatus: 'running', activePid: 42 },
      { id: 'acp', latestStageRunStatus: 'running', activePid: null },
    ] as PipelineTask[]
    open(idle)
    expect(el('update-agents')!.textContent).toContain('1 agent is working and keeps running during the restart.')
    expect(el('update-agents')!.textContent).toContain('1 task runs inside Kontor. The restart interrupts it.')
  })

  it('updates: progress with bytes, cancel until installing starts, no way to close it', async () => {
    vi.useFakeTimers()
    open(idle)
    server = { ...idle, progress: { state: 'downloading', version: '0.2.0', done: 21e6, total: 42e6 } }
    el('update-apply')!.click()
    await flushPromises()
    expect(calls).toContain('POST /api/update/apply')
    expect(el('update-step')!.textContent).toContain('Downloading, 21 of 42 MB')
    expect(document.querySelector('[role="progressbar"]')!.getAttribute('aria-valuenow')).toBe('40')
    expect(document.querySelector('[aria-label="Close"]')).toBeNull()
    expect((el('update-cancel') as HTMLButtonElement).disabled).toBe(false)
    document.querySelector('[role="dialog"]')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(useUpdate().dialogOpen.value).toBe(true)

    server = { ...idle, progress: { state: 'installing', version: '0.2.0', done: 42e6, total: 42e6 } }
    await vi.advanceTimersByTimeAsync(500)
    expect(el('update-step')!.textContent).toContain('Installing')
    expect((el('update-cancel') as HTMLButtonElement).disabled).toBe(true)
    server = idle
    await vi.advanceTimersByTimeAsync(500) // ends the polling
  })

  it('cancel goes back to the notes', async () => {
    vi.useFakeTimers()
    open({ ...idle, progress: { state: 'downloading', version: '0.2.0', done: 0, total: 0 } }) // e.g. after a reload
    await flushPromises()
    server = idle
    el('update-cancel')!.click()
    await flushPromises()
    expect(calls).toContain('POST /api/update/cancel')
    expect(el('update-notes')).not.toBeNull()
    await vi.advanceTimersByTimeAsync(500)
  })

  it('shows a failed update in place and offers to try again', async () => {
    open({ ...idle, progress: { state: 'failed', version: '0.2.0', done: 0, total: 0, error: 'archive sha256 differs' } })
    expect(el('update-failure')!.textContent).toContain('archive sha256 differs')
    expect(el('update-apply')!.textContent).toContain('Try again')
  })

  it('shows why an update could not even start', async () => {
    applyAnswer = () => new Response('{"error":"no newer release known"}', { status: 409 })
    open(idle)
    el('update-apply')!.click()
    await flushPromises()
    expect(el('update-failure')!.textContent).toContain('no newer release known')
  })

  it('skips the version on the server and closes', async () => {
    open(idle)
    el('update-skip')!.click()
    await flushPromises()
    expect(calls).toContain('PATCH /api/settings/updates.skipped {"value":"0.2.0"}')
    expect(useUpdate().dialogOpen.value).toBe(false)
  })

  it('gives a Homebrew copy the brew command and a manual one the reason and the download', () => {
    open({ ...idle, method: 'homebrew', command: 'brew upgrade --cask lx-wnk/tap/kontor' })
    expect(el('update-command')!.textContent).toBe('brew upgrade --cask lx-wnk/tap/kontor')
    expect(el('update-apply')).toBeNull()
    wrapper.unmount()
    open({ ...idle, method: 'manual', reason: 'Kontor runs from a disk image.' })
    expect(el('update-reason')!.textContent).toContain('Kontor runs from a disk image.')
    expect(el('update-apply')).toBeNull()
    expect(el('update-download')!.getAttribute('href')).toBe(latest.url)
  })
})
