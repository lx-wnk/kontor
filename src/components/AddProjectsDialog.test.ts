import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { projectForFolder } from '@/composables/projectSuggestions'
import { toast } from '@/composables/useToast'
import { axe } from '@/utils/testA11y'
import AddProjectsDialog from './AddProjectsDialog.vue'

const SHOP = { path: '/home/u/code/shop', name: 'shop', sessions: 12, lastUsed: new Date().toISOString() }
const NOTES = { path: '/home/u/notes', name: 'notes', sessions: 1, lastUsed: new Date().toISOString() }

let failFolder = ''
let chosen: string[] = []
let folderDialog = false
let calls: string[] = []

function reply(body: unknown, status = 200): Response {
  return { ok: status < 400, status, json: () => Promise.resolve(body) } as Response
}

beforeEach(() => {
  failFolder = ''
  chosen = []
  folderDialog = false
  calls = []
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(init.body as string) : undefined
    if (init?.method)
      calls.push([init.method, url, body?.slug ?? body?.path].filter(Boolean).join(' '))
    if (url === '/api/projects/suggestions')
      return Promise.resolve(reply([SHOP, NOTES]))
    if (url === '/api/config')
      return Promise.resolve(reply({ homedir: '/home/u', folderDialog }))
    if (url.startsWith('/api/projects/choose-folders'))
      return Promise.resolve(reply({ paths: chosen }))
    if (init?.method === 'POST' && url === '/api/projects')
      return Promise.resolve(reply({ id: body.slug, ...body }, 201))
    if (init?.method === 'POST') {
      return Promise.resolve(body.path === failFolder
        ? reply({ error: 'disk full' }, 500)
        : reply({ id: 'f', ...body }, 201))
    }
    return Promise.resolve(reply([]))
  }))
})

async function open() {
  const w = mount(AddProjectsDialog, { global: { stubs: { Teleport: true, transition: false } } })
  await flushPromises()
  return w
}

type Dialog = Awaited<ReturnType<typeof open>>
const boxes = (w: Dialog) => w.findAll('input[type="checkbox"]')
const next = (w: Dialog) => w.get('[data-testid="add-projects-next"]')
const add = (w: Dialog) => w.get('[data-testid="add-projects-add"]')

describe('add projects dialog', () => {
  it('adds one project per ticked folder, under the names given in the second step', async () => {
    const w = await open()
    expect(w.text()).toContain('~/code/shop')
    expect(w.text()).toContain('12 sessions')
    // "region" asks for landmarks, which a component on its own has none of.
    expect(await axe(w.element as HTMLElement, { rules: { region: { enabled: false } } })).toHaveNoViolations()
    expect(next(w).attributes('disabled')).toBeDefined()

    for (const box of boxes(w))
      await box.setValue(true)
    expect(w.text()).toContain('2 selected')
    await next(w).trigger('click')
    expect(add(w).text()).toBe('Add 2 projects')
    await w.get('input[aria-label="Name for ~/notes"]').setValue('My notes')
    await add(w).trigger('click')
    await flushPromises()

    expect(calls).toEqual([
      'POST /api/projects shop',
      'POST /api/projects/shop/folders /home/u/code/shop',
      'POST /api/projects my-notes',
      'POST /api/projects/my-notes/folders /home/u/notes',
    ])
    expect(w.emitted('added')).toEqual([[2]])
    expect(w.emitted('close')).toHaveLength(1)
  })

  it('keeps a typed name when the user goes back a step', async () => {
    const w = await open()
    await boxes(w)[0].setValue(true)
    await next(w).trigger('click')
    await w.get('input[aria-label="Name for ~/code/shop"]').setValue('The shop')
    await w.findAll('button').find(b => b.text() === 'Back')!.trigger('click')
    await next(w).trigger('click')
    expect((w.get('input[aria-label="Name for ~/code/shop"]').element as HTMLInputElement).value).toBe('The shop')
  })

  it('puts all folders into one project on request', async () => {
    const w = await open()
    for (const box of boxes(w))
      await box.setValue(true)
    await next(w).trigger('click')
    await w.get('[data-testid="add-projects-together"]').trigger('click')
    expect(add(w).text()).toBe('Add project')
    await add(w).trigger('click')
    await flushPromises()
    expect(calls).toEqual([
      'POST /api/projects shop',
      'POST /api/projects/shop/folders /home/u/code/shop',
      'POST /api/projects/shop/folders /home/u/notes',
    ])
  })

  it('suggests the shared name of the folders picked now, and keeps a typed one', async () => {
    const w = await open()
    const pick = async (first: boolean, second: boolean) => {
      await boxes(w)[0].setValue(first)
      await boxes(w)[1].setValue(second)
      await next(w).trigger('click')
    }
    const back = () => w.findAll('button').find(b => b.text() === 'Back')!.trigger('click')
    const shared = () => (w.get('label input.k-input').element as HTMLInputElement).value
    await pick(true, true)
    await w.get('[data-testid="add-projects-together"]').trigger('click')
    expect(shared()).toBe('shop')
    await back()
    await pick(false, true)
    expect(shared()).toBe('notes')
    await w.get('label input.k-input').setValue('Everything')
    await back()
    await pick(true, true)
    expect(shared()).toBe('Everything')
  })

  it('leaves no project without a folder behind, says so, adds the rest and stays open', async () => {
    failFolder = SHOP.path
    const said = vi.spyOn(toast, 'error')
    const w = await open()
    for (const box of boxes(w))
      await box.setValue(true)
    await next(w).trigger('click')
    await add(w).trigger('click')
    await flushPromises()

    expect(calls).toContain('DELETE /api/projects/shop')
    expect(calls).toContain('POST /api/projects/notes/folders /home/u/notes')
    expect(said).toHaveBeenCalledWith('shop was not added: disk full')
    expect(w.emitted('close')).toBeUndefined()
    expect(w.text()).toContain('~/code/shop')
    expect(w.text()).not.toContain('~/notes')
  })

  it('takes a typed path where Kontor has no folder dialog, and refuses a relative one', async () => {
    const w = await open()
    expect(w.find('[data-testid="choose-folders"]').exists()).toBe(false)
    await w.get('[data-testid="folder-path"]').setValue('code/api')
    await w.get('[data-testid="folder-path-add"]').trigger('click')
    expect(w.get('[role="alert"]').text()).toContain('starts with /')
    await w.get('[data-testid="folder-path"]').setValue('/home/u/code/api/')
    await w.get('[data-testid="folder-path-add"]').trigger('click')
    expect(w.text()).toContain('~/code/api')
    expect(w.text()).toContain('1 selected')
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
