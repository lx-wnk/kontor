<script setup lang="ts">
import type { IntakeRule, IntakeRuleInput, IntakeSource } from '@/features/settings/composables/useIntake'
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { usePairing } from '@/composables/usePairing'
import { useProjects } from '@/composables/useProjects'
import { deleteIntakeRule, fetchIntake, saveIntakeRule } from '@/features/settings/composables/useIntake'
import { errorMessage } from '@/utils/errorMessage'
import { formatDateTime } from '@/utils/format'
import { staleProjectLabel } from '@/utils/spawnerLabel'

const { projects } = useProjects()
const { paired } = usePairing()
const rules = ref<IntakeRule[] | null>(null)
const sources = ref<IntakeSource[]>([])
const error = ref('')
const busy = ref(false)
const confirmRemoveId = ref('')

/** The open form: `null` is closed, `id` is empty for a new rule. */
const form = ref<IntakeRuleInput & { id: string } | null>(null)
const formEl = ref<HTMLFormElement | null>(null)

async function refetch() {
  try {
    ({ rules: rules.value, sources: sources.value } = await fetchIntake())
    error.value = ''
  }
  catch (e) {
    error.value = errorMessage(e, 'Failed to load the rules')
  }
}
onMounted(refetch)

// A new rule is checked at once, but a mail server takes some seconds to start.
const timer = setInterval(() => {
  if (!busy.value && !error.value && rules.value?.some(r => r.enabled && !r.checkedAt))
    void refetch()
}, 5000)
onUnmounted(() => clearInterval(timer))

function open(r?: IntakeRule) {
  form.value = r
    ? { ...inputOf(r), id: r.id }
    : { id: '', enabled: true, kind: sources.value[0].kind, sourceId: sources.value[0].id, projectId: '', account: '', folder: '', from: '', subject: '', everyone: false, jiraProject: '' }
  error.value = ''
  confirmRemoveId.value = ''
  void nextTick(() => formEl.value?.querySelector<HTMLElement>('button, input')?.focus())
}

function inputOf(r: IntakeRule): IntakeRuleInput {
  const { id: _id, checkedAt: _checkedAt, error: _error, waiting: _waiting, ...input } = r
  return input
}

async function run(action: () => Promise<void>, failure: string) {
  busy.value = true
  error.value = ''
  try {
    await action()
    form.value = null
    confirmRemoveId.value = ''
    await refetch()
  }
  catch (e) {
    error.value = errorMessage(e, failure)
  }
  finally {
    busy.value = false
  }
}

function save() {
  const { id, ...input } = form.value!
  return run(() => saveIntakeRule(input, id || undefined), 'Failed to save the rule')
}

function toggle(r: IntakeRule) {
  return run(() => saveIntakeRule({ ...inputOf(r), enabled: !r.enabled }, r.id), 'Failed to change the rule')
}

const projectOptions = computed(() => {
  const allowed = sources.value.find(s => s.id === form.value?.sourceId)?.allowedProjects ?? []
  return projects.value.filter(p => !allowed.length || allowed.includes(p.id)).map(p => ({ value: p.id, label: p.name }))
})

const source = computed({
  get: () => form.value?.sourceId ?? '',
  set: (id) => {
    const picked = sources.value.find(s => s.id === id)
    if (!form.value || !picked)
      return
    form.value.sourceId = id
    form.value.kind = picked.kind
    if (!projectOptions.value.some(p => p.value === form.value!.projectId))
      form.value.projectId = ''
  },
})

const sourceOptions = computed(() => sources.value.map(s => ({ value: s.id, label: `${s.kind === 'mail' ? 'Mailbox' : 'Jira'}: ${s.name}` })))

function projectName(id: string) {
  return projects.value.find(p => p.id === id)?.name ?? staleProjectLabel(id)
}

function titleOf(r: IntakeRule) {
  const name = sources.value.find(s => s.id === r.sourceId)?.name ?? 'Removed connection'
  return `${name} → ${projectName(r.projectId)}`
}

function filterOf(r: IntakeRule) {
  if (r.kind === 'jira')
    return [r.everyone ? 'Every new ticket' : 'Tickets newly assigned to you', r.jiraProject && `in ${r.jiraProject}`].filter(Boolean).join(' ')
  return [`New mails in ${r.folder}`, r.account && `of ${r.account}`, r.from && `from “${r.from}”`, r.subject && `with “${r.subject}” in the subject`].filter(Boolean).join(' ')
}

function statusOf(r: IntakeRule) {
  if (!r.enabled)
    return 'Paused'
  if (r.waiting)
    return 'Waiting: 25 of its tasks are still in the backlog. Start or cancel some, then it goes on.'
  return r.checkedAt ? `Last checked ${formatDateTime(r.checkedAt)}` : 'First check is running…'
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="intake-rules">
    <p class="text-xs text-fg-mute">
      A rule turns new mails or Jira tickets into tasks in the backlog. It looks every five minutes and takes only what arrives after you saved it.
      No task starts by itself: read what the sender wrote, then start it. Agents of such a task ask for every permission until you change that in its details.
    </p>

    <p v-if="error" class="k-field__error" role="alert">
      {{ error }}
    </p>
    <p v-else-if="!rules" class="text-fg-mute text-sm" role="status">
      Loading…
    </p>
    <template v-if="rules">
      <p v-if="!sources.length" class="text-fg-mute text-sm" data-testid="intake-no-source">
        Add a mailbox under Applications or a Jira connection under Tracker first.
      </p>
      <p v-else-if="!rules.length && !form" class="text-fg-mute text-sm">
        No rule yet.
      </p>
      <PairingHint v-if="paired === false && sources.length" neutral instead="Only a paired browser can add or change a rule." />
    </template>

    <ul v-if="rules?.length" class="flex flex-col gap-2">
      <li v-for="r in rules" :key="r.id" class="set-row" data-testid="intake-rule">
        <div class="set-row__text">
          <span class="k-field__label">{{ titleOf(r) }}</span>
          <span class="k-field__hint">{{ filterOf(r) }}</span>
          <span v-if="r.enabled && r.error" class="k-field__error">{{ r.error }}</span>
          <span v-else class="k-field__hint">{{ statusOf(r) }}</span>
        </div>
        <div class="flex gap-2">
          <template v-if="confirmRemoveId === r.id">
            <AppButton size="sm" variant="danger" :disabled="busy" :aria-label="`Remove the rule ${titleOf(r)} for good`" data-testid="intake-remove-confirm" @click="run(() => deleteIntakeRule(r.id), 'Failed to remove the rule')">
              Remove for good
            </AppButton>
            <AppButton size="sm" :disabled="busy" @click="confirmRemoveId = ''">
              Keep
            </AppButton>
          </template>
          <template v-else>
            <AppButton size="sm" :disabled="busy || paired === false" :aria-label="`${r.enabled ? 'Pause' : 'Resume'} ${titleOf(r)}`" data-testid="intake-toggle" @click="toggle(r)">
              {{ r.enabled ? 'Pause' : 'Resume' }}
            </AppButton>
            <AppButton size="sm" :disabled="busy || paired === false" :aria-label="`Edit ${titleOf(r)}`" data-testid="intake-edit" @click="open(r)">
              Edit
            </AppButton>
            <AppButton size="sm" :disabled="busy" :aria-label="`Remove ${titleOf(r)}`" data-testid="intake-remove" @click="confirmRemoveId = r.id">
              Remove
            </AppButton>
          </template>
        </div>
      </li>
    </ul>

    <form v-if="form" ref="formEl" class="flex flex-col gap-2 max-w-md" data-testid="intake-form" @submit.prevent="save">
      <label class="k-field__label" for="intake-source">From</label>
      <AppSelect id="intake-source" v-model="source" :options="sourceOptions" class="w-full" />
      <label class="k-field__label" for="intake-project">Project of the new tasks</label>
      <AppSelect id="intake-project" v-model="form.projectId" :options="projectOptions" placeholder="Choose a project" class="w-full" />

      <template v-if="form.kind === 'mail'">
        <label class="k-field__label" for="intake-folder">Folder</label>
        <input id="intake-folder" v-model="form.folder" type="text" maxlength="200" autocomplete="off" class="k-input" placeholder="INBOX" aria-describedby="intake-folder-h">
        <span id="intake-folder-h" class="k-field__hint">A folder of its own, which you or your mail program sorts mails into, keeps newsletters out.</span>
        <label class="k-field__label" for="intake-from">Sender contains</label>
        <input id="intake-from" v-model="form.from" type="text" maxlength="200" autocomplete="off" class="k-input" placeholder="@customer.example" aria-describedby="intake-from-h">
        <span id="intake-from-h" class="k-field__hint">Part of the address. Empty takes every sender. An address can be forged, so this is a filter and no proof.</span>
        <label class="k-field__label" for="intake-subject">Subject contains</label>
        <input id="intake-subject" v-model="form.subject" type="text" maxlength="200" autocomplete="off" class="k-input">
        <label class="k-field__label" for="intake-account">Account</label>
        <input id="intake-account" v-model="form.account" type="text" maxlength="200" autocomplete="off" class="k-input" aria-describedby="intake-account-h">
        <span id="intake-account-h" class="k-field__hint">Its name in the mail server. Only needed when the mailbox has several.</span>
      </template>
      <template v-else>
        <label class="k-field__label" for="intake-jira-project">Jira project</label>
        <input id="intake-jira-project" v-model="form.jiraProject" type="text" maxlength="200" autocomplete="off" spellcheck="false" class="k-input" placeholder="ABC" aria-describedby="intake-jira-project-h">
        <span id="intake-jira-project-h" class="k-field__hint">Its key. Empty takes every project.</span>
        <label class="flex items-center gap-2 text-sm text-fg">
          <input v-model="form.everyone" type="checkbox" data-testid="intake-everyone">
          Also tickets that are not assigned to me
        </label>
      </template>

      <p v-if="form.id" class="k-field__hint">
        Saving starts the rule over: what arrived before is not looked at again.
      </p>
      <div class="flex gap-2 mt-1">
        <AppButton type="submit" size="sm" variant="primary" :disabled="busy || !form.projectId" data-testid="intake-save">
          {{ busy ? 'Saving…' : 'Save rule' }}
        </AppButton>
        <AppButton size="sm" :disabled="busy" @click="form = null">
          Cancel
        </AppButton>
      </div>
    </form>
    <AppButton v-else-if="rules && sources.length" size="sm" class="self-start" :disabled="busy || paired === false" data-testid="intake-add" @click="open()">
      Add rule
    </AppButton>
  </div>
</template>
