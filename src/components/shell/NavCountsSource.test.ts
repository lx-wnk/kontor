import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import NavCountsSource from './NavCountsSource.vue'

const total = ref(4)
const fresh = ref(0)
vi.mock('@/features/fleet', () => ({ useFleetCounts: () => ({ total, needsYou: ref(0) }) }))
vi.mock('@/features/github', () => ({ useGitHubFresh: () => ({ fresh, markSeen: vi.fn() }) }))

describe('navCountsSource', () => {
  it('reports the Fleet total and the fresh GitHub items, and again when they change', async () => {
    const w = mount(NavCountsSource)
    expect(w.emitted('counts')).toEqual([[4, 0]])
    fresh.value = 2
    await Promise.resolve()
    expect(w.emitted('counts')?.at(-1)).toEqual([4, 2])
  })
})
