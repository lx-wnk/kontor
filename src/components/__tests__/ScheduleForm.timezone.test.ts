import type { ScheduleView } from '@/composables/useSchedules'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ScheduleForm from '@/components/ScheduleForm.vue'

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const options = Intl.DateTimeFormat().resolvedOptions()
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue({ ...options, timeZone: 'Europe/Berlin' })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({
    ok: true,
    status: 200,
    json: async () => url === '/api/schedules/preview'
      ? { cronExpr: '0 9 * * *', human: 'every day at 9am', timezone: 'Europe/Berlin', nextRuns: ['2026-01-02T09:00:00+01:00'] }
      : [],
  })))
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function timezoneField(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('input').find(i => i.attributes('placeholder') === 'UTC')!.element as HTMLInputElement
}

describe('scheduleForm — timezone', () => {
  it('starts a new schedule in the browser\'s zone and names it in the preview', async () => {
    const wrapper = mount(ScheduleForm)
    expect(timezoneField(wrapper).value).toBe('Europe/Berlin')

    await wrapper.find('input[placeholder*="every weekday"]').setValue('every day at 9am')
    await vi.advanceTimersByTimeAsync(400)
    await flushPromises()

    expect(wrapper.text()).toContain('Next 5 runs, shown in Europe/Berlin:')
    wrapper.unmount()
  })

  it('keeps the zone of an existing schedule', () => {
    const wrapper = mount(ScheduleForm, { props: { schedule: { timezone: 'Asia/Tokyo' } as ScheduleView } })
    expect(timezoneField(wrapper).value).toBe('Asia/Tokyo')
    wrapper.unmount()
  })
})
