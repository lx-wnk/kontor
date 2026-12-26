import type { HeldQuestion } from '../sdk.generated'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import HeldQuestionCard from './HeldQuestionCard.vue'

const held: HeldQuestion = {
  id: 'q1',
  source: 'acp',
  requestedAt: '2026-12-16T10:00:00Z',
  questions: [
    { header: 'DB', question: 'Which database?', multiSelect: false, options: [{ index: 1, label: 'SQLite' }, { index: 2, label: 'Postgres' }] },
    { question: 'Which caches?', multiSelect: true, options: [{ index: 1, label: 'Redis' }, { index: 2, label: 'None' }] },
  ],
}

describe('heldQuestionCard', () => {
  it('sends one answer per question, labels and free text included', async () => {
    const w = mount(HeldQuestionCard, { props: { question: held } })
    expect(w.find('[data-testid="held-send"]').attributes('disabled')).toBeDefined()

    await w.find('[data-testid="held-option-0-2"]').trigger('change')
    await w.find('[data-testid="held-option-1-1"]').trigger('change')
    await w.find('[data-testid="held-option-1-2"]').trigger('change')
    await w.find('[data-testid="held-custom-1"]').setValue('  maybe Valkey ')
    await w.find('[data-testid="held-send"]').trigger('click')

    expect(w.emitted('answer')?.[0]).toEqual([{
      action: 'answer',
      answers: [
        { picks: ['Postgres'], custom: '' },
        { picks: ['Redis', 'None'], custom: 'maybe Valkey' },
      ],
    }])
  })

  it('keeps a single-select question to one pick', async () => {
    const w = mount(HeldQuestionCard, { props: { question: held } })
    await w.find('[data-testid="held-option-0-1"]').trigger('change')
    await w.find('[data-testid="held-option-0-2"]').trigger('change')
    await w.find('[data-testid="held-send"]').trigger('click')
    expect((w.emitted('answer')?.[0]?.[0] as { answers: { picks: string[] }[] }).answers[0].picks).toEqual(['Postgres'])
  })

  it('skips with no answers, and tells hook sessions about the terminal', async () => {
    const w = mount(HeldQuestionCard, { props: { question: { ...held, source: 'hook' } } })
    expect(w.text()).toContain('answer it in the session\'s terminal')
    await w.find('[data-testid="held-skip"]').trigger('click')
    expect(w.emitted('answer')?.[0]).toEqual([{ action: 'skip' }])
  })
})
