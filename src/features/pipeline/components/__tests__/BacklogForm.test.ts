import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

let BacklogForm: any
let toastMod: typeof import('@/composables/useToast')

beforeEach(async () => {
  vi.resetModules()
  toastMod = await import('@/composables/useToast')
  vi.spyOn(toastMod.toast, 'error')
  globalThis.fetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ([]) })
  BacklogForm = (await import('@/features/pipeline/components/BacklogForm.vue')).default
})

describe('backlogForm', () => {
  it('calls toast.error for validation failure and renders no inline danger text', async () => {
    const w = mount(BacklogForm, { shallow: true })
    await (w.vm as any).buildTask()
    await nextTick()
    expect(toastMod.toast.error).toHaveBeenCalledWith(expect.stringContaining('required'))
    expect(w.find('.text-danger-text').exists()).toBe(false)
  })

  it('gives the new task its applications, and keeps the task when that fails', async () => {
    const calls: Array<[string, unknown]> = []
    globalThis.fetch = vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST')
        calls.push([url, JSON.parse(String(init.body))])
      if (url === '/api/tasks/t1/applications')
        return { ok: false, status: 401, json: async () => ({ error: 'not paired' }) }
      return { ok: true, status: 200, json: async () => init?.method === 'POST' ? { id: 't1' } : [] }
    }) as any
    const w = mount(BacklogForm, { shallow: true })
    Object.assign(w.vm as any, { title: 'Sort mail', slug: 'sort-mail', cwd: '/repo', projectChoice: 'p1', selectedApplications: ['res-mail'] })
    await (w.vm as any).onCreateAndRefine()
    expect(calls[0][1]).not.toHaveProperty('applications')
    expect(calls[1]).toEqual(['/api/tasks/t1/applications', { applications: ['res-mail'] }])
    expect(toastMod.toast.error).toHaveBeenCalledWith(expect.stringContaining('created without its applications: not paired'))
    expect(w.emitted('createdAndRefine')).toEqual([[{ id: 't1' }]])
  })
})
