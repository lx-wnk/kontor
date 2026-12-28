import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { useUpdate } from '@/features/settings'
import UpdateBadge from './UpdateBadge.vue'

const latest = { version: '0.4.0', prerelease: false, notes: '', url: '', publishedAt: '' }

describe('updateBadge', () => {
  afterEach(() => {
    useUpdate().status.value = null
  })

  it('labels a release candidate, and only a release candidate', async () => {
    const { status } = useUpdate()
    status.value = { current: '0.3.0', enabled: true, available: true, skipped: false, method: 'self', latest }
    const w = mount(UpdateBadge)
    expect(w.get('[data-testid="update-badge"]').text()).toBe('Kontor 0.4.0 available')
    status.value = { ...status.value, latest: { ...latest, version: '0.4.0-rc.1', prerelease: true } }
    await w.vm.$nextTick()
    expect(w.get('[data-testid="update-badge-rc"]').text()).toBe('Release candidate')
  })

  it('opens the update dialog and hides for a skipped version', async () => {
    const { status, dialogOpen } = useUpdate()
    status.value = { current: '0.3.0', enabled: true, available: true, skipped: false, method: 'self', latest }
    const w = mount(UpdateBadge)
    await w.get('[data-testid="update-badge"]').trigger('click')
    expect(dialogOpen.value).toBe(true)
    dialogOpen.value = false
    status.value = { ...status.value, skipped: true }
    await w.vm.$nextTick()
    expect(w.find('[data-testid="update-badge"]').exists()).toBe(false)
  })
})
