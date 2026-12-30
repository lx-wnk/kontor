import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import IntakeRules from '../IntakeRules.vue'

const paired = ref<boolean | null>(true)
const sendDecision = vi.fn(async (..._args: unknown[]) => new Response('{}'))
vi.mock('@/composables/usePairing', () => ({
  usePairing: () => ({ paired, pairCommand: 'kontor open', address: '', obstacle: null }),
  sendDecision: (...args: unknown[]) => sendDecision(...args),
}))
vi.mock('@/composables/useProjects', () => ({
  useProjects: () => ({ projects: { value: [{ id: 'p1', name: 'Website' }, { id: 'p2', name: 'Shop' }] } }),
}))

const SOURCES = [
  { kind: 'mail', id: 'm1', name: 'work', allowedProjects: [] },
  { kind: 'jira', id: 'j1', name: 'ACME', allowedProjects: ['p2'] },
]
const RULE = { id: 'r1', enabled: true, kind: 'mail', sourceId: 'm1', projectId: 'p1', account: '', folder: 'INBOX', from: '@acme.example', subject: '', everyone: false, jiraProject: '', checkedAt: '2026-12-30T08:00:00Z', error: '', waiting: false }

async function panel(rules: unknown[], sources = SOURCES) {
  const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
    init?.method === 'DELETE' ? new Response(null, { status: 204 }) : new Response(JSON.stringify({ rules, sources })))
  vi.stubGlobal('fetch', fetchMock)
  const w = mount(IntakeRules)
  await flushPromises()
  return { w, fetchMock }
}

afterEach(() => {
  vi.unstubAllGlobals()
  sendDecision.mockClear()
  paired.value = true
})

describe('intakeRules', () => {
  it('adds a Jira rule and offers only the projects its connection allows', async () => {
    const { w } = await panel([])
    await w.get('[data-testid="intake-add"]').trigger('click')
    const [source, project] = w.findAllComponents({ name: 'AppSelect' })
    source.vm.$emit('update:modelValue', 'j1')
    await w.vm.$nextTick()
    expect(project.props('options')).toEqual([{ value: 'p2', label: 'Shop' }])
    expect(w.get('[data-testid="intake-save"]').attributes('disabled')).toBeDefined()
    project.vm.$emit('update:modelValue', 'p2')
    await w.get('#intake-jira-project').setValue('ABC')
    await w.get('[data-testid="intake-form"]').trigger('submit')
    await flushPromises()
    expect(sendDecision.mock.calls).toEqual([['POST', '/api/intake/rules', { enabled: true, kind: 'jira', sourceId: 'j1', projectId: 'p2', account: '', folder: '', from: '', subject: '', everyone: false, jiraProject: 'ABC' }]])
    expect(w.find('[data-testid="intake-form"]').exists()).toBe(false)
  })

  it('pauses a rule without sending what the server computed', async () => {
    const { w } = await panel([RULE])
    expect(w.get('[data-testid="intake-rule"]').text()).toContain('work → Website')
    await w.get('[data-testid="intake-toggle"]').trigger('click')
    await flushPromises()
    const { id, checkedAt, error, waiting, ...input } = RULE
    expect(sendDecision.mock.calls).toEqual([['PATCH', '/api/intake/rules/r1', { ...input, enabled: false }]])
  })

  it('shows why a check failed', async () => {
    const { w } = await panel([{ ...RULE, error: 'The mailbox is gone.' }])
    expect(w.get('.k-field__error').text()).toBe('The mailbox is gone.')
  })

  it('lets an unpaired browser only remove a rule', async () => {
    paired.value = false
    const { w, fetchMock } = await panel([RULE])
    expect(w.find('[data-testid="pairing-hint"]').exists()).toBe(true)
    for (const id of ['intake-add', 'intake-edit', 'intake-toggle'])
      expect(w.get(`[data-testid="${id}"]`).attributes('disabled')).toBeDefined()
    await w.get('[data-testid="intake-remove"]').trigger('click')
    await w.get('[data-testid="intake-remove-confirm"]').trigger('click')
    await flushPromises()
    expect(fetchMock.mock.calls.some(([url, init]) => init?.method === 'DELETE' && url === '/api/intake/rules/r1')).toBe(true)
  })

  it('says what is missing without a mailbox or connection', async () => {
    const { w } = await panel([], [])
    expect(w.find('[data-testid="intake-no-source"]').exists()).toBe(true)
    expect(w.find('[data-testid="intake-add"]').exists()).toBe(false)
  })
})
