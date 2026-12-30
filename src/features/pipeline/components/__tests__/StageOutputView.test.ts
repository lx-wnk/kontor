import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import StageOutputView from '@/features/pipeline/components/StageOutputView.vue'

const text = (stage: string, output: unknown) => mount(StageOutputView, { props: { stage, output } }).text()

describe('stageOutputView', () => {
  it('shows what a self-review finding says', () => {
    const shown = text('self_review', { passed: false, summary: 'One gap', findings: [{ severity: 'high', description: 'No test covers the empty name', file: 'main.go' }] })
    expect(shown).toContain('high')
    expect(shown).toContain('No test covers the empty name')
    expect(shown).toContain('main.go')
  })

  it.each(['plan_review', 'self_review', 'finalization'])('shows why %s failed instead of an empty result', (stage) => {
    expect(text(stage, { error: 'no output submitted' })).toContain('no output submitted')
  })
})
