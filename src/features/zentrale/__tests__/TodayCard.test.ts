import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { formatCost } from '@/utils/format'

const todayUsd = ref<number | null>(1.25)
const start = vi.fn()
const fetchSummary = vi.fn()
vi.mock('@/composables/useTodayCost', () => ({ useTodayCost: () => ({ todayUsd, start }) }))
vi.mock('@/features/insights/insightsApi', () => ({ fetchSummary }))

const { default: TodayCard } = await import('../TodayCard.vue')

describe('todayCard', () => {
  it('takes the cost from the status bar source, the rest from insights', async () => {
    fetchSummary.mockResolvedValue({ current: { costUsd: 9, tokens: 1200, sessions: 3 }, previous: { costUsd: 4 } })
    const w = mount(TodayCard)
    await flushPromises()
    expect(start).toHaveBeenCalled()
    expect(w.get('[data-testid="zentrale-today-cost"]').text()).toBe(formatCost(1.25))
    expect(w.text()).toContain('3')
    todayUsd.value = null
    await flushPromises()
    expect(w.get('[data-testid="zentrale-today-cost"]').text()).toBe('—')
  })
})
