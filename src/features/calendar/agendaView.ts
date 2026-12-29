import type { CalendarEvent } from './calendarApi'

export interface AgendaView {
  /** Running or still to come today, whole days last. */
  today: { event: CalendarEvent, when: string, now: boolean }[]
  /** One line about tomorrow. */
  tomorrow: string
}

const clock = (d: Date) => d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

export function agendaView(events: readonly CalendarEvent[], now: Date): AgendaView {
  const midnight = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days)
  const [tomorrow, dayAfter] = [midnight(1), midnight(2)]
  const all = events.map(event => ({ event, start: new Date(event.start), end: new Date(event.end) }))

  const today = all
    .filter(e => e.start < tomorrow && (e.end > now || e.start >= now))
    .sort((a, b) => Number(a.event.allDay) - Number(b.event.allDay))
    .map(({ event, start, end }) => {
      const running = !event.allDay && start <= now
      const when = event.allDay ? 'All day' : running ? `Until ${end < tomorrow ? clock(end) : 'tomorrow'}` : clock(start)
      return { event, when, now: running }
    })

  const next = all.filter(e => e.start < dayAfter && (e.start >= tomorrow || (e.event.allDay && e.end > tomorrow)))
  const first = next.find(e => !e.event.allDay)
  return {
    today,
    tomorrow: next.length === 0
      ? 'Nothing tomorrow.'
      : `Tomorrow: ${next.length} ${next.length === 1 ? 'event' : 'events'}${first ? `, first at ${clock(first.start)}` : ''}.`,
  }
}
