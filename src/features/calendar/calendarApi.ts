import { readErrorMessage } from '@/utils/errorMessage'

// Hand-kept parity with Go `server/internal/calendar` (`Event`, `Agenda`, `Sources`).
export interface CalendarEvent {
  id: string
  title: string
  calendar: string
  /** Instants; a whole day starts and ends at midnight of the browser's zone. */
  start: string
  end: string
  allDay: boolean
  location?: string
  joinUrl?: string
}

export interface Agenda {
  connected: boolean
  events: CalendarEvent[]
  problems: string[]
}

export interface CalendarSources {
  mac: {
    /** Only the macOS app can read the calendars of the Mac. */
    available: boolean
    access?: 'unasked' | 'granted' | 'denied'
    on: boolean
    calendars: { id: string, title: string, account: string, hidden: boolean }[]
    error?: string
  }
  feeds: { id: string, name: string, host: string }[]
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/calendar/${path}`, init)
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return await res.json() as T
}

/** Today and tomorrow; null where Kontor asks for a login, which has no calendar. */
export async function fetchAgenda(): Promise<Agenda | null> {
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
  const res = await fetch(`/api/calendar/agenda?tz=${encodeURIComponent(tz)}`)
  if (res.status === 404)
    return null
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return await res.json() as Agenda
}

export const fetchSources = () => request<CalendarSources>('sources')

/** Answers once the user has decided in the dialog of macOS. */
export const connectMac = () => request<CalendarSources>('mac/connect', { method: 'POST' })

export function addFeed(name: string, url: string) {
  return request<CalendarSources>('feeds', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, url }),
  })
}

export const removeFeed = (id: string) => request<CalendarSources>(`feeds/${encodeURIComponent(id)}`, { method: 'DELETE' })
