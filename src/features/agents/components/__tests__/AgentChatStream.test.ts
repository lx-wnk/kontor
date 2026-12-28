import type { Agent, OutputMessage } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CHAT_REFRESH_MS } from '@/utils/sse'
import AgentChatStream from '../AgentChatStream.vue'

const agent = (over: Partial<Agent> = {}) => ({ pid: 7, sessionId: 's7', status: 'idle', lastActivity: 't0', ...over }) as unknown as Agent
const at = (s: number) => new Date(Date.UTC(2026, 0, 1, 0, 0, s)).toISOString()

let transcript: OutputMessage[]
const outputCalls = () => vi.mocked(fetch).mock.calls.filter(c => String(c[0]).endsWith('/output')).length

beforeEach(() => {
  vi.useFakeTimers({ now: Date.UTC(2026, 0, 1, 0, 0, 10) })
  transcript = [{ role: 'assistant', content: 'Hello', timestamp: at(1) }]
  vi.stubGlobal('fetch', vi.fn(async (url: string) => Response.json(url.includes('/replies') ? { replies: [] } : { messages: transcript })))
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

async function tick() {
  await vi.advanceTimersByTimeAsync(CHAT_REFRESH_MS)
  await flushPromises()
}

describe('agentChatStream refresh', () => {
  it('shows a sent message at once and reads an idle session until it answers', async () => {
    const w = mount(AgentChatStream, { props: { agent: agent() } })
    await flushPromises()
    await tick()
    expect(outputCalls()).toBe(1)
    expect(w.find('[data-testid="chat-progress"]').exists()).toBe(false)

    await w.setProps({
      localMessages: [{ role: 'human', content: 'Hi', timestamp: at(10) }],
      trackedMessages: [{ id: 'a', text: 'Hi', serverText: 'Hi', state: 'sent', sentAt: Date.parse(at(10)) }],
    })
    expect(w.text()).toContain('Hi')
    expect(w.get('[data-testid="chat-progress"]').text()).toBe('Working…')

    transcript = [...transcript, { role: 'human', content: 'Hi', timestamp: at(11) }, { role: 'assistant', content: 'Done', timestamp: at(12) }]
    await tick()
    expect(outputCalls()).toBe(2)
    expect(w.text().match(/Hi/g)).toHaveLength(1)
    expect(w.text()).toContain('Done')
    expect(w.find('[data-testid="chat-progress"]').exists()).toBe(false)
    await tick()
    expect(outputCalls()).toBe(2)
    w.unmount()
  })

  it('reads once more when the session turns idle, and takes over a transcript of the same length', async () => {
    const w = mount(AgentChatStream, { props: { agent: agent({ status: 'active' }) } })
    await flushPromises()
    transcript = [{ role: 'assistant', content: 'The last word', timestamp: at(2) }]
    await w.setProps({ agent: agent({ status: 'idle' }) })
    await flushPromises()
    expect(w.text()).toContain('The last word')
    w.unmount()
  })

  it('keeps showing the message while the transcript of a new session loads', async () => {
    const w = mount(AgentChatStream, { props: { agent: null, localMessages: [{ role: 'human', content: 'Start', timestamp: at(10) }] } })
    expect(w.text()).toContain('Start')
    transcript = []
    await w.setProps({ agent: agent() })
    expect(w.text()).toContain('Start')
    expect(w.text()).not.toContain('Loading session output')
    w.unmount()
  })
})

describe('agentChatStream conversation', () => {
  const call = (toolName: string, over: Partial<OutputMessage> = {}): OutputMessage => ({ role: 'tool_call', content: toolName, toolName, timestamp: at(2), ...over })

  it('folds what the agent did into one line with every call and its result inside', async () => {
    transcript = [
      call('Read', { detail: '/repo/src/a.ts', toolUseId: 'r' }),
      call('Bash', { detail: 'pnpm test', elided: 30, toolUseId: 'b', timestamp: at(3) }),
      { role: 'tool_result', content: '42 passed', toolUseId: 'b', timestamp: at(9) },
      { role: 'assistant', content: 'Green', timestamp: at(9) },
    ]
    const w = mount(AgentChatStream, { props: { agent: agent({ cwd: '/repo' }) } })
    await flushPromises()
    const fold = w.get('[data-testid="chat-tools"]')
    expect(fold.get('summary').text()).toBe('Read 1 file, ran 1 command7s')
    expect(fold.findAll('[data-testid="chat-call-detail"]').map(d => d.text())).toEqual(['src/a.ts', 'pnpm test'])
    expect(fold.get('[data-testid="chat-call-elided"]').text()).toBe('+30 more')
    expect(fold.get('pre').text()).toBe('42 passed')
    w.unmount()
  })

  it('shows no progress while the session waits for a person', async () => {
    const w = mount(AgentChatStream, { props: { agent: agent({ status: 'active', currentAction: 'Bash' }) } })
    await flushPromises()
    expect(w.get('[data-testid="chat-progress"]').text()).toBe('Bash…')
    await w.setProps({ agent: agent({ status: 'active', currentAction: 'Bash', awaitingTerminalPermission: true }) })
    expect(w.find('[data-testid="chat-progress"]').exists()).toBe(false)
    w.unmount()
  })

  it('puts the live subagents after the group that started them', async () => {
    transcript = [{ role: 'subagent', content: 'Check callers', timestamp: at(2) }, { role: 'assistant', content: 'Waiting', timestamp: at(3) }]
    const w = mount(AgentChatStream, { props: { agent: agent() }, slots: { subagents: '<i>LIVE</i>', default: '<i>END</i>' } })
    await flushPromises()
    expect(w.text()).toMatch(/Started 1 subagent.*LIVE.*Waiting.*END/s)
    w.unmount()
  })

  it('follows new output only for a reader who is at the end', async () => {
    const w = mount(AgentChatStream, { props: { agent: agent({ status: 'active' }) } })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(50)
    const el = w.get('[aria-label="Chat transcript"]').element
    Object.defineProperties(el, { scrollHeight: { value: 1000 }, clientHeight: { value: 200 } })
    el.scrollTop = 100
    transcript = [...transcript, { role: 'assistant', content: 'More', timestamp: at(4) }]
    await tick()
    await vi.advanceTimersByTimeAsync(50)
    expect(w.text()).toContain('More')
    expect(el.scrollTop).toBe(100)

    el.scrollTop = 800
    transcript = [...transcript, { role: 'assistant', content: 'Even more', timestamp: at(5) }]
    await tick()
    await vi.advanceTimersByTimeAsync(50)
    expect(el.scrollTop).toBe(1000)
    w.unmount()
  })
})
