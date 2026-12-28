import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, nextTick, ref } from 'vue'
import { PAGE_COVERED } from '@/composables/openTask'

const session = {
  pid: ref<number | null>(42),
  status: ref<'idle' | 'starting' | 'running' | 'error'>('running'),
  openRequested: ref(false),
  overlayOpen: ref(false),
  setOverlayOpen(open: boolean) {
    session.overlayOpen.value = open
  },
  ask(prefill = '') {
    void prefill
    session.openRequested.value = true
  },
}
const agents = ref([{ pid: 42, status: 'active', working: true, lastOutput: 'PR #467 has four red checks.' }])

vi.mock('../composables/useKontorSession', () => ({
  useKontorSession: () => session,
  useKontorAgent: () => computed(() => agents.value.find(a => a.pid === session.pid.value) ?? null),
}))
vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents }) }))
vi.mock('../components/KontorTile.vue', () => ({ default: { template: '<div data-testid="stub-kontor-tile"><slot name="actions" /></div>' } }))

const { default: KontorWidget } = await import('../components/KontorWidget.vue')

beforeEach(() => {
  session.pid.value = 42
  session.status.value = 'running'
  session.openRequested.value = false
  session.overlayOpen.value = false
  agents.value = [{ pid: 42, status: 'active', working: true, lastOutput: 'PR #467 has four red checks.' }]
})

// A failed assertion skips a test's own restore; the window mocks must not leak into the next test.
afterEach(() => vi.restoreAllMocks())

describe('kontorWidget', () => {
  it('shows state and the last output collapsed', () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    expect(w.get('[data-testid="kontor-collapsed-state"]').text()).toContain('working')
    expect(w.get('[data-testid="kontor-collapsed-last"]').text()).toBe('PR #467 has four red checks.')
    expect(document.querySelector('[data-testid="kontor-expanded"]')).toBeNull()
    w.unmount()
  })

  it('reads waiting only while the session is stopped on the user', async () => {
    const w = mount(KontorWidget)
    const state = () => w.get('[data-testid="kontor-collapsed-state"]').text()
    agents.value = [{ ...agents.value[0]!, status: 'waiting', working: false }]
    await nextTick()
    expect(state()).toContain('idle')
    agents.value = [{ ...agents.value[0]!, waitingFor: 'question' } as never]
    await nextTick()
    expect(state()).toContain('waiting')
    w.unmount()
  })

  it('grows on click and on "/", and collapses on Escape', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    expect(document.querySelector('[data-testid="kontor-expanded"] [data-testid="stub-kontor-tile"]')).not.toBeNull()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).toBeNull()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: '/' }))
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).not.toBeNull()
    w.unmount()
  })

  it('collapses from a labelled Minimize button in the tile header', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    const button = document.querySelector<HTMLButtonElement>('[data-testid="stub-kontor-tile"] [data-testid="kontor-collapse"]')!
    expect(button.textContent).toContain('Minimize')
    button.click()
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).toBeNull()
    w.unmount()
  })

  it('reports the overlay as open until it collapses or unmounts', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    expect(session.overlayOpen.value).toBe(true)
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    expect(session.overlayOpen.value).toBe(false)
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    expect(session.overlayOpen.value).toBe(true)
    w.unmount()
    expect(session.overlayOpen.value).toBe(false)
  })

  // "/" typed into a field is text, not a shortcut.
  it('ignores "/" typed into an input', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const input = document.createElement('input')
    document.body.appendChild(input)
    input.dispatchEvent(new KeyboardEvent('keydown', { key: '/', bubbles: true }))
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).toBeNull()
    input.remove()
    w.unmount()
  })

  it('hides and hears nothing while the settings cover the page', async () => {
    const covered = ref(false)
    const w = mount(KontorWidget, { attachTo: document.body, global: { provide: { [PAGE_COVERED as symbol]: covered } } })
    const press = (key: string) => {
      const e = new KeyboardEvent('keydown', { key, cancelable: true })
      window.dispatchEvent(e)
      return nextTick().then(() => e)
    }
    const overlay = () => document.querySelector<HTMLElement>('[data-testid="kontor-expanded"]')
    covered.value = true
    expect((await press('/')).defaultPrevented).toBe(false)
    expect(overlay()).toBeNull()
    covered.value = false
    await press('/')
    expect(overlay()!.style.display).toBe('')
    covered.value = true
    await press('Escape')
    expect(overlay()!.style.display).toBe('none')
    covered.value = false
    await nextTick()
    expect(overlay()!.style.display).toBe('')
    w.unmount()
  })

  it('leaves a second "/" alone while already open', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    const event = new KeyboardEvent('keydown', { key: '/', cancelable: true })
    window.dispatchEvent(event)
    await nextTick()
    expect(event.defaultPrevented).toBe(false)
    w.unmount()
  })

  it('opens at the collapsed cell size, then grows the height on the next frame', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const rect = { top: 300, bottom: 340, left: 10, right: 390, width: 380, height: 40, x: 10, y: 300, toJSON: () => {} } as DOMRect
    vi.spyOn(cellEl, 'getBoundingClientRect').mockReturnValue(rect)
    const innerHeightSpy = vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(800)
    const raf: { cb: FrameRequestCallback | null } = { cb: null }
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      raf.cb = cb
      return 0
    })

    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    const overlay = document.querySelector('[data-testid="kontor-expanded"]') as HTMLElement
    expect(overlay.style.height).toBe('40px')

    raf.cb?.(0)
    await nextTick()
    expect(overlay.style.height).toBe('484px')

    rafSpy.mockRestore()
    innerHeightSpy.mockRestore()
    w.unmount()
  })

  // The hub opens Kontor remotely while its own cell sits below the fold of a scrolled grid.
  it('keeps the overlay inside the window when its cell is out of view', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const rect = { top: 1036, bottom: 1076, left: 10, right: 390, width: 380, height: 40, x: 10, y: 1036, toJSON: () => {} } as DOMRect
    vi.spyOn(cellEl, 'getBoundingClientRect').mockReturnValue(rect)
    const innerHeightSpy = vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(900)
    const raf: { cb: FrameRequestCallback | null } = { cb: null }
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      raf.cb = cb
      return 0
    })

    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    raf.cb?.(0)
    await nextTick()
    const overlay = document.querySelector('[data-testid="kontor-expanded"]') as HTMLElement
    const bottom = Number.parseFloat(overlay.style.bottom)
    const height = Number.parseFloat(overlay.style.height)
    expect(bottom).toBeGreaterThanOrEqual(0)
    expect(900 - bottom - height).toBeGreaterThanOrEqual(0)

    rafSpy.mockRestore()
    innerHeightSpy.mockRestore()
    w.unmount()
  })

  it('opens downward from the top edge when its cell is scrolled above the window', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const rect = { top: -200, bottom: -160, left: 10, right: 390, width: 380, height: 40, x: 10, y: -200, toJSON: () => {} } as DOMRect
    vi.spyOn(cellEl, 'getBoundingClientRect').mockReturnValue(rect)
    const innerHeightSpy = vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(900)
    const raf: { cb: FrameRequestCallback | null } = { cb: null }
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      raf.cb = cb
      return 0
    })

    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    raf.cb?.(0)
    await nextTick()
    const overlay = document.querySelector('[data-testid="kontor-expanded"]') as HTMLElement
    expect(overlay.style.top).toBe('8px')
    expect(8 + Number.parseFloat(overlay.style.height)).toBeLessThanOrEqual(892)

    rafSpy.mockRestore()
    innerHeightSpy.mockRestore()
    w.unmount()
  })

  it('re-places on window resize while open, capped to 64% of the new height', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const rect = { top: 300, bottom: 340, left: 10, right: 390, width: 380, height: 40, x: 10, y: 300, toJSON: () => {} } as DOMRect
    vi.spyOn(cellEl, 'getBoundingClientRect').mockReturnValue(rect)
    const innerHeightSpy = vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(800)
    const raf: { cb: FrameRequestCallback | null } = { cb: null }
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
      raf.cb = cb
      return 0
    })

    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    raf.cb?.(0)
    await nextTick()
    const overlay = document.querySelector('[data-testid="kontor-expanded"]') as HTMLElement
    expect(overlay.style.height).toBe('484px')

    innerHeightSpy.mockReturnValue(400)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(overlay.style.height).toBe('256px')

    rafSpy.mockRestore()
    innerHeightSpy.mockRestore()
    w.unmount()
  })

  it('does nothing on window resize once collapsed', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const rect = { top: 300, bottom: 340, left: 10, right: 390, width: 380, height: 40, x: 10, y: 300, toJSON: () => {} } as DOMRect
    const getRectSpy = vi.spyOn(cellEl, 'getBoundingClientRect').mockReturnValue(rect)
    const innerHeightSpy = vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(800)

    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await nextTick()
    getRectSpy.mockClear()

    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(getRectSpy).not.toHaveBeenCalled()

    innerHeightSpy.mockRestore()
    w.unmount()
  })

  it('does not re-place on a scroll inside the overlay, but does on a scroll elsewhere', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    const cellEl = w.get('[data-testid="kontor-collapsed"]').element as HTMLElement
    const getRectSpy = vi.spyOn(cellEl, 'getBoundingClientRect')
    await w.get('[data-testid="kontor-collapsed"]').trigger('click')
    getRectSpy.mockClear()

    const inner = document.querySelector('[data-testid="stub-kontor-tile"]') as HTMLElement
    inner.dispatchEvent(new Event('scroll'))
    await nextTick()
    expect(getRectSpy).not.toHaveBeenCalled()

    document.dispatchEvent(new Event('scroll'))
    await nextTick()
    expect(getRectSpy).toHaveBeenCalled()

    w.unmount()
  })

  it('opens when ask() requests it, and resets the request flag', async () => {
    const w = mount(KontorWidget, { attachTo: document.body })
    expect(document.querySelector('[data-testid="kontor-expanded"]')).toBeNull()
    session.ask('[[notes/a]] ')
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).not.toBeNull()
    expect(session.openRequested.value).toBe(false)
    w.unmount()
  })

  // ask() may run before this widget mounts, e.g. across a page navigation.
  it('opens already-expanded when mounted after ask() was called', async () => {
    session.ask('[[notes/a]] ')
    const w = mount(KontorWidget, { attachTo: document.body })
    await nextTick()
    expect(document.querySelector('[data-testid="kontor-expanded"]')).not.toBeNull()
    w.unmount()
  })
})
