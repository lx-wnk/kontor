import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent, effectScope, h } from 'vue'
import { onPrimary, requestPrimary } from './primaryAction'

describe('primaryAction', () => {
  it('reports that nothing handled a request no view listens for', () => {
    expect(requestPrimary('github')).toBe(false)
  })

  it('runs the listeners of the requested view only', () => {
    const scope = effectScope()
    const knowhow = vi.fn()
    const schedules = vi.fn()
    scope.run(() => {
      onPrimary('knowhow', knowhow)
      onPrimary('schedules', schedules)
    })
    expect(requestPrimary('knowhow')).toBe(true)
    expect(knowhow).toHaveBeenCalledTimes(1)
    expect(schedules).not.toHaveBeenCalled()
    scope.stop()
  })

  it('drops a component\'s listener when it unmounts', () => {
    const fn = vi.fn()
    const View = defineComponent({
      setup() {
        onPrimary('schedules', fn)
        return () => h('div')
      },
    })
    const w = mount(View)
    requestPrimary('schedules')
    w.unmount()
    expect(requestPrimary('schedules')).toBe(false)
    expect(fn).toHaveBeenCalledTimes(1)
  })

  it('returns a stop function for use outside a component', () => {
    const fn = vi.fn()
    const stop = onPrimary('knowhow', fn)
    stop()
    expect(requestPrimary('knowhow')).toBe(false)
    expect(fn).not.toHaveBeenCalled()
  })
})
