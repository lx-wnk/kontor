import { afterEach, describe, expect, it, vi } from 'vitest'
import { ALL_TIME_FROM, lastDays, localDay, summaryDays } from './localDay'

describe('local days', () => {
  afterEach(() => vi.unstubAllEnvs())

  it('takes the day of the machine, not of UTC', () => {
    vi.stubEnv('TZ', 'Europe/Berlin')
    expect(localDay(new Date('2026-12-25T23:30:00Z'))).toBe('2026-12-26')
    vi.stubEnv('TZ', 'America/New_York')
    expect(localDay(new Date('2026-12-26T02:00:00Z'))).toBe('2026-12-25')
  })

  it('counts today as one of the n days, across a clock change', () => {
    vi.stubEnv('TZ', 'Europe/Berlin')
    expect(lastDays(7, new Date('2026-10-26T22:30:00Z'))).toEqual({ from: '2026-10-20', to: '2026-10-26' })
    expect(lastDays(1, new Date('2026-01-01T12:00:00Z'))).toEqual({ from: '2026-01-01', to: '2026-01-01' })
  })

  it('lists the days without usage too', () => {
    const byDay = [{ day: '2026-10-24' }, { day: '2026-10-26' }]
    expect(summaryDays({ from: '2026-10-23', to: '2026-10-27', byDay }))
      .toEqual(['2026-10-23', '2026-10-24', '2026-10-25', '2026-10-26', '2026-10-27'])
    expect(summaryDays({ from: ALL_TIME_FROM, to: '2026-10-26', byDay })).toEqual(['2026-10-24', '2026-10-25', '2026-10-26'])
    expect(summaryDays({ from: '2026-10-23', to: '2026-10-27', byDay: [] })).toEqual([])
  })
})
