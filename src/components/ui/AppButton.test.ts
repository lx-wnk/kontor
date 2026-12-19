import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import AppButton from './AppButton.vue'

describe('appButton', () => {
  it('renders slot content', () => {
    const wrapper = mount(AppButton, { slots: { default: 'Click me' } })
    expect(wrapper.text()).toBe('Click me')
  })

  it('renders a button element', () => {
    const wrapper = mount(AppButton)
    expect(wrapper.element.tagName).toBe('BUTTON')
  })

  it.each([
    ['primary', 'k-btn--primary'],
    ['secondary', 'k-btn--secondary'],
    ['ghost', 'k-btn--ghost'],
    ['danger', 'k-btn--danger'],
  ] as const)('%s variant uses %s', (variant, cls) => {
    const wrapper = mount(AppButton, { props: { variant } })
    expect(wrapper.classes()).toContain('k-btn')
    expect(wrapper.classes()).toContain(cls)
  })

  it('success variant uses bg-success with its contrast text', () => {
    const wrapper = mount(AppButton, { props: { variant: 'success' } })
    expect(wrapper.classes()).toContain('bg-success')
    expect(wrapper.classes()).toContain('text-on-success')
  })

  it('info variant uses bg-info with its contrast text', () => {
    const wrapper = mount(AppButton, { props: { variant: 'info' } })
    expect(wrapper.classes()).toContain('bg-info')
    expect(wrapper.classes()).toContain('text-accent-contrast')
  })

  it('outline variant is transparent with a strong border', () => {
    const wrapper = mount(AppButton, { props: { variant: 'outline' } })
    expect(wrapper.classes()).toContain('bg-transparent')
    expect(wrapper.classes()).toContain('border-[var(--line-strong)]')
  })

  it('applies the sm size only when asked', () => {
    expect(mount(AppButton, { props: { size: 'sm' } }).classes()).toContain('k-btn--sm')
    expect(mount(AppButton).classes()).not.toContain('k-btn--sm')
  })

  it('is disabled when disabled prop is true', async () => {
    const wrapper = mount(AppButton, { props: { disabled: true } })
    expect((wrapper.element as HTMLButtonElement).disabled).toBe(true)
  })

  it('defaults variant to secondary', () => {
    const wrapper = mount(AppButton)
    expect(wrapper.classes()).toContain('k-btn--secondary')
  })
})
