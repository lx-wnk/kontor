import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import { useGrants } from '../useGrants'

afterEach(() => vi.unstubAllGlobals())

function panel() {
  let api!: ReturnType<typeof useGrants>
  mount({ template: '<i />', setup() {
    api = useGrants()
  } })
  return api
}

it('loads the grants of the other panels again after a change, with their own filter', async () => {
  const urls: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    urls.push(`${init?.method ?? 'GET'} ${url}`)
    return { ok: true, status: 200, json: async () => init?.method === 'POST' ? { id: 'g1' } : [] }
  }))
  const list = panel()
  const obsidian = panel()
  await list.fetchGrants('memory.read')
  await flushPromises()
  urls.length = 0
  await obsidian.createGrant({} as never)
  await flushPromises()
  expect(urls).toEqual(['POST /api/grants', 'GET /api/grants?capability=memory.read'])
})
