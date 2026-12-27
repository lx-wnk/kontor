import { describe, expect, it } from 'vitest'
import { forecastLimit } from '../usePlanUsage'

const HOUR = 3_600_000
const START = Date.parse('2026-10-01T08:00:00Z')
const LENGTH = 5 * HOUR

function forecast(usedPct: number, sampledAfter: number, now = sampledAfter) {
  return forecastLimit({ usedPct, resetsAt: new Date(START + LENGTH).toISOString() }, LENGTH, START + sampledAfter, START + now)
}

describe('forecastLimit', () => {
  it('names the moment when the limit comes before the reset', () => {
    // 60% in 2h is 30% an hour: full after 3h20m.
    expect(forecast(60, 2 * HOUR)).toEqual({ pctAtReset: 150, fullAt: START + 200 * 60_000 })
  })

  it('names the share at the reset when the limit is not reached', () => {
    expect(forecast(20, 2 * HOUR)).toEqual({ pctAtReset: 50, fullAt: null })
    expect(forecast(40, 2 * HOUR)).toEqual({ pctAtReset: 100, fullAt: null })
    expect(forecast(0, 2 * HOUR)).toEqual({ pctAtReset: 0, fullAt: null })
  })

  it('keeps the pace of the report, not of the time since', () => {
    expect(forecast(60, 2 * HOUR, 3 * HOUR)).toEqual(forecast(60, 2 * HOUR))
  })

  it('says nothing right after the start, after the reset, or for a report from before the window', () => {
    expect(forecast(10, 0.2 * HOUR)).toBeNull()
    expect(forecast(60, 2 * HOUR, 5 * HOUR)).toBeNull()
    expect(forecast(60, -HOUR)).toBeNull()
  })
})
