import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import ChooseFolders from './ChooseFolders.vue'

let answer: { status: number, body: unknown }
const asked = vi.fn()

beforeEach(() => {
  asked.mockClear()
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/config')
      return { ok: true, status: 200, json: async () => ({ homedir: '/home/u', folderDialog: true }) }
    asked(url)
    return { ok: answer.status < 400, status: answer.status, json: async () => answer.body }
  }))
})

async function choose(props: { single?: boolean } = {}) {
  const w = mount(ChooseFolders, { props })
  await flushPromises()
  await w.get('[data-testid="choose-folders"]').trigger('click')
  await flushPromises()
  return w
}

it('hands on the folders of the system dialog', async () => {
  answer = { status: 200, body: { paths: ['/a', '/b'] } }
  const w = await choose()
  expect(asked).toHaveBeenCalledWith('/api/projects/choose-folders?multiple=1')
  expect(w.emitted('chosen')).toEqual([[['/a', '/b']]])
})

it('does nothing after a cancel', async () => {
  answer = { status: 200, body: { paths: [] } }
  const w = await choose({ single: true })
  expect(asked).toHaveBeenCalledWith('/api/projects/choose-folders')
  expect(w.emitted('chosen')).toBeUndefined()
  expect(w.find('[role="alert"]').exists()).toBe(false)
})

it('says what failed', async () => {
  answer = { status: 501, body: { error: 'no folder dialog here' } }
  const w = await choose()
  expect(w.get('[role="alert"]').text()).toBe('no folder dialog here')
})

it('takes a typed path along when the user leaves the field for the next step', async () => {
  const w = mount(ChooseFolders)
  await w.get('[data-testid="folder-path"]').setValue('/home/u/api/')
  await w.get('[data-testid="folder-path"]').trigger('change')
  await w.get('[data-testid="folder-path"]').trigger('change')
  expect(w.emitted('chosen')).toEqual([[['/home/u/api']]])
})
