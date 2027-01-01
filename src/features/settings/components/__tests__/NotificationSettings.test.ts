import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import NotificationSettings from '@/features/settings/components/NotificationSettings.vue'
import { axe } from '@/utils/testA11y'

const push = {
  supported: ref(true),
  state: ref('not-subscribed'),
  error: ref<string | null>(null),
  refresh: vi.fn(),
  enable: vi.fn(),
  disable: vi.fn(),
}
vi.mock('@/features/settings/composables/usePushSubscription', () => ({ usePushSubscription: () => push }))

let settings: Record<string, string>
let channels: unknown[]
let testResult: unknown
let calls: Array<[string, unknown]>

beforeEach(() => {
  settings = {
    'notify.needsYou': 'true',
    'notify.taskFailed': 'false',
    'notify.taskFinished': 'false',
    'notify.desktop': 'false',
    'notify.webhook': 'false',
    'notify.webhookUrl': 'https://hooks.example.com/x',
    'notify.webhookSecret': '********',
  }
  channels = [{ channel: 'desktop' }, { channel: 'browser' }, { channel: 'webhook' }]
  testResult = { at: '2026-01-01T10:00:00Z', ok: true }
  calls = []
  push.supported.value = true
  push.state.value = 'not-subscribed'
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(init.body as string) : undefined
    const reply = (value: unknown) => new Response(JSON.stringify(value))
    if (init?.method)
      calls.push([url, body])
    if (url === '/api/settings')
      return reply(Object.entries(settings).map(([key, value]) => ({ key, value })))
    if (url === '/api/notifications')
      return reply(channels)
    if (url === '/api/notifications/test')
      return reply(testResult)
    return reply({ key: url.split('/').pop(), value: body.value, applied: 'live' })
  }))
})

afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

async function open() {
  const wrapper = mount(NotificationSettings)
  await flushPromises()
  const get = (id: string) => wrapper.get(`[data-testid="${id}"]`)
  return { wrapper, get }
}

describe('notificationSettings', () => {
  it('shows the stored switches and saves a change at once', async () => {
    const { get } = await open()
    expect(get('notify.needsYou').attributes('aria-checked')).toBe('true')
    expect(get('notify.taskFailed').attributes('aria-checked')).toBe('false')

    await get('notify.taskFailed').trigger('click')
    await get('notify-desktop').trigger('click')
    await flushPromises()

    expect(calls).toEqual([
      ['/api/settings/notify.taskFailed', { value: 'true' }],
      ['/api/settings/notify.desktop', { value: 'true' }],
    ])
    expect(get('notify.taskFailed').attributes('aria-checked')).toBe('true')
  })

  it('offers no e-mail and no iteration warning', async () => {
    const { wrapper } = await open()
    expect(wrapper.text()).not.toMatch(/e-?mail|iteration/i)
  })

  it('says why this computer cannot show a notification', async () => {
    channels = [{ channel: 'desktop', unavailable: 'notify-send is not installed on the computer Kontor runs on.' }]
    const { get } = await open()
    expect(get('notify-place-desktop').text()).toContain('Not available: notify-send is not installed')
    expect(get('notify-desktop').attributes('disabled')).toBeDefined()
    expect(get('notify-test-desktop').attributes('disabled')).toBeDefined()
  })

  it('switches push for this browser on and off', async () => {
    const { get } = await open()
    await get('notify-browser').trigger('click')
    expect(push.enable).toHaveBeenCalledOnce()
    await flushPromises()

    push.state.value = 'subscribed'
    await flushPromises()
    expect(get('notify-browser').attributes('aria-checked')).toBe('true')
    await get('notify-browser').trigger('click')
    expect(push.disable).toHaveBeenCalledOnce()
  })

  it('offers no push where the window cannot receive one', async () => {
    push.supported.value = false
    const { get } = await open()
    expect(get('notify-browser').attributes('disabled')).toBeDefined()
    expect(get('notify-place-browser').text()).toContain('Not available')
  })

  it('needs a URL before the webhook can be switched on', async () => {
    settings['notify.webhookUrl'] = ''
    const { wrapper, get } = await open()
    expect(get('notify-webhook').attributes('disabled')).toBeDefined()

    await wrapper.get('#notify-webhook-url').setValue('https://hooks.example.com/new')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(calls).toEqual([
      ['/api/settings/notify.webhookUrl', { value: 'https://hooks.example.com/new' }],
      ['/api/settings/notify.webhookSecret', { value: '********' }],
    ])
    expect(get('notify-webhook').attributes('disabled')).toBeUndefined()
  })

  it('shows the last result, and what a test reports', async () => {
    channels = [{ channel: 'webhook', last: { at: '2026-01-01T09:00:00Z', ok: true } }]
    testResult = { at: '2026-01-01T10:00:00Z', ok: false, error: 'the webhook answered HTTP 404' }
    const { get } = await open()
    expect(get('notify-place-webhook').get('[role="status"]').text()).toMatch(/^Last sent/)

    channels = [{ channel: 'webhook', last: testResult }]
    await get('notify-test-webhook').trigger('click')
    await flushPromises()

    expect(calls).toEqual([['/api/notifications/test', { channel: 'webhook' }]])
    expect(get('notify-place-webhook').get('[role="status"]').text()).toContain('the webhook answered HTTP 404')
  })

  it('links to System Settings after a refusal, until the permission is there', async () => {
    const refusal = 'macOS does not let Kontor show notifications.'
    testResult = { at: '2026-01-01T10:00:00Z', ok: false, error: refusal }
    const { wrapper, get } = await open()
    expect(wrapper.find('[data-testid="notify-open-settings"]').exists()).toBe(false)

    channels = [{ channel: 'desktop', unavailable: refusal, settingsUrl: 'x-apple.systempreferences:x?id=y', last: testResult }]
    await get('notify-test-desktop').trigger('click')
    await flushPromises()
    expect(get('notify-open-settings').attributes('href')).toBe('x-apple.systempreferences:x?id=y')
    expect(get('notify-test-desktop').attributes('disabled')).toBeUndefined()
    expect(get('notify-place-desktop').text().split(refusal)).toHaveLength(2)

    channels = [{ channel: 'desktop' }]
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(wrapper.find('[data-testid="notify-open-settings"]').exists()).toBe(false)
    expect(get('notify-place-desktop').text()).not.toContain(refusal)
  })

  it('has no accessibility violations', async () => {
    const { wrapper } = await open()
    expect(await axe(`<main>${wrapper.html()}</main>`)).toHaveNoViolations()
  })
})
