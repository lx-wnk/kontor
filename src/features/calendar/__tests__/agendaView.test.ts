import type { CalendarEvent } from '../calendarApi'
import { describe, expect, it } from 'vitest'
import { agendaView } from '../agendaView'

const at = (day: number, h = 0, m = 0) => new Date(2026, 11, day, h, m)
const clock = (d: Date) => d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
function event(id: string, start: Date, end: Date, allDay = false): CalendarEvent {
  return { id, title: id, calendar: 'Work', start: start.toISOString(), end: end.toISOString(), allDay }
}
const now = at(29, 10, 30)

describe('agendaView', () => {
  it('lists what runs or comes today, whole days last', () => {
    const view = agendaView([
      event('holiday', at(28), at(31), true),
      event('over', at(29, 9), at(29, 10, 30)),
      event('review', at(29, 10), at(29, 11)),
      event('night', at(29, 10), at(30, 2)),
      event('call', at(29, 13, 30), at(29, 14)),
      event('reminder', at(29, 18), at(29, 18)),
    ], now)
    expect(view.today.map(t => [t.event.id, t.when, t.now])).toEqual([
      ['review', `Until ${clock(at(29, 11))}`, true],
      ['night', 'Until tomorrow', true],
      ['call', clock(at(29, 13, 30)), false],
      ['reminder', clock(at(29, 18)), false],
      ['holiday', 'All day', false],
    ])
    expect(view.tomorrow.map(t => [t.event.id, t.when])).toEqual([['holiday', 'All day']])
  })

  it('lists tomorrow with time, length and place', () => {
    const { tomorrow } = agendaView([
      event('a', at(30), at(31), true),
      { ...event('b', at(30, 9), at(30, 9, 45)), location: 'Room 1' },
      event('c', at(30, 10), at(30, 11)),
      event('later', at(31, 9), at(31, 10)),
    ], now)
    expect(tomorrow.map(t => [t.event.id, t.when, t.details])).toEqual([
      ['b', clock(at(30, 9)), '45m · Room 1 · Work'],
      ['c', clock(at(30, 10)), '1h · Work'],
      ['a', 'All day', 'Work'],
    ])
    expect(agendaView([], now)).toEqual({ today: [], tomorrow: [] })
  })

  it('names the last day of several whole days, also where macOS ends them a second early', () => {
    const last = at(31).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })
    for (const end of [at(32), new Date(at(32).getTime() - 1000)]) {
      const view = agendaView([event('holiday', at(28), end, true)], now)
      expect([view.today[0]?.details, view.tomorrow[0]?.details]).toEqual([`until ${last} · Work`, `until ${last} · Work`])
    }
  })
})
