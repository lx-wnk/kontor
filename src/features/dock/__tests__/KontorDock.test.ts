import type { NextThing } from '@/features/mission'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, nextTick, ref } from 'vue'
import { useKontorDock } from '@/composables/kontorDock'
import { NEEDS_YOU, OPEN_TASK, PENDING_PERMISSIONS } from '@/composables/openTask'

const send = vi.fn<(text: string) => Promise<boolean>>()
const session = {
  pid: ref<number | null>(null),
  status: ref<'idle' | 'starting' | 'running' | 'error'>('idle'),
  error: ref(''),
  sentText: ref(''),
  refresh: vi.fn(async () => {}),
  send,
}
const agent = ref<{ pid: number, sessionId: string, pipelineTaskId?: string } | null>(null)

vi.mock('@/features/mission/composables/useKontorSession', () => ({
  KONTOR_STATE_LABELS: { idle: 'No session', starting: 'Starting…', running: 'Running', error: 'Failed' },
  useKontorSession: () => session,
  useKontorAgent: () => computed(() => agent.value),
}))
vi.mock('@/features/agents', () => ({ AgentChatStream: { props: ['agent', 'localMessages', 'trackedMessages'], template: '<div data-testid="stub-stream"><p v-for="(m, i) in localMessages">{{ trackedMessages[i].state }}: {{ m.content }}</p></div>' } }))
vi.mock('@/features/mission/components/NextThing.vue', () => ({ default: { props: ['next', 'variant'], template: '<div data-testid="stub-confirm" :data-key="next.key" />' } }))
vi.mock('@/features/workspace', () => ({ useWorkspace: () => ({ layout: ref({ pages: [] }) }) }))

const { default: KontorDock } = await import('../KontorDock.vue')
const { dockDraft } = await import('../dockMessage')

const dock = useKontorDock()
const needsYou = ref<NextThing[]>([])

function mountDock() {
  return mount(KontorDock, {
    attachTo: document.body,
    global: {
      provide: {
        [NEEDS_YOU]: computed(() => needsYou.value),
        [OPEN_TASK]: vi.fn(),
        [PENDING_PERMISSIONS]: { refresh: vi.fn() },
      },
    },
  })
}

beforeEach(() => {
  send.mockReset()
  send.mockResolvedValue(true)
  session.pid.value = null
  session.status.value = 'idle'
  session.error.value = ''
  agent.value = null
  needsYou.value = []
  dock.show()
  for (const r of dock.context.value) dock.detach(r.id)
  dock.takeQueued()
  dock.takePrefill()
  dockDraft.value = ''
})

afterEach(() => {
  document.body.innerHTML = ''
})

// The page the dock is looking at goes with every message the user sends.
const onPage = (text: string) => `Context:\n- page: Zentrale\n\n${text}`
const input = (w: ReturnType<typeof mountDock>) => w.get<HTMLTextAreaElement>('[data-testid="kontor-dock-input"]')

describe('kontorDock sending', () => {
  it('enter sends what the user typed; Shift+Enter does not', async () => {
    const w = mountDock()
    await input(w).setValue('What needs me?')
    await input(w).trigger('keydown', { key: 'Enter', shiftKey: true })
    expect(send).not.toHaveBeenCalled()
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(send).toHaveBeenCalledExactlyOnceWith(onPage('What needs me?'))
    expect(input(w).element.value).toBe('')
    w.unmount()
  })

  // Review Focus 3: attaching never sends; it only changes the next message the user sends.
  it('attaching a ref sends nothing and rides along with the next message only', async () => {
    const w = mountDock()
    dock.attach({ kind: 'note', id: 'Lessons/go.md', label: 'Go lessons' })
    dock.attach({ kind: 'agent', id: 'local:s1', label: 'kontor · fix' }, { open: true })
    await flushPromises()
    expect(send).not.toHaveBeenCalled()
    expect(w.findAll('[data-testid="kontor-dock-ref"]')).toHaveLength(2)

    await input(w).setValue('Add a lesson')
    await w.get('[data-testid="kontor-dock-send"]').trigger('click')
    await flushPromises()
    expect(send).toHaveBeenCalledExactlyOnceWith('Context:\n- page: Zentrale\n- note: Go lessons (Lessons/go.md)\n- agent: kontor · fix (local:s1)\n\nAdd a lesson')
    expect(dock.context.value).toEqual([])

    await input(w).setValue('And another')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(send).toHaveBeenLastCalledWith(onPage('And another'))
    w.unmount()
  })

  it('a removed ref does not go with the message', async () => {
    const w = mountDock()
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    await nextTick()
    await w.get('[aria-label="Remove A"]').trigger('click')
    await input(w).setValue('Hi')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(send).toHaveBeenCalledExactlyOnceWith(onPage('Hi'))
    w.unmount()
  })

  it('keeps the draft and the refs when the send fails', async () => {
    send.mockResolvedValue(false)
    session.error.value = 'Could not reach the Kontor session.'
    const w = mountDock()
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    await input(w).setValue('Hi')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(input(w).element.value).toBe('Hi')
    expect(dock.context.value).toHaveLength(1)
    expect(w.get('[data-testid="kontor-dock-problem"]').text()).toBe('Could not reach the Kontor session.')
    w.unmount()
  })

  it('refuses a slash command while no session runs', async () => {
    const w = mountDock()
    await input(w).setValue('/compact')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(session.refresh).toHaveBeenCalled()
    expect(send).not.toHaveBeenCalled()
    expect(w.get('[data-testid="kontor-dock-problem"]').text()).toContain('Slash commands need a running Kontor session')
    w.unmount()
  })

  it('a suggestion chip sends its own text', async () => {
    const w = mountDock()
    await w.findAll('[data-testid="kontor-dock-suggestion"]')[0]!.trigger('click')
    await flushPromises()
    expect(send).toHaveBeenCalledExactlyOnceWith(onPage('What needs me?'))
    w.unmount()
  })

  it('sends a slash command bare and keeps the refs for the next message', async () => {
    session.pid.value = 7
    const w = mountDock()
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    await input(w).setValue('/compact')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(send).toHaveBeenCalledExactlyOnceWith('/compact')
    expect(dock.context.value).toHaveLength(1)
    w.unmount()
  })

  it('keeps the draft across close and reopen, and sends nothing', async () => {
    const w = mountDock()
    await input(w).setValue('Half a thought')
    await input(w).trigger('keydown', { key: 'Escape' })
    w.unmount()
    dock.show()
    const again = mountDock()
    expect(input(again).element.value).toBe('Half a thought')
    expect(send).not.toHaveBeenCalled()
    again.unmount()
  })

  it('keeps going after a send throws', async () => {
    send.mockRejectedValueOnce(new Error('boom'))
    const w = mountDock()
    await input(w).setValue('One')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(w.get('[data-testid="kontor-dock-problem"]').text()).toBe('Could not reach the Kontor session.')
    expect(input(w).element.value).toBe('One')
    await input(w).setValue('Two')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(send).toHaveBeenLastCalledWith(onPage('Two'))
    w.unmount()
  })
})

describe('kontorDock echo', () => {
  const echoes = (w: ReturnType<typeof mountDock>) => w.findAll('[data-testid="stub-stream"] p').map(p => p.text())

  it('shows a message at once, also before a session exists, until the next session', async () => {
    let answer = (_: boolean) => {}
    send.mockImplementationOnce(() => new Promise((resolve) => {
      answer = resolve
    }))
    const w = mountDock()
    await input(w).setValue('Hi')
    await input(w).trigger('keydown', { key: 'Enter' })
    expect(echoes(w)).toEqual([`sending: ${onPage('Hi')}`])
    answer(true)
    await flushPromises()
    expect(echoes(w)).toEqual([`sent: ${onPage('Hi')}`])
    agent.value = { pid: 7, sessionId: 's7' }
    await nextTick()
    expect(echoes(w)).toHaveLength(1)
    agent.value = { pid: 8, sessionId: 's8' }
    await nextTick()
    expect(echoes(w)).toEqual([])
    w.unmount()
  })

  it('takes a message that was not sent back, a queued one into the field', async () => {
    send.mockResolvedValue(false)
    dock.queue('first')
    const w = mountDock()
    await flushPromises()
    expect(echoes(w)).toEqual([])
    expect(input(w).element.value).toBe('first')
    w.unmount()
  })
})

describe('kontorDock hand-offs', () => {
  it('sends queued messages once, on open and while open, with the page but without the refs', async () => {
    dock.queue('first')
    dock.attach({ kind: 'note', id: 'a.md', label: 'A' })
    const w = mountDock()
    await flushPromises()
    expect(send.mock.calls).toEqual([[onPage('first')]])
    dock.queue('second')
    await flushPromises()
    expect(send.mock.calls).toEqual([[onPage('first')], [onPage('second')]])
    expect(dock.takeQueued()).toEqual([])
    expect(dock.context.value).toHaveLength(1)
    w.unmount()
  })

  it('puts a prefill in the field without sending it', async () => {
    dock.prefill('Write a new note about ')
    const w = mountDock()
    await flushPromises()
    expect(input(w).element.value).toBe('Write a new note about ')
    dock.prefill('Edit this note: ')
    await flushPromises()
    expect(input(w).element.value).toBe('Edit this note: ')
    expect(send).not.toHaveBeenCalled()
    w.unmount()
  })
})

describe('kontorDock shell', () => {
  it('esc closes from inside and returns focus to the topbar button', async () => {
    const opener = document.createElement('button')
    opener.dataset.testid = 'topbar-dock'
    document.body.appendChild(opener)
    const w = mountDock()
    expect(document.activeElement).toBe(input(w).element)
    await input(w).trigger('keydown', { key: 'Escape' })
    expect(dock.open.value).toBe(false)
    expect(document.activeElement).toBe(opener)
    w.unmount()
  })

  it.each([['ctrlKey'], ['metaKey']])('cmd/Ctrl+J from its own field closes it (%s) without reaching the window', async (mod) => {
    const opener = document.createElement('button')
    opener.dataset.testid = 'topbar-dock'
    document.body.appendChild(opener)
    const onWindow = vi.fn()
    window.addEventListener('keydown', onWindow)
    const w = mountDock()
    await input(w).trigger('keydown', { key: 'j', [mod]: true })
    expect(dock.open.value).toBe(false)
    expect(document.activeElement).toBe(opener)
    // The shell's own toggle must not see it, or it would reopen the dock.
    expect(onWindow).not.toHaveBeenCalled()
    window.removeEventListener('keydown', onWindow)
    w.unmount()
  })

  it('shows suggestions and the greeting until a session transcript exists', async () => {
    const w = mountDock()
    expect(w.findAll('[data-testid="kontor-dock-suggestion"]')).toHaveLength(4)
    expect(w.find('[data-testid="stub-stream"]').exists()).toBe(false)
    agent.value = { pid: 7, sessionId: 's7' }
    await nextTick()
    expect(w.find('[data-testid="kontor-dock-suggestion"]').exists()).toBe(false)
    expect(w.find('[data-testid="stub-stream"]').exists()).toBe(true)
    w.unmount()
  })

  it('shows confirm cards only for what the Kontor session itself waits on', async () => {
    agent.value = { pid: 7, sessionId: 's7' }
    const base = { since: '', taskId: '', taskTitle: '', projectName: '', stage: '', why: '' }
    needsYou.value = [
      { ...base, kind: 'question', key: 'question:s7', pid: 7, sessionId: 's7' },
      { ...base, kind: 'question', key: 'question:s8', pid: 8, sessionId: 's8' },
    ]
    const w = mountDock()
    expect(w.findAll('[data-testid="stub-confirm"]').map(c => c.attributes('data-key'))).toEqual(['question:s7'])
    w.unmount()
  })

  it('pops out into a dialog and back, keeping the draft and what was sent; closing resets it', async () => {
    const w = mountDock()
    await input(w).setValue('Hi')
    await input(w).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    await input(w).setValue('Half a thought')
    await w.get('[data-testid="kontor-dock-popout"]').trigger('click')
    await flushPromises()
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!
    const field = dialog.querySelector<HTMLTextAreaElement>('[data-testid="kontor-dock-input"]')!
    expect(field.value).toBe('Half a thought')
    expect(dialog.textContent).toContain('Hi')
    expect(document.activeElement).toBe(field)
    expect(document.querySelector('[data-testid="kontor-dock-resize"]')).toBeNull()

    field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    expect(dock.open.value).toBe(true)
    expect(document.activeElement).toBe(input(w).element)

    dock.popout.value = true
    dock.hide()
    expect(dock.popout.value).toBe(false)
    w.unmount()
  })

  it('is resized with the keyboard within its limits and remembers the width', async () => {
    const w = mountDock()
    const handle = w.get('[data-testid="kontor-dock-resize"]')
    await handle.trigger('dblclick')
    await handle.trigger('keydown', { key: 'ArrowLeft' })
    expect(handle.attributes('aria-valuenow')).toBe('424')
    expect(localStorage.getItem('kontor-dock-width')).toBe('424')
    await handle.trigger('keydown', { key: 'End' })
    await handle.trigger('keydown', { key: 'ArrowLeft' })
    expect(dock.width.value).toBe(900)
    await handle.trigger('dblclick')
    expect(dock.width.value).toBe(400)
    w.unmount()
  })

  it('names the page it is looking at', () => {
    const w = mountDock()
    expect(w.get('[data-testid="kontor-dock-page"]').text()).toBe('Zentrale')
    w.unmount()
  })
})
