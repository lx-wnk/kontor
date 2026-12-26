import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import StageCostWaterfall from '../StageCostWaterfall.vue'

describe('stageCostWaterfall', () => {
  it('marks a run without a known price and the total that misses it', () => {
    const row = { stage: 'implementation' as const, iteration: 0, tokensUsed: 1000, startedAt: null, endedAt: null }
    const w = mount(StageCostWaterfall, { props: { rows: [{ ...row, costCents: 150 }, { ...row, iteration: 1, costCents: 0 }] } })
    expect(w.findAll('tbody tr').map(r => r.findAll('td')[3].text())).toEqual(['$1.50', '?'])
    expect(w.findAll('tfoot td')[3].text()).toBe('≥ $1.50')
  })
})
