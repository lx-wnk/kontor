import { describe, expect, it } from 'vitest'
import { laterChoices } from '../laterChoices'

const at = (...d: [number, number, number, number]) => new Date(2026, ...d)
const list = (now: Date, mail = false) => laterChoices(now, mail).map(c => [c.label, c.at])

describe('laterChoices', () => {
  it('offers an hour, tomorrow morning and the next Monday morning', () => {
    // Tuesday
    expect(list(at(11, 29, 20, 15))).toEqual([
      ['In 1 hour', at(11, 29, 21, 15)],
      ['Tomorrow, 9:00', at(11, 30, 9, 0)],
      ['Monday, 9:00', new Date(2027, 0, 4, 9)],
    ])
    // Monday: the next one, not today
    expect(list(at(11, 28, 8, 0))[2]).toEqual(['Monday, 9:00', new Date(2027, 0, 4, 9)])
  })

  it('leaves Monday out on a Sunday, where it is tomorrow, and for a mail', () => {
    expect(list(at(11, 27, 8, 0))).toHaveLength(2)
    expect(list(at(11, 29, 8, 0), true)).toHaveLength(2)
  })
})
