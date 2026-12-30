import type { NextThing } from '@/features/mission'
import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, ref } from 'vue'
import { FINISHED, OPEN_TASK } from '@/composables/openTask'
import FinishedCard from '../FinishedCard.vue'

const markSeen = vi.hoisted(() => vi.fn())
vi.mock('@/features/mission', () => ({
  markSeen,
  NextThingCard: { props: ['next'], emits: ['open', 'put-away'], template: '<button @click="$emit(\'open\', next.taskId)" @contextmenu="$emit(\'put-away\')">{{ next.title }}</button>' },
}))

const items = ref<NextThing[]>([])
const openTask = vi.fn()
const card = () => mount(FinishedCard, { global: { provide: { [FINISHED as symbol]: computed(() => items.value), [OPEN_TASK as symbol]: openTask } } })

describe('finishedCard', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    items.value = [{ kind: 'finished', key: 'finished:t1', since: '2026-12-28T10:00:00Z', taskId: 't1', taskTitle: '', projectName: '', stage: '', title: 'Add search', why: '' }]
  })

  it('opens a finished task', async () => {
    const w = card()
    expect(w.get('[data-testid="zentrale-finished-count"]').text()).toBe('1')
    await w.get('li button').trigger('click')
    expect(openTask).toHaveBeenCalledWith('t1')
  })

  it('puts one away without opening it, and is gone when empty', async () => {
    const w = card()
    await w.get('li button').trigger('contextmenu')
    expect(markSeen).toHaveBeenCalledWith('finished:t1', '2026-12-28T10:00:00Z', undefined)
    expect(openTask).not.toHaveBeenCalled()
    items.value = []
    await w.vm.$nextTick()
    expect(w.find('[data-testid="zentrale-finished"]').exists()).toBe(false)
  })
})
