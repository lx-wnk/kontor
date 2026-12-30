import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import RefinementChat from '@/features/pipeline/components/RefinementChat.vue'

const sendMessage = vi.fn()

vi.mock('@/features/pipeline/composables/useRefinementChat', () => ({
  useRefinementChat: () => ({
    messages: ref([]),
    isStreaming: ref(false),
    error: ref(null),
    approvalReady: ref(false),
    syncStatus: vi.fn(),
    stop: vi.fn(),
    loadHistory: vi.fn(),
    sendMessage,
    confirm: vi.fn(),
    phaseLabel: (p: string) => p,
  }),
}))

afterEach(() => vi.clearAllMocks())

describe('refinementChat of a task nobody has refined yet', () => {
  it('names the task and starts its refinement without a text to type', async () => {
    const wrapper = mount(RefinementChat, {
      props: {
        open: true,
        task: { id: 't1', slug: 's', title: 'Greet in German', description: 'Print Hallo.', currentStage: 'backlog' } as any,
        slotLoader: async () => [],
      },
    })
    await flushPromises()

    expect(wrapper.get('[data-testid="refinement-title"]').text()).toBe('Greet in German')
    expect(wrapper.get('[data-testid="refinement-description"]').text()).toBe('Print Hallo.')
    await wrapper.get('[data-testid="refinement-start"]').trigger('click')
    expect(sendMessage).toHaveBeenCalledWith('Refine this task.')
  })
})
