import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it } from 'vitest'
import { useKontorDock } from '@/composables/kontorDock'
import ZentraleComposer from '../ZentraleComposer.vue'

const dock = useKontorDock()

beforeEach(() => {
  dock.hide()
  dock.takeQueued()
})

describe('zentraleComposer', () => {
  it('hands what the user typed to the dock and opens it; the dock sends it', async () => {
    const w = mount(ZentraleComposer)
    const input = w.get<HTMLInputElement>('[data-testid="zentrale-composer-input"]')
    await input.setValue('  What needs me?  ')
    await input.trigger('keydown', { key: 'Enter' })
    expect(dock.takeQueued()).toEqual(['What needs me?'])
    expect(dock.open.value).toBe(true)
    expect(input.element.value).toBe('')
  })

  it('does nothing for a blank field', async () => {
    const w = mount(ZentraleComposer)
    await w.get('[data-testid="zentrale-composer-send"]').trigger('click')
    expect(dock.takeQueued()).toEqual([])
    expect(dock.open.value).toBe(false)
  })

  it('a suggestion chip queues its text', async () => {
    const w = mount(ZentraleComposer)
    await w.findAll('[data-testid="zentrale-composer-suggestion"]')[3]!.trigger('click')
    expect(dock.takeQueued()).toEqual(['Summarise today'])
    expect(dock.open.value).toBe(true)
  })
})
