import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { latestModel } from '@/utils/models'
import StageSettings from '../StageSettings.vue'

vi.mock('@/composables/useSpawners', () => ({ useSpawners: () => ({ spawners: { value: [] } }) }))

const none = { backlog: '', plan_review: '', implementation: '', self_review: '', finalization: '' }

function mountStages(models: Partial<typeof none>) {
  return mount(StageSettings, { props: { idPrefix: 'x', inheritSpawner: 'Auto', inheritModel: 'Default', models: { ...none, ...models }, spawners: none } })
}

describe('stage settings', () => {
  it('lists every stage that runs an agent, the concept and the plan included', () => {
    const w = mountStages({})
    for (const label of ['Concept', 'Plan', 'Implementation', 'Self-Review', 'Finalization'])
      expect(w.text()).toContain(label)
    expect(w.find('[data-testid="x-newest-all"]').exists()).toBe(false)
  })

  it('moves one stage or all to the newest model of the series they have', async () => {
    const w = mountStages({ implementation: 'claude-opus-4-8', self_review: 'claude-sonnet-5', finalization: latestModel('haiku') })
    expect(w.find('[data-testid="x-newest-finalization"]').exists()).toBe(false)
    await w.get('[data-testid="x-newest-implementation"]').trigger('click')
    expect(w.emitted('update:models')![0]![0]).toMatchObject({ implementation: latestModel('opus'), self_review: 'claude-sonnet-5' })

    const all = mountStages({ implementation: 'claude-opus-4-8', self_review: 'claude-sonnet-5' })
    await all.get('[data-testid="x-newest-all"]').trigger('click')
    expect(all.emitted('update:models')![0]![0]).toMatchObject({ implementation: latestModel('opus'), self_review: latestModel('sonnet'), backlog: '' })
  })
})
