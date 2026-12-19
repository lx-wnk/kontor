import { describe, expect, it } from 'vitest'
import { axisTicks, dayLabels } from './chartAxis'

describe('axisTicks', () => {
  it('picks a round step so five steps cover the maximum', () => {
    expect(axisTicks(37)).toEqual({ step: 10, top: 50, ticks: [50, 40, 30, 20, 10, 0] })
    expect(axisTicks(212.4).top).toBe(250)
  })

  it('keeps the step\'s own precision instead of rounding labels', () => {
    expect(axisTicks(11).ticks).toEqual([12.5, 10, 7.5, 5, 2.5, 0])
    expect(axisTicks(0.11).ticks).toEqual([0.125, 0.1, 0.075, 0.05, 0.025, 0])
  })

  it('scales to fractions of a dollar', () => {
    expect(axisTicks(0.31).top).toBeCloseTo(0.5)
  })

  it('falls back to a unit axis for empty data', () => {
    expect(axisTicks(0)).toEqual({ step: 1, top: 5, ticks: [5, 4, 3, 2, 1, 0] })
  })

  it('never lets a bar exceed the top', () => {
    for (const max of [0.01, 1, 4.9, 5, 99, 101, 12345])
      expect(axisTicks(max).top).toBeGreaterThanOrEqual(max)
  })
})

describe('dayLabels', () => {
  it('labels every day when they fit', () => {
    expect(dayLabels(['2026-10-01', '2026-10-02'])).toEqual(['1', '2'])
  })

  it('thins labels beyond 14 days but keeps the last', () => {
    const days = Array.from({ length: 30 }, (_, i) => `2026-10-${String(i + 1).padStart(2, '0')}`)
    const labels = dayLabels(days)
    expect(labels).toHaveLength(30)
    expect(labels.filter(Boolean).length).toBeLessThanOrEqual(16)
    expect(labels[29]).toBe('30')
  })
})
