import type { CalendarEvent } from './calendarApi'
import { formatDuration } from '@/utils/format'

export interface AgendaRow {
  event: CalendarEvent
  when: string
  now: boolean
  /** How long, where and in which calendar. */
  details: string
}

export interface AgendaView {
  /** Running or still to come today, whole days last. */
  today: AgendaRow[]
  tomorrow: AgendaRow[]
}

const clock = (d: Date) => d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })

export function agendaView(events: readonly CalendarEvent[], now: Date): AgendaView {
  const midnight = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days)
  const [tomorrow, dayAfter] = [midnight(1), midnight(2)]
  const all = events
    .map(event => ({ event, start: new Date(event.start), end: new Date(event.end) }))
    .sort((a, b) => Number(a.event.allDay) - Number(b.event.allDay))

  const row = ({ event, start, end }: typeof all[number], nextDay: Date): AgendaRow => {
    const running = !event.allDay && start <= now
    const when = event.allDay ? 'All day' : running ? `Until ${end < tomorrow ? clock(end) : 'tomorrow'}` : clock(start)
    const length = event.allDay
      ? end > nextDay && `until ${new Date(end.getTime() - 1).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })}`
      : end > start && formatDuration((end.getTime() - start.getTime()) / 1000).replace(' 0m', '')
    return { event, when, now: running, details: [length, event.location, event.calendar].filter(Boolean).join(' · ') }
  }

  return {
    today: all
      .filter(e => e.start < tomorrow && (e.end > now || e.start >= now))
      .map(e => row(e, tomorrow)),
    tomorrow: all
      .filter(e => e.start < dayAfter && (e.start >= tomorrow || (e.event.allDay && e.end > tomorrow)))
      .map(e => row(e, dayAfter)),
  }
}
