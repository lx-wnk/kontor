import type { Ref } from 'vue'
import type { SettingView } from '@/features/settings/composables/useSettings'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import GitHubSettings from '@/features/settings/components/GitHubSettings.vue'
import { useSettings } from '@/features/settings/composables/useSettings'

vi.mock('@/features/settings/composables/useSettings', async () => {
  const actual = await vi.importActual<typeof import('@/features/settings/composables/useSettings')>('@/features/settings/composables/useSettings')
  return { ...actual, useSettings: vi.fn() }
})

const MASK = '********'

function fixture(tokenSource: string, token: string, repos: string, exclude = ''): SettingView[] {
  return [
    { key: 'github.tokenSource', type: 'enum', value: tokenSource, default: 'setting', apply: 'restart', category: 'github' },
    { key: 'github.token', type: 'string', value: token, default: '', apply: 'restart', category: 'github' },
    { key: 'github.repos', type: 'string', value: repos, default: '', apply: 'restart', category: 'github' },
    { key: 'github.exclude', type: 'string', value: exclude, default: '', apply: 'restart', category: 'github' },
    { key: 'github.baseURL', type: 'string', value: 'https://api.github.com', default: 'https://api.github.com', apply: 'restart', category: 'github' },
  ] as SettingView[]
}

const update = vi.fn().mockResolvedValue('restart')

function mountWith(items: SettingView[]) {
  vi.mocked(useSettings).mockReturnValue({
    items: ref(items) as Ref<SettingView[]>,
    loading: ref(false),
    refetch: vi.fn(),
    update,
  } as unknown as ReturnType<typeof useSettings>)
  return mount(GitHubSettings, { attachTo: document.body })
}

beforeEach(() => update.mockClear())
afterEach(() => {
  document.body.innerHTML = ''
})

describe('gitHubSettings token source', () => {
  // With the token coming from gh it is not a setting, so offering a field for
  // it would invite someone to fill in a value that is never read.
  it('hides the token field when the source is the GitHub CLI', async () => {
    const wrapper = mountWith(fixture('gh-cli', '', 'lx-wnk/Agent-Dashboard'))
    await flushPromises()

    expect(wrapper.find('[data-testid="github-token"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="github-token-source"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('shows the token field for the default, stored source', async () => {
    const wrapper = mountWith(fixture('setting', MASK, 'lx-wnk/Agent-Dashboard'))
    await flushPromises()

    expect(wrapper.find('[data-testid="github-token"]').exists()).toBe(true)
    wrapper.unmount()
  })

  // A token is all GitHub needs now, so neither source has a half to miss and
  // saving is never blocked.
  it('saves a lone token and a repository-free gh-cli setup', async () => {
    for (const items of [fixture('setting', 'ghp_x', ''), fixture('gh-cli', '', '')]) {
      const wrapper = mountWith(items)
      await flushPromises()

      expect(wrapper.find('[data-testid="github-pair-warning"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="github-save"]').attributes('disabled')).toBeUndefined()
      wrapper.unmount()
    }
  })
})

describe('gitHubSettings exclude list', () => {
  it('offers the exclude list, with the plain hint, and no repository list for a new install', async () => {
    const wrapper = mountWith(fixture('setting', MASK, ''))
    await flushPromises()

    expect(wrapper.get('label[for="github-exclude"]').text()).toBe('Exclude repositories')
    expect(wrapper.text()).toContain('Kontor tracks every repository you are involved in. Exclude owner/repo or owner/*.')
    expect(wrapper.find('[data-testid="github-repos"]').exists()).toBe(false)
    wrapper.unmount()
  })

  // github.repos used to be the only list; an install that set it keeps seeing
  // it, so the value it still acts on can be read and cleared.
  it('keeps showing an existing github.repos value', async () => {
    const wrapper = mountWith(fixture('setting', MASK, 'lx-wnk/kontor'))
    await flushPromises()

    const input = wrapper.get<HTMLInputElement>('[data-testid="github-repos"]')
    expect(input.element.value).toBe('lx-wnk/kontor')
    wrapper.unmount()
  })

  it('saves the exclude list under github.exclude', async () => {
    const wrapper = mountWith(fixture('setting', MASK, '', 'noisy/*'))
    await flushPromises()

    const input = wrapper.get<HTMLInputElement>('[data-testid="github-exclude"]')
    expect(input.element.value).toBe('noisy/*')
    await input.setValue('noisy/*, lx-wnk/archive')
    await wrapper.get('[data-testid="github-save"]').trigger('click')
    await flushPromises()

    expect(update).toHaveBeenCalledWith('github.exclude', 'noisy/*, lx-wnk/archive')
    wrapper.unmount()
  })
})
