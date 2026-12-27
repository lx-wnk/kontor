import type { PendingPermission } from '@/types'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { usePairing } from '@/composables/usePairing'
import { toast } from '@/composables/useToast'
import HeldPermission from './HeldPermission.vue'

vi.mock('@/composables/useToast', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const command = `cat <<'E'\n${'a long line '.repeat(200)}\nE`

function request(over: Partial<PendingPermission> = {}): PendingPermission {
  return {
    id: 'h1',
    tool: 'Bash',
    pattern: 'cat <<\'E\'',
    patternElided: 2400,
    requestedAt: '2026-12-26T09:00:00Z',
    cwd: '/work/project',
    input: [{ name: 'command', value: command }, { name: 'description', value: 'Print' }],
    ...over,
  }
}

const mountIt = (over: Partial<PendingPermission> = {}) => mount(HeldPermission, { props: { request: request(over), project: 'demo' } })
const has = (w: ReturnType<typeof mountIt>, id: string) => w.find(`[data-testid="${id}"]`).exists()

describe('heldPermission', () => {
  const fetchMock = vi.fn()
  beforeEach(() => {
    vi.useFakeTimers()
    usePairing().paired.value = true
    fetchMock.mockReset().mockResolvedValue({ ok: true, status: 200 })
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('shows the whole call and its folder', () => {
    const w = mountIt()
    expect(w.findAll('[data-testid="held-field"] dd').map(d => d.element.textContent!.trim())).toEqual([command, 'Print'])
    expect(w.get('[data-testid="held-cwd"]').text()).toBe('/work/project')
    expect(has(w, 'held-elided')).toBe(false)
  })

  it('says so when a part of the call is missing', () => {
    const w = mountIt({ input: [{ name: 'content', value: 'x', elided: 12 }] })
    expect(w.get('[data-testid="held-elided"]').text()).toContain('12 characters cut off')
  })

  it('says that the call contains hidden characters', () => {
    expect(has(mountIt(), 'held-hidden')).toBe(false)
    const w = mountIt({ hidden: true })
    expect(w.get('[data-testid="held-hidden"]').text()).toContain('contains hidden characters')
  })

  it('says so while a part of the call is out of sight below', async () => {
    const heights = vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockReturnValue(500)
    vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(200)
    const w = mountIt()
    await w.vm.$nextTick()
    expect(w.get('[data-testid="held-more"]').text()).toContain('More below')
    const box = w.get('dl')
    box.element.scrollTop = 300
    await box.trigger('scroll')
    expect(has(w, 'held-more')).toBe(false)

    heights.mockReturnValue(900)
    await w.setProps({ request: request({ id: 'h2' }) })
    await w.vm.$nextTick()
    expect(has(w, 'held-more')).toBe(true)
    vi.restoreAllMocks()
  })

  it('takes no click before the call has been on screen for a moment', async () => {
    const w = mountIt()
    await w.get('[data-testid="held-allow"]').trigger('click')
    await vi.advanceTimersByTimeAsync(500)
    expect(fetchMock).not.toHaveBeenCalled()

    await w.setProps({ request: request({ id: 'h2' }) })
    await w.get('[data-testid="held-allow"]').trigger('click')
    expect(fetchMock).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="held-allow"]').trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock.mock.calls.map(c => [c[0], JSON.parse(c[1].body)])).toEqual([['/api/hooks/permission/respond', { id: 'h2', decision: 'allow' }]])
  })

  it('offers no Allow against the user\'s own deny rule', () => {
    const w = mountIt({ deniedBy: 'Bash(cat:*)', deniedByElided: 7 })
    expect(has(w, 'held-allow')).toBe(false)
    expect(has(w, 'held-deny')).toBe(true)
    expect(w.get('[data-testid="permission-denied-by-rule"]').text()).toBe('Denied by your rule Bash(cat:*)…')
    expect(w.get('[data-testid="denied-by-elided"]').attributes('title')).toContain('7')
  })

  it('tells an unpaired browser how to pair instead of offering buttons', () => {
    usePairing().paired.value = false
    const w = mountIt()
    expect(has(w, 'held-allow')).toBe(false)
    expect(has(w, 'held-deny')).toBe(false)
    expect(has(w, 'held-field')).toBe(true)
    expect(w.get('[data-testid="pairing-hint"]').text()).toContain('Answer it in the terminal')
    // This page's own address is localhost, where nothing is ever paired.
    expect(w.get('[data-testid="pairing-address"]').attributes('href')).toBe(`http://127.0.0.1:${location.port}`)
    expect(w.get('[data-testid="pairing-command"]').text()).toBe(`kontor open --url http://127.0.0.1:${location.port}`)
  })

  it('says when the answer came too late, without an error', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 409 })
    const w = mountIt()
    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="held-allow"]').trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    expect(toast.info).toHaveBeenCalledWith(expect.stringContaining('Too late'))
    expect(toast.error).not.toHaveBeenCalled()
  })
})
