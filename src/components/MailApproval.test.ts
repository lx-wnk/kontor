import type { PendingMail } from '@/composables/usePendingMails'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { usePairing } from '@/composables/usePairing'
import { usePendingMails } from '@/composables/usePendingMails'
import { toast } from '@/composables/useToast'
import MailApproval from './MailApproval.vue'

vi.mock('@/composables/useToast', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

function mail(over: Partial<PendingMail> = {}): PendingMail {
  return {
    id: 'm1',
    taskId: 't1',
    application: 'mail-work',
    draftRef: { account: 'work', folder: 'Drafts' },
    status: 'pending',
    content: { to: 'client@example.com', bcc: 'boss@example.com', accountBcc: 'archive@example.com', subject: 'Offer', text: 'Hello\nthere' },
    requestedAt: '2026-12-29T09:00:00Z',
    ...over,
  }
}

const mountIt = (over: Partial<PendingMail> = {}) => mount(MailApproval, { props: { mail: mail(over) } })
const has = (w: ReturnType<typeof mountIt>, id: string) => w.find(`[data-testid="${id}"]`).exists()

describe('mailApproval', () => {
  let answer: { status: number, body: unknown }
  const posts: Array<{ url: string, body: unknown }> = []
  beforeEach(() => {
    vi.useFakeTimers()
    usePairing().paired.value = true
    posts.length = 0
    answer = { status: 200, body: mail({ status: 'sent' }) }
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method !== 'POST')
        return { ok: true, status: 200, json: async () => url === '/api/outbound-mail' ? [] : {} }
      posts.push({ url, body: JSON.parse(String(init.body)) })
      return { ok: answer.status < 400, status: answer.status, json: async () => answer.body }
    }))
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  async function click(w: ReturnType<typeof mountIt>, id: string) {
    vi.advanceTimersByTime(500)
    await w.vm.$nextTick()
    await w.get(`[data-testid="${id}"]`).trigger('click')
    await flushPromises()
  }

  it('shows the mailbox, every recipient and the text', () => {
    const w = mountIt()
    expect(w.findAll('dd').map(d => d.text())).toEqual(['mail-work · work · Drafts', 'client@example.com', 'boss@example.com', 'archive@example.com', 'Offer'])
    expect(w.get('[data-testid="mail-text"]').element.textContent).toBe('Hello\nthere')
    expect(has(w, 'mail-hidden')).toBe(false)
  })

  it('shows a formatted mail with its source and plain text, and says when characters were hidden', () => {
    const w = mountIt({ hidden: true, content: { to: 'a@example.com', html: '<p>Hi</p>', text: 'Something else' } })
    expect(w.get('[data-testid="mail-html"]').html()).toContain('<p>Hi</p>')
    expect(w.findAll('details pre').map(p => p.text())).toEqual(['Something else', '<p>Hi</p>'])
    expect(has(w, 'mail-hidden')).toBe(true)
  })

  it('lists the attachments to save and says whether a reply stays in its thread', () => {
    const content = { to: 'a@example.com', thread: 'Stays in the thread of the mail it answers.', attachments: [
      { filename: 'offer.pdf', contentType: 'application/pdf', size: 2_340_000 },
      { filename: 'logo.png', contentType: 'image/png', size: 12, inline: true },
    ] }
    const w = mountIt({ content })
    expect(w.findAll('dd').map(d => d.text())).toContain(content.thread)
    const items = w.findAll('[data-testid="mail-attachments"] li')
    expect(items.map(i => i.text())).toEqual(['offer.pdf · application/pdf · 2.3 MB', 'logo.png · image/png · 1 KB · shown in the text'])
    expect(items[1]!.get('a').attributes('href')).toBe('/api/outbound-mail/m1/attachments/1')
    expect(mountIt({ content, status: 'sent' }).find('[data-testid="mail-attachments"] a').exists()).toBe(false)
  })

  it('sends only once the mail had time to be seen', async () => {
    const w = mountIt()
    await w.get('[data-testid="mail-send"]').trigger('click')
    expect(posts).toEqual([])
    usePendingMails().mails.value = [mail()]
    await click(w, 'mail-send')
    expect(posts).toEqual([{ url: '/api/outbound-mail/m1/approve', body: {} }])
    expect(toast.success).toHaveBeenCalledWith('Sent to client@example.com')
    expect(usePendingMails().mails.value).toEqual([])
  })

  it('rejects with the note, and does not send while one is written', async () => {
    answer.body = mail({ status: 'rejected' })
    const w = mountIt()
    await w.get('[data-testid="mail-note"]').setValue(' shorter ')
    await click(w, 'mail-send')
    expect(posts).toEqual([])
    await click(w, 'mail-reject')
    expect(posts).toEqual([{ url: '/api/outbound-mail/m1/reject', body: { note: 'shorter' } }])
  })

  it.each([
    [200, mail({ status: 'changed' }), 'error', 'the draft was changed after you read it'],
    [200, mail({ status: 'failed', error: 'send: timeout' }), 'error', 'send: timeout. Look into the mailbox'],
    [409, { error: 'already decided' }, 'info', 'already decided'],
    [401, {}, 'error', 'pair it again'],
    [500, { error: 'boom' }, 'error', 'boom'],
  ] as const)('says what happened on %s', async (status, body, kind, text) => {
    answer = { status, body }
    await click(mountIt(), 'mail-send')
    expect(toast[kind]).toHaveBeenCalledWith(expect.stringContaining(text))
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('offers no decision to a browser that may not decide', () => {
    usePairing().paired.value = false
    const w = mountIt()
    expect(has(w, 'pairing-hint')).toBe(true)
    expect(has(w, 'mail-send')).toBe(false)
  })
})
