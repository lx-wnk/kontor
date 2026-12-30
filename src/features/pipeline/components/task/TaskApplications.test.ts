import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import TaskApplications from '@/features/pipeline/components/task/TaskApplications.vue'
import { TaskRefKey } from '@/features/pipeline/composables/taskModalContext'

const paired = ref<boolean | null>(true)
const postDecision = vi.fn()
vi.mock('@/composables/usePairing', () => ({
  usePairing: () => ({ paired, pairCommand: 'kontor open', address: '', obstacle: null }),
  postDecision: (...args: unknown[]) => postDecision(...args),
}))
const toastError = vi.fn()
vi.mock('@/composables/useToast', () => ({ toast: { error: (m: string) => toastError(m) } }))

const app = (resourceId: string, serverName: string) => ({ resourceId, serverName, attachAll: false, allowedSpawners: [], allowedProjects: [], requiredEnv: [], secrets: [], tools: [] })

beforeEach(() => {
  paired.value = true
  postDecision.mockReset()
  toastError.mockReset()
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({
    ok: true,
    status: 200,
    json: async () => url === '/api/applications' ? [app('res-mail', 'mail'), app('res-notes', 'notes')] : [],
  })))
})

async function mountFor(applications: string[]) {
  const task = ref<any>({ id: 't1', applications })
  const w = mount(TaskApplications, { global: { provide: { [TaskRefKey as symbol]: task } } })
  await flushPromises()
  const box = (id: string) => w.get<HTMLInputElement>(`[data-testid="application-${id}"]`)
  return { w, task, box }
}

describe('taskApplications', () => {
  it('sends the whole new list as a decision of the paired browser', async () => {
    const { task, box } = await mountFor(['res-notes'])
    expect([box('res-mail').element.checked, box('res-notes').element.checked]).toEqual([false, true])
    postDecision.mockImplementation(async () => {
      task.value = { id: 't1', applications: ['res-notes', 'res-mail'] }
      return { ok: true }
    })
    await box('res-mail').setValue(true)
    await flushPromises()
    expect(postDecision).toHaveBeenCalledWith('/api/tasks/t1/applications', { applications: ['res-notes', 'res-mail'] })
    expect(box('res-mail').element.checked).toBe(true)
    expect(box('res-mail').element.disabled).toBe(false)
  })

  it('goes back to what is stored when the server refuses', async () => {
    const { box } = await mountFor([])
    postDecision.mockResolvedValue({ ok: false, json: async () => ({ error: 'not paired' }) })
    await box('res-mail').setValue(true)
    await flushPromises()
    expect(toastError).toHaveBeenCalledWith('not paired')
    expect(box('res-mail').element.checked).toBe(false)
  })

  it('shows the list but offers no change in a browser that is not paired', async () => {
    paired.value = false
    const { w, box } = await mountFor(['res-mail'])
    expect([box('res-mail').element.checked, box('res-mail').element.disabled]).toEqual([true, true])
    expect(w.find('[data-testid="pairing-hint"]').exists()).toBe(true)
  })
})
