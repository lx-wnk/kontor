import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { OPEN_SETTINGS } from '@/composables/openTask'
import CalendarCard from '../CalendarCard.vue'

const openSettings = vi.fn()

async function card(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })))
  const w = mount(CalendarCard, { global: { provide: { [OPEN_SETTINGS as symbol]: openSettings } } })
  await flushPromises()
  return w
}

afterEach(() => vi.unstubAllGlobals())

describe('calendarCard', () => {
  it('leads to the settings while nothing is connected', async () => {
    const w = await card(200, { connected: false, events: [], problems: [] })
    await w.get('button').trigger('click')
    expect(openSettings).toHaveBeenCalledWith('calendar')
  })

  it('shows appointments, the way into the call and a source that failed', async () => {
    const start = new Date()
    const w = await card(200, {
      connected: true,
      events: [{ id: '1', title: 'Review', calendar: 'Work', start, end: new Date(start.getTime() + 60_000), allDay: false, joinUrl: 'https://meet.google.com/abc' }],
      problems: ['Team: the server answered HTTP 500.'],
    })
    expect(w.get('[data-testid="zentrale-calendar-event"]').text()).toContain('Review')
    expect(w.get('a').attributes()).toMatchObject({ 'href': 'https://meet.google.com/abc', 'rel': 'noopener noreferrer', 'aria-label': 'Join Review' })
    expect(w.get('[role="alert"]').text()).toContain('HTTP 500')
  })

  it('is not there where Kontor asks for a login', async () => {
    expect((await card(404, {})).find('section').exists()).toBe(false)
  })

  it('says why loading failed', async () => {
    expect((await card(503, { error: 'No key.' })).get('[role="alert"]').text()).toBe('No key.')
  })
})
