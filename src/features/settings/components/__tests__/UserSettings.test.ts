import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useUser } from '@/composables/useUser'
import UserSettings from '../UserSettings.vue'

const alex = { id: '1', login: 'alex', displayName: 'Alex', isAdmin: true }
const kim = { id: '2', login: 'kim', displayName: '', isAdmin: false }

async function panel(isAdmin: boolean, answer: () => Response = () => new Response('{}')) {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/me')
      return new Response(JSON.stringify({ user: { id: '1', login: 'alex' }, isAdmin, authEnabled: true }))
    return init?.method ? answer() : new Response(JSON.stringify([alex, kim]))
  })
  vi.stubGlobal('fetch', fetchMock)
  await useUser().loadUser()
  const w = mount(UserSettings)
  await flushPromises()
  return { w, fetchMock }
}

afterEach(() => vi.unstubAllGlobals())

describe('userSettings', () => {
  it('gives another user the admin role', async () => {
    const { w, fetchMock } = await panel(true, () => new Response(JSON.stringify({ ...kim, isAdmin: true })))
    await w.get('[data-testid="user-admin-kim"]').trigger('click')
    await flushPromises()
    expect(fetchMock).toHaveBeenLastCalledWith('/api/users/2', expect.objectContaining({ method: 'PATCH', body: '{"isAdmin":true}' }))
    expect(w.get('[data-testid="user-admin-kim"]').attributes('aria-checked')).toBe('true')
  })

  it('says why the last admin stays one', async () => {
    const { w } = await panel(true, () => new Response(JSON.stringify({ error: 'this is the only admin' }), { status: 409 }))
    await w.get('[data-testid="user-admin-alex"]').trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('this is the only admin')
    expect(w.get('[data-testid="user-admin-alex"]').attributes('aria-checked')).toBe('true')
  })

  it('asks the server for nothing without the role', async () => {
    const { w, fetchMock } = await panel(false)
    expect(fetchMock).not.toHaveBeenCalledWith('/api/users')
    expect(w.findAll('[role="switch"]')).toHaveLength(0)
    expect(w.text()).toContain('Only an admin sees')
  })
})
