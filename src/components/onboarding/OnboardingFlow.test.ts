import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { axe } from '../../utils/testA11y'
import OnboardingFlow from './OnboardingFlow.vue'

vi.stubGlobal('fetch', vi.fn(() => Promise.resolve({
  ok: true,
  json: () => Promise.resolve({}),
} as Response)))

describe('onboardingFlow — AppModal migration', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    document.body.style.overflow = ''
    document.body.style.paddingRight = ''
  })

  it('renders through AppModal with a single dialog root and no axe violations', async () => {
    const wrapper = mount(OnboardingFlow, {
      props: { open: true },
      attachTo: document.body,
    })
    await flushPromises()

    const dialogs = document.querySelectorAll('[role="dialog"]')
    expect(dialogs).toHaveLength(1)
    expect(dialogs[0].getAttribute('aria-labelledby')).toBe('onboarding-title')

    const results = await axe(dialogs[0] as HTMLElement)
    expect(results).toHaveNoViolations()

    wrapper.unmount()
  })

  it('moves focus into the modal panel on open (AppModal focus lifecycle)', async () => {
    const wrapper = mount(OnboardingFlow, {
      props: { open: true },
      attachTo: document.body,
    })
    await flushPromises()

    const panel = document.querySelector('.base-modal-box')
    expect(panel).not.toBeNull()
    expect(document.activeElement).toBe(panel)

    wrapper.unmount()
  })

  it('closing via AppModal (Escape) invokes skip and emits close', async () => {
    const wrapper = mount(OnboardingFlow, {
      props: { open: true },
      attachTo: document.body,
    })
    await flushPromises()

    const dialog = document.querySelector('[role="dialog"]') as HTMLElement
    dialog.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()

    expect(wrapper.emitted('close')).toHaveLength(1)

    wrapper.unmount()
  })
})

describe('onboardingFlow — five-step stepper', () => {
  function stubStatus(status: Record<string, unknown>, calls: Array<[string, RequestInit | undefined]> = []) {
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
      calls.push([url, init])
      const body = url === '/api/onboarding/status' && !init?.method ? status : ['/api/sessions', '/api/projects', '/api/projects/suggestions'].includes(url) ? [] : {}
      return Promise.resolve({ ok: true, json: () => Promise.resolve(body) } as Response)
    }))
  }
  // The modal teleports to <body>, so the wrapper cannot see it.
  const current = (_w: ReturnType<typeof mount>) => Array.from(document.querySelectorAll('.k-step--current')).map(l => l.getAttribute('data-testid'))

  afterEach(() => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve({ ok: true, json: () => Promise.resolve({}) } as Response)))
  })

  it('finishes the CLI step by itself and waits on the dashboard connection', async () => {
    stubStatus({ completed: false, cliInstalled: true, cliVersion: '2.1.0', mcpRegistered: false })
    const w = mount(OnboardingFlow, { props: { open: true }, attachTo: document.body })
    await flushPromises()
    expect(current(w)).toEqual(['onboarding-step-mcp'])
    expect(document.querySelector('[data-testid="onboarding-step-cli"]')?.textContent).toContain('v2.1.0 detected')
    expect(document.querySelectorAll('.k-steps > li')).toHaveLength(5)
    w.unmount()
  })

  it('offers the last session of each folder, not every past session', async () => {
    const session = (sessionId: string, folder: string) => ({ sessionId, projectPath: `/home/me/${folder}`, projectName: folder, lastModified: '2026-12-29T10:00:00Z', firstPrompt: null, isRunning: false })
    const listed = [session('a2', 'alpha'), session('a1', 'alpha'), ...['b', 'c', 'd', 'e', 'f'].map(f => session(f, f))]
    vi.stubGlobal('fetch', vi.fn((url: string) => {
      const bodies: Record<string, unknown> = {
        '/api/onboarding/status': { completed: false, cliInstalled: true, cliVersion: '2.1.0', mcpRegistered: true },
        '/api/sessions': listed,
        '/api/projects': [{ id: 'p', name: 'p', slug: 'p' }],
      }
      return Promise.resolve({ ok: true, json: () => Promise.resolve(bodies[url] ?? {}) } as Response)
    }))
    const w = mount(OnboardingFlow, { props: { open: true }, attachTo: document.body })
    await flushPromises()
    const rows = Array.from(document.querySelectorAll('.wiz-session code')).map(c => c.textContent)
    expect(rows).toEqual(['alpha', 'b', 'c', 'd', 'e'].map(f => `/home/me/${f}`))
    w.unmount()
  })

  it('lets a missing CLI be skipped, then reaches Done with a per-step summary', async () => {
    const calls: Array<[string, RequestInit | undefined]> = []
    stubStatus({ completed: false, cliInstalled: false, cliVersion: '', mcpRegistered: false }, calls)
    const w = mount(OnboardingFlow, { props: { open: true }, attachTo: document.body })
    await flushPromises()
    expect(current(w)).toEqual(['onboarding-step-cli'])
    for (const id of ['cli', 'mcp', 'projects', 'session']) {
      await (document.querySelector(`[data-testid="onboarding-skip-${id}"]`) as HTMLElement).click()
      await flushPromises()
    }
    expect(current(w)).toEqual(['onboarding-step-done'])
    expect(document.querySelector('[data-testid="onboarding-step-done"]')?.textContent).toContain('Skipped')
    await (document.querySelector('[data-testid="onboarding-done"]') as HTMLElement).click()
    await flushPromises()
    expect(calls.some(([u, i]) => u === '/api/onboarding/status' && i?.method === 'PATCH')).toBe(true)
    expect(w.emitted('close')).toHaveLength(1)
    w.unmount()
  })
})
