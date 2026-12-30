<script setup lang="ts">
import type { PendingMail } from '@/composables/usePendingMails'
import { computed, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { usePairing } from '@/composables/usePairing'
import { decideMail } from '@/composables/usePendingMails'
import { readableMailHtml } from '@/utils/mailHtml'
import PairingHint from './PairingHint.vue'

const props = defineProps<{ mail: PendingMail }>()

const { paired } = usePairing()
const busy = ref<'approve' | 'reject' | null>(null)
const note = ref('')
const uid = useId()

// A click meant for what was here before must not send a mail nobody has read yet.
const GUARD_MS = 500
const guarding = ref(true)
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => props.mail.id, () => {
  guarding.value = true
  note.value = ''
  clearTimeout(timer)
  timer = setTimeout(() => (guarding.value = false), GUARD_MS)
}, { immediate: true })
onUnmounted(() => clearTimeout(timer))

const box = ref<HTMLElement | null>(null)
const more = ref(false)
function measure() {
  const el = box.value
  more.value = !!el && el.scrollHeight - el.scrollTop - el.clientHeight > 4
}
watch(() => props.mail, measure, { flush: 'post' })
let observer: ResizeObserver | undefined
onMounted(() => {
  measure()
  if (typeof ResizeObserver !== 'undefined' && box.value) {
    observer = new ResizeObserver(measure)
    observer.observe(box.value)
  }
})
onUnmounted(() => observer?.disconnect())

const fields = computed(() => {
  const { content: c, draftRef, application } = props.mail
  return [
    ['Mailbox', [application, draftRef.account, draftRef.folder].filter(Boolean).join(' · ')],
    ['From', c.from],
    ['To', c.to],
    ['Cc', c.cc],
    ['Bcc', c.bcc],
    ['Bcc set on the account', c.accountBcc],
    ['Reply to', c.replyTo],
    ['Subject', c.subject || '(no subject)'],
    ['Reply', c.thread],
  ].filter(([, value]) => value)
})
const html = computed(() => props.mail.content.html ? readableMailHtml(props.mail.content.html) : '')

function formatSize(bytes: number) {
  return bytes < 1e6 ? `${Math.max(1, Math.round(bytes / 1e3))} KB` : `${(bytes / 1e6).toFixed(1)} MB`
}

async function decide(decision: 'approve' | 'reject') {
  if (busy.value || guarding.value)
    return
  busy.value = decision
  await decideMail(props.mail, decision, note.value.trim())
  busy.value = null
}
</script>

<template>
  <div data-testid="mail-approval" class="flex min-w-0 flex-col gap-2 text-[0.8125rem]">
    <div ref="box" class="flex max-h-[45vh] flex-col gap-2 overflow-y-auto rounded border border-line bg-app px-3 py-2 text-fg" tabindex="0" role="region" aria-label="The whole mail" @scroll="measure">
      <dl class="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
        <template v-for="[name, value] in fields" :key="name">
          <dt class="text-fg-mute">
            {{ name }}
          </dt>
          <dd class="m-0 whitespace-pre-wrap [overflow-wrap:anywhere]" :class="name === 'Subject' ? 'font-semibold' : ''" v-text="value" />
        </template>
        <template v-if="mail.content.attachments?.length">
          <dt class="text-fg-mute">
            Attached
          </dt>
          <dd class="m-0">
            <ul class="m-0 flex list-none flex-col gap-1 p-0" data-testid="mail-attachments">
              <li v-for="(file, i) in mail.content.attachments" :key="i" class="[overflow-wrap:anywhere]">
                <a v-if="mail.status === 'pending'" :href="`/api/outbound-mail/${encodeURIComponent(mail.id)}/attachments/${i}`" target="_blank" rel="noopener" class="text-info-text underline" :aria-label="`Save ${file.filename} to look at it`">{{ file.filename }}</a>
                <span v-else>{{ file.filename }}</span>
                <span class="text-fg-mute"> · {{ file.contentType }} · {{ formatSize(file.size) }}{{ file.inline ? ' · shown in the text' : '' }}</span>
              </li>
            </ul>
          </dd>
        </template>
      </dl>
      <template v-if="mail.content.html">
        <div data-testid="mail-html" class="markdown-body border-t border-line pt-2" v-html="html" />
        <p class="text-[0.75rem] text-fg-mute">
          This is a formatted mail, shown without its styles and images so that nothing in it is hidden.
        </p>
        <details v-if="mail.content.text" @toggle="measure">
          <summary class="cursor-pointer text-fg-soft">
            Plain-text version, sent along
          </summary>
          <pre class="mail-text">{{ mail.content.text }}</pre>
        </details>
        <details @toggle="measure">
          <summary class="cursor-pointer text-fg-soft">
            HTML source
          </summary>
          <pre class="mail-text font-mono text-[0.75rem]">{{ mail.content.html }}</pre>
        </details>
      </template>
      <pre v-else data-testid="mail-text" class="mail-text border-t border-line pt-2">{{ mail.content.text || '(empty)' }}</pre>
    </div>
    <p v-if="more" data-testid="mail-more" class="text-[0.75rem] text-warning-text">
      More below. Scroll to read the whole mail.
    </p>
    <p v-if="mail.hidden" data-testid="mail-hidden" class="text-[0.75rem] text-warning-text">
      This mail contains characters that are not visible. They are written as <span class="font-mono">\u{…}</span> above; the mail itself is sent unchanged.
    </p>
    <PairingHint v-if="paired === false" instead="This browser may not send or reject it." />
    <template v-else-if="paired">
      <label :for="`${uid}-note`" class="sr-only">What to change, for the agent</label>
      <textarea
        :id="`${uid}-note`"
        v-model="note"
        rows="2"
        data-testid="mail-note"
        class="w-full resize-none rounded border border-line bg-raised px-2.5 py-1.5 text-fg placeholder:text-fg-mute focus-visible:border-accent focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent"
        placeholder="If you reject it: what should change? (optional)"
      />
      <div class="flex flex-wrap justify-end gap-2">
        <AppButton variant="outline" size="sm" data-testid="mail-reject" :disabled="busy !== null || guarding" @click="decide('reject')">
          {{ busy === 'reject' ? 'Working…' : 'Reject' }}
        </AppButton>
        <AppButton variant="success" size="sm" data-testid="mail-send" :disabled="busy !== null || guarding || !!note.trim()" :title="note.trim() ? 'The note goes to the agent only when you reject the mail' : undefined" @click="decide('approve')">
          {{ busy === 'approve' ? 'Sending…' : 'Send mail' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>

<style scoped>
.mail-text { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-family: inherit; }
.mail-text.font-mono { font-family: var(--font-mono, monospace); }
</style>
