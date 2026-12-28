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
