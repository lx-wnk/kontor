import type { CostSummary } from '../composables/useCostAnalytics'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import CostByProjectWeek from './CostByProjectWeek.vue'

const week = (start: string, costUsd: number, costUnknown = false) => ({ week: `W-${start}`, start, costUsd, costUnknown })
function project(projectName: string, costUsd: number, byWeek: ReturnType<typeof week>[]) {
  return {
    projectPath: `/p/${projectName}`,
    projectName,
    costUsd,
    inputTokens: 0,
    outputTokens: 0,
    sessions: 1,
    costUnknown: byWeek.some(w => w.costUnknown),
    byWeek,
  }
}

function table(over: Partial<CostSummary>) {
  const summary: CostSummary = {
    byModel: [],
    byProject: [project('app', 7, [week('2026-12-07', 3), week('2026-12-21', 4, true)]), project('site', 2, [week('2026-12-14', 2)])],
    byDay: [],
    byWeek: [week('2026-12-07', 3), week('2026-12-14', 2), week('2026-12-21', 4, true)],
    totalUsd: 9,
    costUnknown: true,
    totalInputTokens: 0,
    totalOutputTokens: 0,
    from: '2026-12-09',
    to: '2026-12-23',
    updatedAt: 0,
    ...over,
  }
  const w = mount(CostByProjectWeek, { props: { summary } })
  // Browsers put thin spaces around the dash of a date range.
  return w.findAll('tr').map(r => r.findAll('th, td').map(c => c.text().replace(/\s+/g, ' ')))
}

describe('costByProjectWeek', () => {
  it('lists the newest week first, cuts a week to the period and adds the weeks up', () => {
    expect(table({})).toEqual([
      ['Project', 'Total', 'Dec 21 – 23', 'Dec 14 – 20', 'Dec 9 – 13'],
      ['app', '≥ $7.00', '≥ $4.00', '—', '$3.00'],
      ['site', '$2.00', '—', '$2.00', '—'],
      ['All projects', '≥ $9.00', '≥ $4.00', '$2.00', '$3.00'],
    ])
  })

  it('names the year of a week in an earlier one and needs no sum for one project', () => {
    const rows = table({ from: '2000-01-01', to: '2026-12-23', byWeek: [week('2025-12-08', 1)], byProject: [project('app', 1, [week('2025-12-08', 1)])] })
    expect(rows).toEqual([['Project', 'Total', 'Dec 8 – 14, 2025'], ['app', '$1.00', '$1.00']])
  })
})
