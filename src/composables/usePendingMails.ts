import type { NeedsYouState } from './openTask'
import { ref, shallowRef, watch } from 'vue'
import { taskSyncs, useTasks } from '@/features/pipeline/composables/useTasks'
import { errorMessage } from '@/utils/errorMessage'
import { postDecision, usePairing } from './usePairing'
import { toast } from './useToast'

export interface MailAttachment {
  filename: string
  contentType: string
  size: number
  /** A picture inside the formatted text. */
  inline?: boolean
}

/** Hand-kept parity with `mailViewDTO` in server/internal/api/outboundmail/handler.go. */
export interface PendingMail {
  id: string
  taskId: string
  /** The name the user gave the mailbox. */
  application: string
  draftRef: { account?: string, folder?: string }
  status: 'pending' | 'approved' | 'sent' | 'failed' | 'changed' | 'rejected' | 'expired'
  /** `thread` is there only for a reply: a sentence that says whether it stays in its thread. */
  content: { from?: string, to?: string, cc?: string, bcc?: string, accountBcc?: string, replyTo?: string, subject?: string, text?: string, html?: string, thread?: string, attachments?: MailAttachment[] }
  /** Characters that show as nothing are written out as \u{…}. */
  hidden?: boolean
  requestedAt: string
  error?: string
}

export function mailTitle({ content }: PendingMail): string {
  return `Send “${content.subject || '(no subject)'}” to ${content.to}?`
}

/** The mailbox a mail is sent from, as a heading reads it. */
export function mailboxOf({ application, draftRef }: PendingMail): string {
  return [application, draftRef.account].filter(Boolean).join(' · ')
}

const mails = shallowRef<PendingMail[]>([])
const state = ref<NeedsYouState>('loading')
let latest = 0

async function refetch(): Promise<void> {
  const read = ++latest
  try {
    const res = await fetch('/api/outbound-mail')
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    const list = await res.json() as PendingMail[]
    if (read !== latest)
      return
    mails.value = list
    state.value = 'ready'
  }
  catch {
    if (read === latest)
      state.value = 'failed'
  }
}

/** Reads the mails along with the tasks. App.vue calls it once. */
export function followPendingMails() {
  const { tasks } = useTasks({ autoStart: false })
  // A mail that expires changes nothing but its task.
  watch([taskSyncs, () => tasks.value.filter(t => t.latestStageRunStatus === 'awaiting_user').map(t => t.id).join(',')], () => void refetch())
}

/** The mails that wait for the user's approval. */
export function usePendingMails() {
  return { mails, state, refetch }
}

function report(mail: PendingMail): void {
  if (mail.status === 'sent')
    return void toast.success(`Sent to ${mail.content.to}`)
  if (mail.status === 'rejected')
    return void toast.success('Rejected. The agent is told why.')
  if (mail.status === 'changed')
    return void toast.error('Not sent: the draft was changed after you read it. The agent is told.')
  // An error while sending does not say whether the mail went out.
  const unclear = mail.error?.startsWith('send:') ? ' Look into the mailbox before you have it sent again.' : ''
  toast.error(`The mail could not be sent: ${mail.error}.${unclear}`)
}

/** Sends or rejects a mail; reports every outcome itself. */
export async function decideMail(mail: PendingMail, decision: 'approve' | 'reject', note = ''): Promise<void> {
  try {
    const res = await postDecision(`/api/outbound-mail/${encodeURIComponent(mail.id)}/${decision}`, decision === 'reject' ? { note } : {})
    if (res.status === 401)
      return void toast.error(`This browser may no longer decide this. Run ${usePairing().pairCommand} to pair it again.`)
    const body = await res.json().catch(() => ({})) as PendingMail
    if (res.status === 409)
      toast.info('Too late: that mail was already decided')
    else if (!res.ok)
      throw new Error(body.error || `HTTP ${res.status}`)
    else
      report(body)
  }
  catch (e) {
    toast.error(`Could not record that decision: ${errorMessage(e, 'unknown error')}`)
  }
  await refetch()
}
