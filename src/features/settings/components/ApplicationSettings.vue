<script setup lang="ts">
import type { ApplicationEntry, ApplicationView } from '@/features/settings/composables/useApplications'
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { usePairing } from '@/composables/usePairing'
import { useProjects } from '@/composables/useProjects'
import { useSpawners } from '@/composables/useSpawners'
import { useApplications } from '@/features/settings/composables/useApplications'
import { formatDateTime } from '@/utils/format'
import { staleProjectLabel, staleSpawnerLabel } from '@/utils/spawnerLabel'

const { applications, loading, error, drift, setupSessions, fetchApplications, setAttachAll, setRequiredEnv, setSecret, deleteSecret, refreshCatalogue, createApplication, deleteApplication, setEntry, setExport, setAllowedSpawners, setAllowedProjects, fetchDrift, importApplication, startSetup, stopSetup, fetchAccountNames, subscribe, unsubscribe } = useApplications()
const { paired } = usePairing()
const { spawners } = useSpawners()
const { projects } = useProjects()
const actionError = ref<string | null>(null)
const drafts = reactive<Record<string, string>>({})
const requiredEnvDrafts = reactive<Record<string, string>>({})
const setupAccountNames = reactive<Record<string, string[]>>({})
const setupAccountError = reactive<Record<string, string | null>>({})
const setupSecretDrafts = reactive<Record<string, string>>({})
const manualAccountDrafts = reactive<Record<string, { name: string, value: string }>>({})

onMounted(() => {
  void fetchApplications()
  void fetchDrift()
  subscribe()
})

onUnmounted(() => {
  unsubscribe()
})

type PanelState = 'loading' | 'error' | 'empty' | 'rows'
const panelState = computed<PanelState>(() => {
  if (loading.value)
    return 'loading'
  if (error.value)
    return 'error'
  return applications.value.length ? 'rows' : 'empty'
})

const IMAP_PRESET = 'imap-mcp-server'

const claudeSpawners = computed(() => spawners.value.filter(s => s.adapterType === 'claude'))

function spawnerOptionLabel(s: { name: string, env: Record<string, string> }) {
  return `${s.name} (${s.env.CLAUDE_CONFIG_DIR ?? '~/.claude'})`
}

type LimitKind = 'spawner' | 'project'

const LIMITS = {
  spawner: { legend: 'Allowed spawners', hint: 'Only the spawners ticked here may attach this application. None ticked means any spawner.', stale: staleSpawnerLabel, save: setAllowedSpawners },
  project: { legend: 'Allowed projects', hint: 'Only tasks of the projects ticked here may use this application. None ticked means any task, also one without a project.', stale: staleProjectLabel, save: setAllowedProjects },
}

function allowedIds(app: ApplicationView, kind: LimitKind) {
  return kind === 'spawner' ? app.allowedSpawners : app.allowedProjects
}

function limited(app: ApplicationView) {
  return app.allowedSpawners.length > 0 || app.allowedProjects.length > 0
}

/** What can be ticked, then what is ticked and gone. */
function limitOptions(app: ApplicationView, kind: LimitKind) {
  const options = kind === 'spawner'
    ? claudeSpawners.value.map(s => ({ id: s.id, label: spawnerOptionLabel(s) }))
    : projects.value.map(p => ({ id: p.id, label: p.name }))
  const gone = allowedIds(app, kind).filter(id => !options.some(o => o.id === id))
  return [...options, ...gone.map(id => ({ id, label: LIMITS[kind].stale(id) }))]
}

const limitPatchPending = reactive<Record<string, boolean>>({})

function limitsLocked(app: ApplicationView) {
  return app.exportToClaude || !!limitPatchPending[app.resourceId]
}

async function toggleLimit(app: ApplicationView, kind: LimitKind, id: string, input: HTMLInputElement) {
  const allowed = allowedIds(app, kind)
  const ids = input.checked ? [...allowed, id] : allowed.filter(x => x !== id)
  limitPatchPending[app.resourceId] = true
  try {
    await run(() => LIMITS[kind].save(app.resourceId, ids))
  }
  finally {
    limitPatchPending[app.resourceId] = false
  }
  // A failed PATCH leaves the store unchanged, so Vue never re-patches the checked property.
  const stored = applications.value.find(a => a.resourceId === app.resourceId)
  input.checked = !!stored && allowedIds(stored, kind).includes(id)
}

function exportUnavailable(app: ApplicationView) {
  return app.isolatedHome && !app.exportToClaude
}

function exportDescribedBy(app: ApplicationView) {
  const ids = [
    limited(app) ? `application-export-hint-${app.resourceId}` : '',
    exportUnavailable(app) ? `application-export-isolated-hint-${app.resourceId}` : '',
  ].filter(Boolean)
  return ids.length ? ids.join(' ') : undefined
}

function isSet(app: ApplicationView, envName: string) {
  return app.secrets.some(s => s.envName === envName)
}

function draftKey(app: ApplicationView, envName: string) {
  return `${app.resourceId}-${envName}`
}

async function run(action: () => Promise<void>) {
  actionError.value = null
  try {
    await action()
  }
  catch (e) {
    actionError.value = (e as Error).message
  }
}

async function saveSecret(app: ApplicationView, envName: string) {
  const key = draftKey(app, envName)
  const value = drafts[key]
  if (!value)
    return
  await run(() => setSecret(app.resourceId, envName, value))
  drafts[key] = ''
}

function setupDraftKey(resourceId: string, name: string) {
  return `${resourceId}-${name}`
}

async function handleSetupDone(app: ApplicationView) {
  await run(() => stopSetup(app.resourceId))
  setupAccountError[app.resourceId] = null
  setupAccountNames[app.resourceId] = []
  try {
    setupAccountNames[app.resourceId] = await fetchAccountNames(app.resourceId)
  }
  catch (e) {
    setupAccountError[app.resourceId] = (e as Error).message
    manualAccountDrafts[app.resourceId] = { name: '', value: '' }
  }
}

async function saveSetupSecret(app: ApplicationView, name: string) {
  const key = setupDraftKey(app.resourceId, name)
  const value = setupSecretDrafts[key]
  if (!value)
    return
  await run(() => setSecret(app.resourceId, name, value))
  setupSecretDrafts[key] = ''
}

async function saveManualAccount(app: ApplicationView) {
  const draft = manualAccountDrafts[app.resourceId]
  if (!draft?.name || !draft.value)
    return
  await run(() => setSecret(app.resourceId, draft.name, draft.value))
  manualAccountDrafts[app.resourceId] = { name: '', value: '' }
}

const ENV_NAME_RE = /^[A-Z_][A-Z0-9_]*$/

async function addRequiredEnv(app: ApplicationView) {
  const name = (requiredEnvDrafts[app.resourceId] ?? '').trim()
  if (!name)
    return
  if (!ENV_NAME_RE.test(name)) {
    actionError.value = `${name} is not an environment variable name`
    return
  }
  if (app.requiredEnv.includes(name))
    return
  await run(() => setRequiredEnv(app.resourceId, [...app.requiredEnv, name]))
  requiredEnvDrafts[app.resourceId] = ''
}

async function removeRequiredEnv(app: ApplicationView, envName: string) {
  await run(() => setRequiredEnv(app.resourceId, app.requiredEnv.filter(n => n !== envName)))
}

const WHITESPACE_RE = /\s+/

function parseArgs(text: string): string[] {
  return text.trim().split(WHITESPACE_RE).filter(Boolean)
}

function parseEnv(text: string): Record<string, string> | null {
  const env: Record<string, string> = {}
  const lines = text.split('\n').map(l => l.trim()).filter(Boolean)
  for (const line of lines) {
    const eq = line.indexOf('=')
    if (eq <= 0)
      return null
    const key = line.slice(0, eq).trim()
    if (!ENV_NAME_RE.test(key))
      return null
    env[key] = line.slice(eq + 1).trim()
  }
  return env
}

const showAddForm = ref(false)
const newApp = reactive({ name: '', command: '', args: '', env: '' })

function resetNewApp() {
  newApp.name = ''
  newApp.command = ''
  newApp.args = ''
  newApp.env = ''
}

async function submitCreate() {
  const env = parseEnv(newApp.env)
  if (env === null) {
    actionError.value = 'Environment must be KEY=value, one per line'
    return
  }
  await run(async () => {
    await createApplication({ name: newApp.name.trim(), command: newApp.command.trim(), args: parseArgs(newApp.args), env })
    showAddForm.value = false
    resetNewApp()
  })
}

const connectingMailbox = ref(false)

/** Adds the mail server under a free name and starts its setup, whose page takes the account. */
async function connectMailbox() {
  connectingMailbox.value = true
  await run(async () => {
    let name = 'mail'
    for (let n = 2; appByName(name); n++)
      name = `mail-${n}`
    // The version of the server's preset (presets/imap-mcp-server.json), whose setup this starts.
    await createApplication({ name, command: 'npx', args: ['-y', `${IMAP_PRESET}@2.0.0`], env: {} })
    const app = appByName(name)
    if (app)
      await startSetup(app.resourceId)
  })
  connectingMailbox.value = false
}

const editingId = ref<string | null>(null)
const editDrafts = reactive<Record<string, { command: string, args: string, env: string }>>({})

function entryToDraft(app: ApplicationView) {
  return {
    command: app.entry.command ?? '',
    args: (app.entry.args ?? []).join(' '),
    env: Object.entries(app.entry.env ?? {}).map(([k, v]) => `${k}=${v}`).join('\n'),
  }
}

function startEdit(app: ApplicationView) {
  editDrafts[app.resourceId] = entryToDraft(app)
  editingId.value = app.resourceId
}

async function submitEdit(app: ApplicationView) {
  const draft = editDrafts[app.resourceId]
  const env = parseEnv(draft.env)
  if (env === null) {
    actionError.value = 'Environment must be KEY=value, one per line'
    return
  }
  const entry: ApplicationEntry = { command: draft.command.trim(), args: parseArgs(draft.args), env }
  await run(async () => {
    await setEntry(app.resourceId, entry)
    editingId.value = null
  })
}

const confirmRemoveId = ref<string | null>(null)

async function handleRemove(app: ApplicationView) {
  await run(() => deleteApplication(app.resourceId))
  confirmRemoveId.value = null
}

function appByName(name: string): ApplicationView | undefined {
  return applications.value.find(a => a.serverName === name)
}

async function takeFileVersion(name: string) {
  const app = appByName(name)
  if (!app)
    return
  await run(async () => {
    await setExport(app.resourceId, false)
    await fetchDrift()
  })
}

async function writeAppVersion(name: string) {
  const app = appByName(name)
  if (!app)
    return
  await run(async () => {
    await setExport(app.resourceId, true)
    await fetchDrift()
  })
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        Applications
      </h3>
      <p class="text-sm text-fg-mute">
        MCP servers added here. A routine attaches the ones its tasks may use; tools run without asking only where a grant allows them.
      </p>
    </div>

    <p v-if="actionError" class="text-sm text-danger-text" role="alert">
      {{ actionError }}
    </p>

    <div v-if="drift.found.length || drift.changed.length" class="flex flex-col gap-2">
      <div
        v-for="name in drift.found"
        :key="`found-${name}`"
        role="alert"
        class="rounded border border-warning-line bg-warning-soft text-warning-text px-3 py-2 text-xs flex items-center justify-between gap-3"
        :data-testid="`application-drift-found-${name}`"
      >
        <span>Found {{ name }} — import?</span>
        <AppButton variant="primary" size="sm" @click="run(() => importApplication(name))">
          Import
        </AppButton>
      </div>
      <div
        v-for="name in drift.changed"
        :key="`changed-${name}`"
        role="alert"
        class="rounded border border-warning-line bg-warning-soft text-warning-text px-3 py-2 text-xs flex items-center justify-between gap-3"
        :data-testid="`application-drift-changed-${name}`"
      >
        <span>Changed outside the app — {{ name }}</span>
        <div class="flex items-center gap-2">
          <AppButton variant="secondary" size="sm" title="Stop mirroring, so the edit in Claude's config stays" @click="run(() => takeFileVersion(name))">
            Take the change
          </AppButton>
          <AppButton variant="primary" size="sm" title="Overwrite the edit with the definition stored here" @click="run(() => writeAppVersion(name))">
            Write the app's version back
          </AppButton>
        </div>
      </div>
    </div>

    <PairingHint v-if="paired === false && applications.some(a => !a.attachAll)" neutral instead="Only a paired browser can attach an application to every run." />

    <p v-if="panelState === 'loading'" class="text-sm text-fg-mute" aria-live="polite">
      Loading applications…
    </p>
    <p v-else-if="panelState === 'error'" class="text-sm text-danger-text" role="alert">
      {{ error }}
    </p>
    <p v-else-if="panelState === 'empty'" data-testid="applications-empty" class="text-sm text-fg-mute">
      No MCP servers added yet. Add one below.
    </p>

    <section
      v-for="app in applications"
      v-else
      :key="app.resourceId"
      class="rounded-lg border border-line p-4 flex flex-col gap-3"
      :data-testid="`application-${app.resourceId}`"
    >
      <div class="flex items-center justify-between gap-3">
        <h4 class="font-semibold text-fg">
          {{ app.serverName }}
        </h4>
        <div class="flex items-center gap-3">
          <label class="flex items-center gap-2 text-sm text-fg-mute">
            <input
              type="checkbox"
              :checked="app.attachAll"
              :disabled="!paired && !app.attachAll"
              :data-testid="`application-attach-all-${app.resourceId}`"
              @change="run(() => setAttachAll(app.resourceId, ($event.target as HTMLInputElement).checked))"
            >
            Attach to every run
          </label>
          <label class="flex items-center gap-2 text-sm text-fg-mute">
            Export to Claude Code
            <button
              type="button"
              role="switch"
              :aria-checked="app.exportToClaude"
              :aria-label="`Export ${app.serverName} to Claude Code`"
              :disabled="limited(app) || exportUnavailable(app)"
              :aria-describedby="exportDescribedBy(app)"
              :data-testid="`application-export-${app.resourceId}`"
              class="relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:ring-offset-2 dark:focus-visible:ring-offset-slate-900 disabled:cursor-not-allowed"
              :class="app.exportToClaude ? 'bg-accent' : 'bg-line-strong'"
              @click="run(() => setExport(app.resourceId, !app.exportToClaude))"
            >
              <span
                class="pointer-events-none inline-block h-4 w-4 rounded-full bg-white shadow transform transition-transform"
                :class="app.exportToClaude ? 'translate-x-5' : 'translate-x-0'"
              />
            </button>
          </label>
        </div>
      </div>
      <p v-if="limited(app)" :id="`application-export-hint-${app.resourceId}`" class="text-xs text-fg-mute" :data-testid="`application-export-hint-${app.resourceId}`">
        Export is off while the application is limited to spawners or projects.
      </p>
      <p v-if="exportUnavailable(app)" :id="`application-export-isolated-hint-${app.resourceId}`" class="text-xs text-fg-mute" :data-testid="`application-export-isolated-hint-${app.resourceId}`">
        Export is unavailable for applications with their own home.
      </p>

      <p
        v-if="app.preset === IMAP_PRESET && !app.allowedSpawners.length"
        role="note"
        class="text-xs text-warning-text"
        :data-testid="`application-spawners-warning-${app.resourceId}`"
      >
        Any spawner can read this mailbox.
      </p>

      <template v-for="(limit, kind) in LIMITS" :key="kind">
        <fieldset
          v-if="limitOptions(app, kind).length"
          class="flex flex-col gap-1"
          :disabled="limitsLocked(app)"
          :aria-describedby="app.exportToClaude ? `application-${kind}s-export-hint-${app.resourceId}` : undefined"
          :data-testid="`application-${kind}s-${app.resourceId}`"
        >
          <legend class="text-sm font-medium text-fg">
            {{ limit.legend }}
          </legend>
          <p class="text-xs text-fg-mute">
            {{ limit.hint }}
          </p>
          <p v-if="app.exportToClaude" :id="`application-${kind}s-export-hint-${app.resourceId}`" class="text-xs text-fg-mute" :data-testid="`application-${kind}s-export-hint-${app.resourceId}`">
            Turn export off to limit this application to {{ kind }}s.
          </p>
          <label v-for="o in limitOptions(app, kind)" :key="o.id" class="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              :checked="allowedIds(app, kind).includes(o.id)"
              :disabled="limitsLocked(app)"
              :data-testid="`application-${kind}-${app.resourceId}-${o.id}`"
              @change="toggleLimit(app, kind, o.id, $event.target as HTMLInputElement)"
            >
            {{ o.label }}
          </label>
        </fieldset>
      </template>

      <div class="flex flex-col gap-2">
        <div class="flex items-center justify-between">
          <h5 class="text-sm font-medium text-fg">
            Server definition
          </h5>
          <button
            v-if="editingId !== app.resourceId"
            type="button"
            class="text-sm px-2 py-1 rounded border border-line"
            :data-testid="`application-edit-${app.resourceId}`"
            @click="startEdit(app)"
          >
            Edit
          </button>
        </div>
        <template v-if="editingId === app.resourceId">
          <div>
            <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Command</label>
            <input
              v-model="editDrafts[app.resourceId].command"
              type="text"
              class="border border-line rounded px-2 py-1 bg-raised w-full"
              :data-testid="`application-edit-command-${app.resourceId}`"
            >
          </div>
          <div>
            <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Args</label>
            <input
              v-model="editDrafts[app.resourceId].args"
              type="text"
              class="border border-line rounded px-2 py-1 bg-raised w-full"
              :data-testid="`application-edit-args-${app.resourceId}`"
            >
          </div>
          <div>
            <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Environment</label>
            <textarea
              v-model="editDrafts[app.resourceId].env"
              rows="3"
              class="border border-line rounded px-2 py-1 bg-raised w-full"
              :data-testid="`application-edit-env-${app.resourceId}`"
            />
          </div>
          <div class="flex items-center gap-2">
            <AppButton variant="primary" size="sm" :data-testid="`application-edit-save-${app.resourceId}`" @click="submitEdit(app)">
              Save
            </AppButton>
            <AppButton variant="secondary" size="sm" @click="editingId = null">
              Cancel
            </AppButton>
          </div>
        </template>
        <p v-else class="text-sm text-fg-mute">
          <code>{{ app.entry.command || 'no command set' }} {{ (app.entry.args ?? []).join(' ') }}</code>
        </p>
      </div>

      <div class="flex flex-col gap-2">
        <h5 class="text-sm font-medium text-fg">
          Secrets
        </h5>
        <p v-if="!app.requiredEnv.length" class="text-sm text-fg-mute">
          No secrets declared. Add the environment variable names this server reads its credentials from.
        </p>
        <div v-for="envName in app.requiredEnv" :key="envName" class="flex items-center gap-2 text-sm">
          <code class="min-w-48">{{ envName }}</code>
          <span v-if="isSet(app, envName)" class="text-fg-mute">set</span>
          <span v-else :data-testid="`secret-missing-${envName}`" class="text-danger-text">missing — runs attaching this application will fail</span>
          <input
            v-model="drafts[draftKey(app, envName)]"
            type="password"
            autocomplete="off"
            class="border border-line rounded px-2 py-1 bg-raised"
            :aria-label="`New value for ${envName}`"
            :data-testid="`secret-input-${app.resourceId}-${envName}`"
          >
          <button
            type="button"
            class="px-2 py-1 rounded border border-line"
            :data-testid="`secret-save-${app.resourceId}-${envName}`"
            @click="saveSecret(app, envName)"
          >
            Save
          </button>
          <button
            v-if="isSet(app, envName)"
            type="button"
            class="px-2 py-1 rounded border border-line"
            @click="run(() => deleteSecret(app.resourceId, envName))"
          >
            Remove
          </button>
          <button
            type="button"
            class="px-2 py-1 rounded border border-line"
            :data-testid="`required-env-remove-${app.resourceId}-${envName}`"
            @click="removeRequiredEnv(app, envName)"
          >
            Stop requiring
          </button>
        </div>
        <div class="flex items-center gap-2 text-sm">
          <input
            v-model="requiredEnvDrafts[app.resourceId]"
            type="text"
            placeholder="VARIABLE_NAME"
            class="border border-line rounded px-2 py-1 bg-raised"
            :data-testid="`required-env-input-${app.resourceId}`"
          >
          <button
            type="button"
            class="px-2 py-1 rounded border border-line"
            :data-testid="`required-env-add-${app.resourceId}`"
            @click="addRequiredEnv(app)"
          >
            Add variable
          </button>
        </div>
      </div>

      <div class="flex flex-col gap-2">
        <div class="flex items-center justify-between">
          <h5 class="text-sm font-medium text-fg">
            Setup
          </h5>
          <AppButton
            v-if="!setupSessions[app.resourceId]"
            variant="primary"
            size="sm"
            :data-testid="`application-setup-start-${app.resourceId}`"
            @click="run(() => startSetup(app.resourceId))"
          >
            Set up
          </AppButton>
        </div>

        <div v-if="setupSessions[app.resourceId]" class="flex flex-col gap-2">
          <p class="text-sm text-fg-mute">
            Enter your account on the setup page, which opens in your browser. Then come back and click Done.
          </p>
          <p role="note" :data-testid="`application-setup-warning-${app.resourceId}`" class="text-xs text-danger-text">
            {{ setupSessions[app.resourceId].warning }}
          </p>
          <div class="flex items-center gap-2">
            <a
              :href="setupSessions[app.resourceId].url"
              target="_blank"
              rel="noopener noreferrer"
              :data-testid="`application-setup-open-${app.resourceId}`"
              class="k-btn k-btn--primary k-btn--sm"
            >
              Open setup page
            </a>
            <AppButton
              variant="success"
              size="sm"
              :data-testid="`application-setup-done-${app.resourceId}`"
              @click="handleSetupDone(app)"
            >
              Done
            </AppButton>
          </div>
        </div>

        <div v-if="setupAccountNames[app.resourceId]?.length" class="flex flex-col gap-2">
          <div v-for="name in setupAccountNames[app.resourceId]" :key="name" class="flex items-center gap-2 text-sm">
            <code class="min-w-48">{{ name }}</code>
            <input
              v-model="setupSecretDrafts[setupDraftKey(app.resourceId, name)]"
              type="password"
              autocomplete="off"
              class="border border-line rounded px-2 py-1 bg-raised"
              :aria-label="`New value for ${name}`"
              :data-testid="`application-setup-secret-${name}`"
            >
            <button
              type="button"
              class="px-2 py-1 rounded border border-line"
              :data-testid="`application-setup-secret-save-${name}`"
              @click="saveSetupSecret(app, name)"
            >
              Save
            </button>
          </div>
        </div>

        <div v-if="setupAccountError[app.resourceId]" class="flex flex-col gap-2">
          <p class="text-sm text-danger-text" role="alert">
            {{ setupAccountError[app.resourceId] }}
          </p>
          <div class="flex items-center gap-2 text-sm">
            <input
              v-model="manualAccountDrafts[app.resourceId].name"
              type="text"
              placeholder="ACCOUNT_NAME"
              class="border border-line rounded px-2 py-1 bg-raised"
              :data-testid="`application-setup-account-manual-${app.resourceId}`"
            >
            <input
              v-model="manualAccountDrafts[app.resourceId].value"
              type="password"
              autocomplete="off"
              class="border border-line rounded px-2 py-1 bg-raised"
              :data-testid="`application-setup-account-manual-value-${app.resourceId}`"
            >
            <button
              type="button"
              class="px-2 py-1 rounded border border-line"
              :data-testid="`application-setup-account-manual-save-${app.resourceId}`"
              @click="saveManualAccount(app)"
            >
              Save
            </button>
          </div>
        </div>
      </div>

      <div class="flex flex-col gap-2">
        <div class="flex items-center justify-between">
          <h5 class="text-sm font-medium text-fg">
            Tools
          </h5>
          <button type="button" class="text-sm px-2 py-1 rounded border border-line" @click="run(() => refreshCatalogue(app.resourceId))">
            Refresh tool list
          </button>
        </div>
        <p v-if="app.catalogueError" class="text-sm text-danger-text" role="alert">
          {{ app.catalogueError }}
        </p>
        <p v-if="app.catalogueRefreshedAt" class="text-xs text-fg-mute">
          Read {{ formatDateTime(app.catalogueRefreshedAt) }}. Hints come from the server and are not trusted; grants decide.
        </p>
        <p v-if="!app.tools.length" class="text-sm text-fg-mute">
          Tool list not read yet.
        </p>
        <ul v-else class="text-sm flex flex-col gap-1">
          <li v-for="tool in app.tools" :key="tool.capability" class="flex items-center gap-2 flex-wrap">
            <code>{{ tool.capability }}</code>
            <span
              v-if="tool.state === 'denied'"
              class="text-xs text-danger-text"
              :data-testid="`application-tool-state-denied-${tool.name}`"
            >denied by default</span>
            <span
              v-else-if="tool.state === 'allowed'"
              class="text-xs text-success-text"
              :data-testid="`application-tool-state-allowed-${tool.name}`"
            >allowed</span>
            <span
              v-else
              class="text-xs text-fg-mute"
              :data-testid="`application-tool-state-asks-${tool.name}`"
            >asks on first use</span>
            <span
              v-if="tool.allowedIn?.length"
              class="text-xs text-fg-mute"
              :data-testid="`application-tool-allowed-in-${tool.name}`"
            >allowed in {{ tool.allowedIn.join(', ') }}</span>
            <span v-if="tool.readOnlyHint" class="text-xs text-fg-mute">read-only (per server)</span>
            <span v-if="tool.destructiveHint" class="text-xs text-danger-text">destructive (per server)</span>
          </li>
        </ul>
      </div>

      <div class="flex items-center gap-2">
        <template v-if="confirmRemoveId === app.resourceId">
          <AppButton variant="danger" size="sm" :data-testid="`application-remove-confirm-${app.resourceId}`" @click="handleRemove(app)">
            Confirm
          </AppButton>
          <AppButton variant="secondary" size="sm" @click="confirmRemoveId = null">
            Cancel
          </AppButton>
        </template>
        <button v-else type="button" class="text-sm px-2 py-1 rounded border border-line" :data-testid="`application-remove-${app.resourceId}`" @click="confirmRemoveId = app.resourceId">
          Remove
        </button>
      </div>
    </section>

    <div v-if="panelState === 'rows' || panelState === 'empty'">
      <div v-if="!showAddForm" class="flex flex-wrap items-center gap-2">
        <AppButton variant="primary" size="sm" data-testid="application-add-toggle" @click="showAddForm = true">
          Add server
        </AppButton>
        <AppButton variant="secondary" size="sm" :disabled="connectingMailbox" data-testid="application-connect-mailbox" @click="connectMailbox">
          {{ connectingMailbox ? 'Starting the mail setup…' : 'Connect a mailbox' }}
        </AppButton>
      </div>
      <form
        v-else
        class="flex flex-col gap-2 rounded-lg border border-line p-4"
        data-testid="application-add-form"
        @submit.prevent="submitCreate"
      >
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Name</label>
          <input v-model="newApp.name" type="text" class="border border-line rounded px-2 py-1 bg-raised w-full" data-testid="application-add-name">
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Command</label>
          <input v-model="newApp.command" type="text" class="border border-line rounded px-2 py-1 bg-raised w-full" data-testid="application-add-command">
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Args</label>
          <input v-model="newApp.args" type="text" class="border border-line rounded px-2 py-1 bg-raised w-full" data-testid="application-add-args">
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Environment</label>
          <textarea v-model="newApp.env" rows="3" class="border border-line rounded px-2 py-1 bg-raised w-full" data-testid="application-add-env" />
        </div>
        <div class="flex items-center gap-2">
          <AppButton variant="primary" size="sm" type="submit" data-testid="application-add-submit">
            Save
          </AppButton>
          <AppButton variant="secondary" size="sm" data-testid="application-add-cancel" @click="showAddForm = false; resetNewApp()">
            Cancel
          </AppButton>
        </div>
      </form>
    </div>
  </div>
</template>
