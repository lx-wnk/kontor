<script setup lang="ts">
import type { JiraConnection, JiraConnectionInput } from '@/features/settings/composables/useJiraConnections'
import { computed, nextTick, onMounted, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useProjects } from '@/composables/useProjects'
import { deleteJiraConnection, fetchJiraConnections, saveJiraConnection } from '@/features/settings/composables/useJiraConnections'
import { errorMessage } from '@/utils/errorMessage'
import { staleProjectLabel } from '@/utils/spawnerLabel'

const { projects } = useProjects()
const connections = ref<JiraConnection[] | null>(null)
const error = ref('')
const busy = ref(false)
const confirmRemoveId = ref('')

/** The open form: `null` is closed, `id` is empty for a new connection. */
const form = ref<JiraConnectionInput & { id: string } | null>(null)
const nameInput = ref<HTMLInputElement | null>(null)

async function refetch() {
  try {
    connections.value = await fetchJiraConnections()
    error.value = ''
  }
  catch (e) {
    error.value = errorMessage(e, 'Failed to load the Jira connections')
  }
}
onMounted(refetch)

function open(c?: JiraConnection) {
  form.value = c
    ? { ...c, allowedProjects: [...c.allowedProjects], token: '' }
    : { id: '', name: '', baseUrl: '', email: '', token: '', allowedProjects: [], startStatus: '', doneStatus: '' }
  error.value = ''
  confirmRemoveId.value = ''
  void nextTick(() => nameInput.value?.focus())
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
  return run(() => saveJiraConnection(input, id || undefined), 'Failed to save the Jira connection')
}

function remove(id: string) {
  return run(() => deleteJiraConnection(id), 'Failed to remove the Jira connection')
}

function projectName(id: string) {
  return projects.value.find(p => p.id === id)?.name ?? staleProjectLabel(id)
}

function usedBy(c: JiraConnection) {
  return c.allowedProjects.length ? c.allowedProjects.map(projectName).join(', ') : 'every project'
}

/** What can be ticked, then what is stored and gone. */
const projectOptions = computed(() => {
  const stored = connections.value?.find(c => c.id === form.value?.id)?.allowedProjects ?? []
  return [...new Set([...projects.value.map(p => p.id), ...stored])].map(id => ({ id, label: projectName(id) }))
})
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="jira-connections">
    <div>
      <h4 class="text-sm font-semibold text-fg-soft">
        Jira connections
      </h4>
      <p class="text-xs text-fg-mute">
        One for each Jira site or account. A pasted link uses the connection of its site; for a key such as KEY-123 Kontor asks when several fit.
      </p>
    </div>

    <p v-if="error" class="k-field__error" role="alert">
      {{ error }}
    </p>
    <p v-else-if="!connections" class="text-fg-mute text-sm" role="status">
      Loading…
    </p>
    <p v-if="connections && !connections.length && !form" class="text-fg-mute text-sm" data-testid="jira-empty">
      No Jira connection yet.
    </p>

    <ul v-if="connections?.length" class="flex flex-col gap-2">
      <li v-for="c in connections" :key="c.id" class="set-row" data-testid="jira-connection">
        <div class="set-row__text">
          <span class="k-field__label">{{ c.name }}</span>
          <span class="k-field__hint">{{ c.baseUrl }} · {{ c.email }} · for {{ usedBy(c) }}</span>
        </div>
        <div class="flex gap-2">
          <template v-if="confirmRemoveId === c.id">
            <AppButton size="sm" variant="danger" :disabled="busy" :aria-label="`Remove ${c.name} for good`" data-testid="jira-remove-confirm" @click="remove(c.id)">
              Remove for good
            </AppButton>
            <AppButton size="sm" :disabled="busy" @click="confirmRemoveId = ''">
              Keep
            </AppButton>
          </template>
          <template v-else>
            <AppButton size="sm" :disabled="busy" :aria-label="`Edit ${c.name}`" data-testid="jira-edit" @click="open(c)">
              Edit
            </AppButton>
            <AppButton size="sm" :disabled="busy" :aria-label="`Remove ${c.name}`" data-testid="jira-remove" @click="confirmRemoveId = c.id">
              Remove
            </AppButton>
          </template>
        </div>
      </li>
    </ul>

    <form v-if="form" class="flex flex-col gap-2 max-w-md" data-testid="jira-form" @submit.prevent="save">
      <label class="k-field__label" for="jira-name">Name</label>
      <input id="jira-name" ref="nameInput" v-model="form.name" type="text" required maxlength="80" autocomplete="off" class="k-input" placeholder="Work">
      <label class="k-field__label" for="jira-url">Address</label>
      <input id="jira-url" v-model="form.baseUrl" type="url" required autocomplete="off" spellcheck="false" class="k-input" placeholder="https://yourorg.atlassian.net">
      <label class="k-field__label" for="jira-email">Account email</label>
      <input id="jira-email" v-model="form.email" type="email" required autocomplete="off" class="k-input">
      <label class="k-field__label" for="jira-token">API token</label>
      <input id="jira-token" v-model="form.token" type="password" :required="!form.id" autocomplete="off" class="k-input" aria-describedby="jira-token-h">
      <span id="jira-token-h" class="k-field__hint">
        {{ form.id ? 'Leave empty to keep the stored token. A new address needs the token again.' : 'Stored encrypted and not shown again.' }}
      </span>
      <label class="k-field__label" for="jira-start">Status when Kontor starts</label>
      <input id="jira-start" v-model="form.startStatus" type="text" maxlength="80" autocomplete="off" class="k-input" placeholder="In Progress" aria-describedby="jira-status-h">
      <label class="k-field__label" for="jira-done">Status after the merge</label>
      <input id="jira-done" v-model="form.doneStatus" type="text" maxlength="80" autocomplete="off" class="k-input" placeholder="Done" aria-describedby="jira-status-h">
      <span id="jira-status-h" class="k-field__hint">
        Only for projects that change the status of their tickets. Leave empty to take the one status that fits; needed when Jira offers several, such as Done and Won't do.
      </span>
      <fieldset v-if="projectOptions.length" class="flex flex-col gap-2 mt-1">
        <legend class="k-field__label">
          Allowed projects
        </legend>
        <p class="k-field__hint">
          Only tasks of the projects ticked here can use this connection. None ticked means every task.
        </p>
        <label v-for="p in projectOptions" :key="p.id" class="flex items-center gap-2 text-sm text-fg">
          <input v-model="form.allowedProjects" type="checkbox" :value="p.id">
          {{ p.label }}
        </label>
      </fieldset>
      <div class="flex gap-2 mt-1">
        <AppButton type="submit" size="sm" variant="primary" :disabled="busy" data-testid="jira-save">
          {{ busy ? 'Saving…' : 'Save connection' }}
        </AppButton>
        <AppButton size="sm" :disabled="busy" @click="form = null">
          Cancel
        </AppButton>
      </div>
    </form>
    <AppButton v-else-if="connections" size="sm" class="self-start" :disabled="busy" data-testid="jira-add" @click="open()">
      Add Jira connection
    </AppButton>
  </div>
</template>
