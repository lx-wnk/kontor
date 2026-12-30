<script setup lang="ts">
import type { FollowUpRequest, LandingReply, RunningAction, TaskChanges, TaskWorkAction, TaskWorkRefusal } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { computed, nextTick, onUnmounted, ref, shallowRef, useId, useTemplateRef } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useClipboardCopy } from '@/composables/useCopyId'
import { postDecision, usePairing } from '@/composables/usePairing'
import { toast } from '@/composables/useToast'
import { useInjectedTask, useInjectedTaskDetails, useInjectedTaskWork } from '@/features/pipeline/composables/taskModalContext'
import { textOf } from '@/features/pipeline/composables/useLineComments'
import { commitCount, runningActions } from '@/features/pipeline/composables/useTaskChanges'
import { refreshTask } from '@/features/pipeline/composables/useTasks'
import { errorMessage } from '@/utils/errorMessage'
import { formatDateTime } from '@/utils/format'

const emit = defineEmits<{ requested: [] }>()

/** What a refusal, a landing or a task has to say, as far as it is read here. */
type Answer = Partial<TaskWorkRefusal & LandingReply & Pick<PipelineTask, 'prError'>>

const MAX_COMMENTS = 50
const COMMIT_REQUEST = 'Commit the remaining changes in the worktree.'
const HTTP_URL = /^https?:\/\//i
const PROGRESS: Record<RunningAction, string> = {
  followUp: 'Sending…',
  merge: 'Merging…',
  pullRequest: 'Pushing the branch. This can take a couple of minutes.',
  discard: 'Discarding…',
  mergeApproval: 'Asking GitHub…',
}

const task = useInjectedTask()
// The bar belongs to one task (keyed by its id); a request keeps it after the dialog moved on.
const taskId = task.value!.id
const { isTerminal } = useInjectedTaskDetails()
const { changes: { changes, error: loadError, seenHead, load, refresh, markSeen }, comments, pullRequest: { pullRequest, load: loadPullRequest, awaitChecks } } = useInjectedTaskWork()
const { paired } = usePairing()
const { copy, copied } = useClipboardCopy()

const actions = computed(() => changes.value?.actions)
const outcome = computed(() => changes.value?.outcome ?? null)
const target = computed(() => changes.value?.target)

const LABELS = computed<Record<TaskWorkAction, string>>(() => ({
  followUp: 'Request changes',
  merge: target.value ? `Merge into ${target.value}` : 'Merge',
  pullRequest: task.value?.draftPrUrl ? 'Push update' : 'Open pull request',
  discard: 'Discard…',
}))

const landingOpen = computed(() => isTerminal.value && !outcome.value)
// Pairing helps only where something is possible at all; otherwise the reasons say more.
const unpaired = computed(() => landingOpen.value && paired.value === false
  && (['merge', 'pullRequest', 'discard'] as const).some(name => actions.value?.[name].enabled))
const offered = computed<TaskWorkAction[]>(() => {
  if (outcome.value?.kind === 'discarded')
    return []
  return landingOpen.value && !unpaired.value ? ['followUp', 'merge', 'pullRequest', 'discard'] : ['followUp']
})

const uid = useId()
/** One line per reason, naming the actions it holds back. */
const reasons = computed(() => {
  const byReason = new Map<string, TaskWorkAction[]>()
  for (const name of offered.value) {
    const action = actions.value?.[name]
    if (action && !action.enabled && action.reason)
      byReason.set(action.reason, [...byReason.get(action.reason) ?? [], name])
  }
  return [...byReason].map(([reason, names], i) => ({ id: `${uid}-reason-${i}`, reason, names }))
})
const describedBy = (name: TaskWorkAction) => reasons.value.find(r => r.names.includes(name))?.id

const running = computed(() => runningActions.value.get(taskId))
// A message begun earlier is shown again, not left behind unseen.
const openedPanel = ref<'followUp' | 'discard' | null>(comments.drafts.value.message ? 'followUp' : null)
/** The open panel, as long as its action is there to be used. */
const panel = computed({
  get: () => {
    const name = openedPanel.value
    return name && offered.value.includes(name) && (name === 'discard' || actions.value?.followUp.enabled) ? name : null
  },
  set: (name) => { openedPanel.value = name },
})
const failure = ref<{ code: string, message: string, files: string[] } | null>(null)
const kept = ref<string[]>([])

const bar = useTemplateRef<HTMLElement>('bar')
const messageField = useTemplateRef<HTMLTextAreaElement>('messageField')
const keepButton = useTemplateRef<InstanceType<typeof AppButton>>('keepButton')
const discardButton = useTemplateRef<InstanceType<typeof AppButton>>('discardButton')

let gone = false
onUnmounted(() => gone = true)

function fail(code: string, message: string, files: string[] = []): void {
  if (gone)
    toast.error(message)
  else
    failure.value = { code, message, files }
}

/** Runs one action; null when it was refused or failed, which is then on screen. */
async function run(name: RunningAction, send: () => Promise<Response>): Promise<Answer | null> {
  if (running.value)
    return null
  runningActions.value.set(taskId, name)
  failure.value = null
  try {
    const res = await send()
    const body = await res.json().catch(() => ({})) as Answer
    if (res.ok) {
      if (name !== 'followUp')
        await Promise.all([refreshTask(taskId).catch(() => {}), load()])
      return body
    }
    if (body.code === 'stale') {
      // Unless the dialog moved on, and with it the user.
      await (gone ? load() : refresh())
      fail(body.code, `The work changed since you looked, so nothing was done. ${gone || loadError.value ? 'Check its current state before you try again.' : 'This is the current state: check it, then try again.'}`)
      return null
    }
    fail(body.code ?? '', body.error || `HTTP ${res.status}`, body.files ?? [])
  }
  catch (e) {
    fail('', `No answer from Kontor: ${errorMessage(e)}`)
  }
  finally {
    runningActions.value.delete(taskId)
  }
  // Refused, or cut off with the action possibly done: either way what is on screen may be outdated.
  void load()
  return null
}

// --- Request changes ---

const message = computed({
  get: () => comments.drafts.value.message,
  set: text => comments.setMessage(taskId, text),
})
const includeChecks = ref(false)
const failedChecks = computed(() => {
  const pr = pullRequest.value
  return isTerminal.value && pr && (pr.state === 'draft' || pr.state === 'open') && pr.checks.state === 'failure' ? pr.checks.failed : []
})
const httpUrl = (url: string | null) => url && HTTP_URL.test(url) ? url : undefined

const sendsChecks = computed(() => includeChecks.value && failedChecks.value.length > 0)
const tooMany = computed(() => comments.count.value > MAX_COMMENTS)
const canSend = computed(() => !!actions.value?.followUp.enabled && !running.value && !tooMany.value
  && (!!message.value.trim() || comments.count.value > 0 || sendsChecks.value))

function openRequest(text = ''): void {
  panel.value = 'followUp'
  if (text && !message.value.includes(text))
    message.value = [message.value.trim(), text].filter(Boolean).join('\n\n')
  void nextTick(() => messageField.value?.focus())
}

async function sendRequest(): Promise<void> {
  if (!canSend.value)
    return
  const sent = comments.drafts.value
  const answer = await run('followUp', () => fetch(`/api/tasks/${taskId}/follow-up`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      message: sent.message.trim(),
      comments: sent.comments.filter(textOf).map(c => ({ path: c.path, line: c.line, side: c.side, quote: c.quote, text: textOf(c) })),
      includeChecks: sendsChecks.value,
    } satisfies FollowUpRequest),
  }))
  if (!answer)
    return
  comments.dropSent(taskId, sent)
  toast.success('Changes requested. The task is back in Implementation.')
  panel.value = null
  emit('requested')
  await refreshTask(taskId).catch(() => {})
}

/** What the agent can do about a refusal; only filled in, never sent by itself. */
const prepared = computed(() => {
  if (!actions.value?.followUp.enabled)
    return null
  switch (failure.value?.code) {
    case 'dirty_worktree': return { label: 'Ask the agent to commit them', text: COMMIT_REQUEST }
    case 'conflict': return { label: 'Ask the agent to resolve it', text: `Merge ${target.value ?? 'the target branch'} into this branch and resolve the conflicts.` }
    default: return null
  }
})

// Uncommitted files hold back merge and pull request before anything is tried.
const needsCommit = computed(() => landingOpen.value && !!changes.value?.dirtyCount
  && !!actions.value?.followUp.enabled && !actions.value.pullRequest.enabled)

// --- Merge, pull request, discard ---

/** The button that was used is gone; the focus stays in the dialog. */
async function landed(answer: Answer, done: string): Promise<void> {
  kept.value = answer.kept ?? []
  panel.value = null
  toast.success(done)
  await nextTick()
  bar.value?.focus()
}

/** A reload may have brought commits the user has not seen; the first click only says so. */
function hasSeenHead(): boolean {
  if (changes.value!.head === seenHead.value)
    return true
  markSeen()
  fail('', 'The branch has new commits since you looked, so nothing was done. Check the Changes tab, or click again to go on with them.')
  return false
}

async function merge(): Promise<void> {
  if (!hasSeenHead())
    return
  const into = target.value
  const answer = await run('merge', () => postDecision(`/api/tasks/${taskId}/merge`, { expectedHead: changes.value!.head }))
  if (answer)
    await landed(answer, `Merged into ${into}`)
}

async function openPullRequest(): Promise<void> {
  if (!hasSeenHead())
    return
  const isUpdate = !!task.value?.draftPrUrl
  const head = changes.value!.head
  const answer = await run('pullRequest', () => postDecision(`/api/tasks/${taskId}/pull-request`, { expectedHead: head }))
  if (!answer)
    return
  if (answer.prError) {
    fail('', answer.prError)
    return
  }
  toast.success(isUpdate ? 'Pull request updated' : 'Pull request opened')
  void awaitChecks(taskId, head)
}

// --- Merge on GitHub ---

const approval = computed(() => outcome.value ? null : task.value?.mergeApproval ?? null)
/** The open pull request, where its project lets Kontor merge. */
const mergeable = computed(() => {
  const pr = pullRequest.value
  return landingOpen.value && pr?.mergeMethod && (pr.state === 'open' || pr.state === 'draft') ? pr : null
})

async function decideMerge(approve: boolean): Promise<void> {
  if (approve && !hasSeenHead())
    return
  const pr = pullRequest.value
  const answer = await run('mergeApproval', () => postDecision(`/api/tasks/${taskId}/pull-request/merge-approval`, approve
    ? { approve, url: pr!.url, headSha: pr!.headSha, base: pr!.base }
    : { approve }))
  if (answer)
    toast.success(approve ? 'Merge approved' : 'Approval withdrawn')
  else if (!gone)
    void loadPullRequest()
}

/** What the panel says goes, and exactly what is sent; a reload does not touch it. */
const discarding = shallowRef<TaskChanges | null>(null)

// Enter must not discard by accident, so the focus goes to the way out.
function openDiscard(): void {
  discarding.value = changes.value
  panel.value = 'discard'
  void nextTick(() => keepButton.value?.$el.focus())
}
function closeDiscard(): void {
  panel.value = null
  void nextTick(() => discardButton.value?.$el.focus())
}

async function discard(): Promise<void> {
  const { head, revision } = discarding.value!
  const answer = await run('discard', () => postDecision(`/api/tasks/${taskId}/discard`, { expectedHead: head, expectedRevision: revision }))
  if (answer)
    await landed(answer, 'Discarded')
  else if (failure.value?.code === 'stale' && actions.value?.discard.enabled)
    discarding.value = changes.value
  else if (failure.value?.code === 'stale')
    closeDiscard()
}

const plural = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`
</script>

<template>
  <section
    ref="bar"
    tabindex="-1"
    aria-label="What to do with the work"
    class="flex max-h-[45dvh] shrink-0 flex-col gap-2.5 overflow-y-auto border-t border-line px-5 py-3 text-xs"
    data-testid="task-outcome-bar"
  >
    <div v-if="outcome" class="flex flex-col gap-1.5" data-testid="task-outcome">
      <p class="text-fg">
        {{ outcome.kind === 'merged' ? `Merged into ${outcome.target} on ${formatDateTime(outcome.at)}` : `Discarded on ${formatDateTime(outcome.at)}` }}
      </p>
      <template v-if="outcome.restoreCommand">
        <p class="text-fg-mute">
          To bring the work back, run this in <span class="break-all font-mono">{{ task?.cwd }}</span>:
        </p>
        <div class="flex flex-wrap items-center gap-2">
          <code class="break-all rounded border border-line bg-app px-2 py-1 font-mono text-fg" data-testid="restore-command">{{ outcome.restoreCommand }}</code>
          <AppButton size="sm" variant="outline" aria-label="Copy the restore command" @click="copy(outcome.restoreCommand)">
            {{ copied ? 'Copied' : 'Copy' }}
          </AppButton>
        </div>
      </template>
    </div>

    <ul v-if="kept.length" class="list-disc pl-4 text-fg-soft" data-testid="task-kept">
      <li v-for="line in kept" :key="line">
        {{ line }}
      </li>
    </ul>

    <div v-if="failedChecks.length" class="flex flex-col gap-1.5" data-testid="failed-checks">
      <p class="text-danger-text">
        Failed checks
      </p>
      <ul class="flex flex-wrap gap-x-3 gap-y-1">
        <li v-for="(check, i) in failedChecks" :key="i" class="break-all">
          <a v-if="httpUrl(check.url)" :href="httpUrl(check.url)" target="_blank" rel="noopener noreferrer" class="text-info-text underline">{{ check.name }}</a>
          <template v-else>
            {{ check.name }}
          </template>
        </li>
      </ul>
      <div>
        <AppButton size="sm" variant="outline" :disabled="!!running || !actions?.followUp.enabled" @click="includeChecks = true; openRequest()">
          Send failing checks to the agent
        </AppButton>
      </div>
    </div>

    <div v-if="failure" role="alert" class="flex flex-col gap-1.5 rounded-md border border-danger-line bg-danger-soft px-3 py-2" data-testid="outcome-failure">
      <p class="whitespace-pre-wrap break-words text-danger-text">
        {{ failure.message }}
      </p>
      <ul v-if="failure.files.length" class="max-h-32 overflow-y-auto font-mono text-fg-soft">
        <li v-for="file in failure.files" :key="file" class="break-all">
          {{ file }}
        </li>
      </ul>
      <div v-if="prepared">
        <AppButton size="sm" variant="outline" @click="openRequest(prepared.text)">
          {{ prepared.label }}
        </AppButton>
      </div>
    </div>

    <form v-if="panel === 'followUp'" class="flex flex-col gap-2" data-testid="request-changes" @submit.prevent="sendRequest">
      <label :for="`${uid}-message`" class="text-fg">What should the agent change?</label>
      <textarea
        :id="`${uid}-message`"
        ref="messageField"
        v-model="message"
        rows="3"
        maxlength="8000"
        :disabled="running === 'followUp'"
        class="w-full resize-y rounded border border-line bg-raised px-2.5 py-1.5 text-xs text-fg placeholder:text-fg-mute"
        :placeholder="comments.count.value ? 'Optional, next to your line comments' : ''"
        @keydown.esc.stop="panel = null"
      />
      <label v-if="failedChecks.length" class="flex items-center gap-2 text-fg-soft">
        <input v-model="includeChecks" type="checkbox" :disabled="!!running">
        Send the names and log excerpts of the failed checks
      </label>
      <p v-if="comments.count.value" :class="tooMany ? 'text-danger-text' : 'text-fg-mute'">
        {{ tooMany
          ? `Only ${MAX_COMMENTS} line comments can be sent at once, and there are ${comments.count.value}. Delete some first.`
          : `${plural(comments.count.value, 'line comment')} will be sent` }}
      </p>
      <div class="flex gap-2">
        <AppButton type="submit" size="sm" variant="primary" :disabled="!canSend">
          Send
        </AppButton>
        <AppButton size="sm" variant="ghost" @click="panel = null">
          Close
        </AppButton>
      </div>
    </form>

    <div v-else-if="panel === 'discard' && discarding" class="flex flex-col gap-1.5 rounded-md border border-line bg-app px-3 py-2" data-testid="discard-panel">
      <p class="text-fg">
        Discard this work?
      </p>
      <ul class="flex list-disc flex-col gap-1 pl-4 text-fg-soft">
        <li v-if="discarding.branchIsKontors">
          The branch <code class="break-all font-mono">{{ discarding.branch }}</code> goes, with {{ commitCount(discarding) ?? 'all its commits' }}.
        </li>
        <li v-else>
          The branch <code class="break-all font-mono">{{ discarding.branch }}</code> existed before the task, so it stays, with {{ commitCount(discarding) ?? 'all its commits' }}.
        </li>
        <li v-if="discarding.hasWorktree">
          The worktree goes, with {{ plural(discarding.dirtyCount, 'uncommitted file') + (discarding.dirtyCount ? ':' : '') }}
          <ul v-if="discarding.dirtyCount" class="max-h-24 overflow-y-auto font-mono text-fg-mute">
            <li v-for="path in discarding.dirty" :key="path" class="break-all">
              {{ path }}
            </li>
            <li v-if="discarding.dirtyCount > discarding.dirty.length">
              and {{ discarding.dirtyCount - discarding.dirty.length }} more
            </li>
          </ul>
        </li>
        <li>Kontor keeps a recovery copy of the commits{{ discarding.hasWorktree ? ' and the uncommitted files' : '' }}.</li>
        <li v-if="!discarding.hasWorktree && task?.worktreePath" class="text-warning-text">
          The worktree folder is missing, so uncommitted files in it are not in the copy.
        </li>
        <li v-if="discarding.hasWorktree" class="text-warning-text">
          Not in the copy: ignored files such as .env or build output. They are lost.
        </li>
        <li v-if="task?.draftPrUrl">
          <a :href="task.draftPrUrl" target="_blank" rel="noopener" class="text-info-text underline">Pull request #{{ task.draftPrNumber }}</a> and its branch on GitHub stay.
        </li>
      </ul>
      <div class="flex gap-2">
        <AppButton size="sm" variant="danger" :disabled="!!running" @click="discard">
          Discard this work
        </AppButton>
        <AppButton ref="keepButton" size="sm" variant="secondary" :disabled="!!running" @click="closeDiscard">
          Keep it
        </AppButton>
      </div>
    </div>

    <div v-if="mergeable || approval" class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-app px-3 py-2" data-testid="pr-merge">
      <div class="flex min-w-0 flex-1 flex-col gap-1 text-fg-soft" :role="approval ? 'status' : undefined">
        <template v-if="approval">
          <p v-if="!approval.stopped" class="text-fg">
            You approved the merge into {{ approval.base }}. Kontor merges commit <span class="font-mono">{{ approval.headSha.slice(0, 7) }}</span> once all checks are green.
          </p>
          <p v-if="approval.note" class="break-words" :class="approval.stopped ? 'text-warning-text' : 'text-fg-mute'">
            {{ approval.note }}
          </p>
        </template>
        <p v-else-if="mergeable!.state === 'draft'">
          Pull request #{{ mergeable!.number }} is a draft. Mark it as ready for review on GitHub, then you can approve its merge here.
        </p>
        <p v-else>
          Kontor can merge pull request #{{ mergeable!.number }} into {{ mergeable!.base }} on GitHub once all checks are green.
        </p>
      </div>
      <template v-if="!unpaired">
        <AppButton v-if="mergeable?.state === 'open' && (!approval || approval.stopped)" size="sm" variant="outline" :disabled="!!running || !changes" @click="decideMerge(true)">
          {{ approval ? 'Approve again' : 'Approve merge' }}
        </AppButton>
        <AppButton v-if="approval" size="sm" variant="ghost" :disabled="!!running" @click="decideMerge(false)">
          Withdraw
        </AppButton>
      </template>
    </div>

    <p v-if="running" role="status" class="animate-pulse text-fg-soft">
      {{ PROGRESS[running] }}
    </p>

    <div v-if="loadError" role="alert" class="flex flex-wrap items-center gap-2 text-danger-text">
      Could not check what can be done with this work: {{ loadError }}
      <AppButton size="sm" variant="outline" @click="refresh">
        Try again
      </AppButton>
    </div>
    <p v-else-if="!changes" class="text-fg-mute">
      Checking what can be done with this work…
    </p>

    <!-- A narrow dialog has no room for both, so an open panel stands in for the actions. -->
    <div v-if="actions" class="flex flex-col gap-2.5" :class="panel && 'max-sm:hidden'">
      <PairingHint v-if="unpaired" neutral instead="Only a paired browser may merge, open a pull request or discard." />
      <div v-if="offered.length" class="flex flex-wrap justify-end gap-2">
        <AppButton
          v-if="offered.includes('discard')"
          ref="discardButton"
          variant="outline"
          :disabled="!!running || !actions.discard.enabled"
          :aria-describedby="describedBy('discard')"
          :aria-expanded="panel === 'discard'"
          @click="panel === 'discard' ? closeDiscard() : openDiscard()"
        >
          {{ LABELS.discard }}
        </AppButton>
        <AppButton
          v-if="offered.includes('followUp')"
          :disabled="!!running || !actions.followUp.enabled"
          :aria-describedby="describedBy('followUp')"
          :aria-expanded="panel === 'followUp'"
          @click="panel === 'followUp' ? panel = null : openRequest()"
        >
          {{ LABELS.followUp }}
        </AppButton>
        <template v-if="offered.includes('merge')">
          <AppButton
            :disabled="!!running || !actions.pullRequest.enabled"
            :aria-describedby="describedBy('pullRequest')"
            @click="openPullRequest"
          >
            {{ LABELS.pullRequest }}
          </AppButton>
          <AppButton
            :variant="panel ? 'secondary' : 'primary'"
            class="max-w-full"
            :disabled="!!running || !actions.merge.enabled"
            :aria-describedby="describedBy('merge')"
            @click="merge"
          >
            <span class="truncate">{{ LABELS.merge }}</span>
          </AppButton>
        </template>
      </div>
      <div v-if="needsCommit" class="flex justify-end">
        <AppButton size="sm" variant="outline" :disabled="!!running" @click="openRequest(COMMIT_REQUEST)">
          Ask the agent to commit the {{ plural(changes!.dirtyCount, 'uncommitted file') }}
        </AppButton>
      </div>
      <p v-for="r in reasons" :id="r.id" :key="r.id" class="text-right text-fg-mute" data-testid="action-reason">
        {{ r.names.map(name => LABELS[name].replace('…', '')).join(', ') }}: {{ r.reason }}
      </p>
    </div>
  </section>
</template>
