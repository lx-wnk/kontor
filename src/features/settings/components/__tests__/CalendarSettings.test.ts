import type { CalendarSources } from '@/features/calendar'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { dismiss, useToast } from '@/composables/useToast'
import CalendarSettings from '../CalendarSettings.vue'

const mac = (over: Partial<CalendarSources['mac']> = {}): CalendarSources['mac'] => ({ available: true, access: 'granted', on: true, calendars: [], ...over })

async function panel(sources: CalendarSources, answer: (url: string, init?: RequestInit) => Response) {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) =>
    init?.method ? answer(url, init) : new Response(JSON.stringify(sources)))
  vi.stubGlobal('fetch', fetchMock)
  const w = mount(CalendarSettings)
  await flushPromises()
  const calls = () => fetchMock.mock.calls.filter(([, init]) => init?.method).map(([url, init]) => [init!.method, url, init!.body && JSON.parse(init!.body as string)])
  return { w, calls }
}

afterEach(() => vi.unstubAllGlobals())

describe('calendarSettings', () => {
  it('asks macOS only when the switch is used', async () => {
    const { w, calls } = await panel({ mac: mac({ on: false, access: 'unasked' }), feeds: [] }, () => new Response(JSON.stringify({ mac: mac(), feeds: [] })))
    expect(calls()).toEqual([])
    await w.get('[data-testid="calendar-mac"]').trigger('click')
    await flushPromises()
    expect(calls()).toEqual([['POST', '/api/calendar/mac/connect', undefined]])
    expect(w.get('[data-testid="calendar-mac"]').attributes('aria-checked')).toBe('true')
  })

  it('links to System Settings while macOS refuses access', async () => {
    const sources = { mac: mac({ on: false, access: 'denied' }), feeds: [] }
    const { w } = await panel(sources, () => new Response())
    expect(w.get('[data-testid="calendar-open-settings"]').attributes('href')).toContain('Privacy_Calendars')

    sources.mac.access = 'granted'
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(w.find('[data-testid="calendar-open-settings"]').exists()).toBe(false)
    expect(w.get('[data-testid="calendar-mac"]').attributes('disabled')).toBeUndefined()
  })

  it('offers System Settings in the message when macOS refuses', async () => {
    const sources = { mac: mac({ on: false, access: 'unasked' }), feeds: [] }
    const { w } = await panel(sources, () => {
      sources.mac.access = 'denied'
      return new Response(JSON.stringify({ error: 'macOS does not let Kontor read your calendars.' }), { status: 400 })
    })
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    await w.get('[data-testid="calendar-mac"]').trigger('click')
    await flushPromises()

    const shown = useToast().toasts.value.at(-1)!
    expect(shown).toMatchObject({ type: 'error', message: 'macOS does not let Kontor read your calendars.' })
    shown.action!.run()
    expect(open.mock.calls[0][0]).toContain('Privacy_Calendars')
    dismiss(shown.id)
    open.mockRestore()
  })

  it('hides one calendar and keeps the others hidden', async () => {
    const calendars = [{ id: 'a', title: 'A', account: '', hidden: false }, { id: 'b', title: 'B', account: '', hidden: true }]
    const { w, calls } = await panel({ mac: mac({ calendars }), feeds: [] }, () => new Response(JSON.stringify({ key: 'calendar.macHidden', value: 'a,b', applied: 'live' })))
    await w.get('input[type="checkbox"]').trigger('change')
    await flushPromises()
    expect(calls()).toEqual([['PATCH', '/api/settings/calendar.macHidden', { value: 'a,b' }]])
  })

  it('keeps a refused link in the field and says why', async () => {
    const { w } = await panel({ mac: mac({ available: false, on: false }), feeds: [] }, () => new Response(JSON.stringify({ error: 'The calendar could not be read.' }), { status: 400 }))
    expect(w.get('[data-testid="calendar-mac"]').attributes('disabled')).toBeDefined()
    await w.get('#calendar-url').setValue('https://example.com/a.ics')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('The calendar could not be read.')
    expect((w.get('#calendar-url').element as HTMLInputElement).value).toBe('https://example.com/a.ics')
  })
})
