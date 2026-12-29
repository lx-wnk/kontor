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
    expect(view.tomorrow).toBe('Tomorrow: 1 event.')
  })

  it('names the first appointment of tomorrow', () => {
    expect(agendaView([event('a', at(30), at(31), true), event('b', at(30, 9), at(30, 10))], now).tomorrow)
      .toBe(`Tomorrow: 2 events, first at ${clock(at(30, 9))}.`)
    expect(agendaView([], now)).toEqual({ today: [], tomorrow: 'Nothing tomorrow.' })
  })
})
