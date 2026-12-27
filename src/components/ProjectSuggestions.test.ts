import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { projectForFolder } from '@/composables/projectSuggestions'
import { toast } from '@/composables/useToast'
import { axe } from '@/utils/testA11y'
import ProjectSuggestions from './ProjectSuggestions.vue'

const SHOP = { path: '/home/u/code/shop', name: 'shop', sessions: 12, lastUsed: new Date().toISOString() }
const NOTES = { path: '/home/u/notes', name: 'notes', sessions: 1, lastUsed: new Date().toISOString() }

let left = [SHOP, NOTES]
let failFolder = ''
let calls: string[] = []

function reply(body: unknown, status = 200): Response {
  return { ok: status < 400, status, json: () => Promise.resolve(body) } as Response
}

beforeEach(() => {
  left = [SHOP, NOTES]
  failFolder = ''
  calls = []
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(init.body as string) : undefined
    if (init?.method)
      calls.push([init.method, url, body?.slug ?? body?.path].filter(Boolean).join(' '))
    if (url === '/api/projects/suggestions')
      return Promise.resolve(reply(left))
    if (url === '/api/config')
      return Promise.resolve(reply({ homedir: '/home/u' }))
    if (init?.method === 'POST' && url === '/api/projects')
      return Promise.resolve(reply({ id: body.slug, ...body }, 201))
    if (init?.method === 'POST') {
      if (body.path === failFolder)
        return Promise.resolve(reply({ error: 'disk full' }, 500))
      left = left.filter(s => s.path !== body.path)
      return Promise.resolve(reply({ id: 'f', ...body }, 201))
    }
    return Promise.resolve(reply([]))
  }))
})

describe('projectSuggestions', () => {
  it('adds the ticked folders as projects and drops them from the list', async () => {
    const w = mount(ProjectSuggestions)
    await flushPromises()
    expect(w.text()).toContain('2 folders from your Claude sessions')
    expect(w.text()).toContain('~/code/shop')
    expect(w.text()).toContain('12 sessions')
    // "region" asks for landmarks, which a component on its own has none of.
    expect(await axe(w.element as HTMLElement, { rules: { region: { enabled: false } } })).toHaveNoViolations()
    expect(w.get('button').attributes('disabled')).toBeDefined()

    await w.findAll('input')[0].setValue(true)
    expect(w.get('button').text()).toBe('Add 1 project')
    await w.get('form').trigger('submit')
    await flushPromises()

    expect(calls).toEqual(['POST /api/projects shop', 'POST /api/projects/shop/folders /home/u/code/shop'])
    expect(w.text()).toContain('1 folder from')
    expect(w.text()).not.toContain('shop')
  })

  it('leaves no project without a folder behind, says so and adds the rest', async () => {
    failFolder = SHOP.path
    const said = vi.spyOn(toast, 'error')
    const w = mount(ProjectSuggestions)
    await flushPromises()
    for (const box of w.findAll('input'))
      await box.setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()

    expect(calls).toContain('DELETE /api/projects/shop')
    expect(calls).toContain('POST /api/projects/notes/folders /home/u/notes')
    expect(said).toHaveBeenCalledWith('shop was not added: disk full')
    expect((w.get('input').element as HTMLInputElement).checked).toBe(true)
    expect(w.text()).toContain('shop')
  })

  it('shows the slot when there is nothing to add', async () => {
    left = []
    const w = mount(ProjectSuggestions, { slots: { default: 'nothing found' } })
    await flushPromises()
    expect(w.text()).toBe('nothing found')
  })
})

describe('projectForFolder', () => {
  it.each([
    [[], { name: 'api', slug: 'api' }],
    [[{ name: 'api', slug: 'api' }], { name: 'api (work)', slug: 'api-work' }],
    [[{ name: 'Backend', slug: 'api' }], { name: 'api', slug: 'api-2' }],
  ])('tells a folder apart from %j', (existing, want) => {
    expect(projectForFolder({ name: 'api', path: '/home/u/work/api' }, existing)).toEqual(want)
  })

  it('finds a slug for a name without latin letters', () => {
    expect(projectForFolder({ name: '日本', path: '/home/u/日本' }, []).slug).toBe('project')
  })
})
