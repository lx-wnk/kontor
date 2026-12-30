<script setup lang="ts">
import type { SessionInfo } from '../../composables/useSessions'
import { computed, ref, watch } from 'vue'
import { useClipboardCopy } from '../../composables/useCopyId'
import { useOnboarding } from '../../composables/useOnboarding'
import { useProjects } from '../../composables/useProjects'
import { useServerConfig } from '../../composables/useServerConfig'
import { useSessions } from '../../composables/useSessions'
import { errorMessage } from '../../utils/errorMessage'
import { formatRelativeThenDate, homeRelative } from '../../utils/format'
import { buildMcpAddCommand } from '../../utils/mcpCommand'
import AddProjectsDialog from '../AddProjectsDialog.vue'
import ChannelScriptCallout from '../shell/ChannelScriptCallout.vue'
import AppButton from '../ui/AppButton.vue'
import AppModal from '../ui/AppModal.vue'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [], spawned: [pid: number] }>()

// Native installer is Anthropic's current recommendation (superseded `npm install -g
// @anthropic-ai/claude-code`); macOS/Linux only, matching this project's platform support.
const CLI_INSTALL_COMMAND = 'curl -fsSL https://claude.ai/install.sh | bash'

const { status, error: statusError, fetchStatus, registerMcp, complete } = useOnboarding()
const { mcpServerName, mcpEndpoint, homedir, loadServerConfig } = useServerConfig()
const { sessions, loading: sessionsLoading, refetch: loadSessions } = useSessions()
const { projects, refetch: loadProjects } = useProjects({ autoStart: false })

type StepId = 'cli' | 'mcp' | 'projects' | 'session'
const skipped = ref<Set<StepId>>(new Set())
const sessionConnected = ref(false)
const addingProjects = ref(false)

const MAX_SESSIONS = 5
// The last session of each folder, newest first, as the server lists them.
const controllableSessions = computed(() => {
  const seen = new Set<string>()
  return sessions.value
    .filter(s => !s.isRunning && !seen.has(s.projectPath) && seen.add(s.projectPath))
    .slice(0, MAX_SESSIONS)
})

const rechecking = ref(false)
const connecting = ref(false)
const connectError = ref('')
const registeredCommand = ref('')
const connectingSessionId = ref<string | null>(null)
const sessionError = ref('')
const copiedKey = ref<'cli-install' | 'mcp-manual' | null>(null)

// buildMcpAddCommand validates its args and throws on an empty endpoint — guards the
// window between mcpServerName and mcpEndpoint arriving from /api/config.
function previewMcpAddCommand(): string {
  if (!mcpServerName.value)
    return ''
  try {
    return buildMcpAddCommand(window.location.origin, '<your-api-token>', mcpServerName.value, mcpEndpoint.value)
  }
  catch {
    return ''
  }
}

const manualMcpCommand = computed(() => registeredCommand.value || previewMcpAddCommand())

watch(() => props.open, (isOpen) => {
  if (isOpen) {
    skipped.value = new Set()
    sessionConnected.value = false
    fetchStatus()
    loadServerConfig()
    loadSessions()
    loadProjects()
  }
}, { immediate: true })

async function recheck() {
  rechecking.value = true
  await fetchStatus()
  rechecking.value = false
}

async function onConnectMcp() {
  connecting.value = true
  connectError.value = ''
  const result = await registerMcp()
  connecting.value = false
  if (!result) {
    connectError.value = statusError.value ?? 'Failed to connect the dashboard.'
    return
  }
  registeredCommand.value = result.command
  if (!result.ok)
    connectError.value = 'Could not connect automatically — run the command below manually.'
}

const { copy: copyToClipboard } = useClipboardCopy()

async function copyText(key: NonNullable<typeof copiedKey.value>, value: string) {
  try {
    await copyToClipboard(value)
    copiedKey.value = key
    setTimeout(() => {
      if (copiedKey.value === key)
        copiedKey.value = null
    }, 2000)
  }
  catch {
    // Clipboard API unavailable (permissions/insecure context) — text stays selectable.
  }
}

async function connectSession(session: SessionInfo) {
  connectingSessionId.value = session.sessionId
  sessionError.value = ''
  try {
    const res = await fetch('/api/agents/spawn', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        cwd: session.projectPath,
        prompt: 'continue',
        resumeSessionId: session.sessionId,
        enableChannel: true,
      }),
    })
    const data = await res.json()
    if (!res.ok)
      throw new Error(data.error || 'Failed to connect session')
    sessionConnected.value = true
    await complete()
    emit('spawned', data.pid as number)
    emit('close')
  }
  catch (err: unknown) {
    sessionError.value = errorMessage(err, 'Failed to connect session')
  }
  finally {
    connectingSessionId.value = null
  }
}

// Step n is finished by its server check or skipped by the user; the first step that is
// neither is the current one, and Done takes over once all are settled.
const stepDone = computed<Record<StepId, boolean>>(() => ({
  cli: !!status.value?.cliInstalled,
  mcp: !!status.value?.mcpRegistered,
  projects: projects.value.length > 0,
  session: sessionConnected.value,
}))
const STEP_IDS: StepId[] = ['cli', 'mcp', 'projects', 'session']
const currentStep = computed<number>(() => {
  const open = STEP_IDS.findIndex(id => !stepDone.value[id] && !skipped.value.has(id))
  return open === -1 ? STEP_IDS.length : open
})
function stepClass(n: number, id?: StepId): string {
  if (id && stepDone.value[id])
    return 'k-step--done'
  return n === currentStep.value ? 'k-step--current' : 'k-step--todo'
}
const mark = (n: number, id?: StepId) => (id && stepDone.value[id] ? '✓' : String(n + 1))
function skipStep(id: StepId) {
  skipped.value = new Set(skipped.value).add(id)
}

// Dismisses the overlay for this session without persisting completion — the
// flow reappears on next launch since onboarding.completed stays false server-side.
function skip() {
  emit('close')
}

async function finish() {
  await complete()
  emit('close')
}
</script>

<template>
  <AppModal :open="open" size="auto" labelled-by="onboarding-title" @close="skip">
    <div data-testid="onboarding-flow" class="k-dialog" style="width: min(640px, calc(100vw - 2rem))">
      <header class="k-dialog__head">
        <h2 id="onboarding-title" class="k-dialog__title">
          Set up Kontor
        </h2>
      </header>

      <div class="k-dialog__body">
        <p class="body soft">
          Kontor checks each step and moves on by itself. Skip what you do not need; you can run setup again from Settings.
        </p>
        <ol class="k-steps" aria-label="Setup steps">
          <!-- 1. Claude CLI -->
          <li data-testid="onboarding-step-cli" class="k-step" :class="stepClass(0, 'cli')" :aria-current="currentStep === 0 ? 'step' : undefined">
            <span class="k-step__mark" aria-hidden="true">{{ mark(0, 'cli') }}</span>
            <span class="k-step__title">Claude CLI</span>
            <div class="k-step__body">
              <p v-if="stepDone.cli" class="small">
                v{{ status?.cliVersion }} detected
              </p>
              <p v-else-if="skipped.has('cli')" class="small">
                Skipped.
              </p>
              <template v-else-if="currentStep === 0">
                <p>Not found. Install it, then re-check:</p>
                <div role="region" aria-label="CLI install command" class="k-code">
                  <span>{{ CLI_INSTALL_COMMAND }}</span>
                  <button type="button" class="k-btn k-btn--ghost k-btn--sm" aria-label="Copy install command" @click="copyText('cli-install', CLI_INSTALL_COMMAND)">
                    {{ copiedKey === 'cli-install' ? 'Copied' : 'Copy' }}
                  </button>
                </div>
                <div class="wiz-actions">
                  <AppButton data-testid="onboarding-recheck" variant="primary" :disabled="rechecking" @click="recheck">
                    {{ rechecking ? 'Checking...' : 'Re-check' }}
                  </AppButton>
                  <AppButton data-testid="onboarding-skip-cli" variant="ghost" @click="skipStep('cli')">
                    Skip
                  </AppButton>
                </div>
              </template>
            </div>
          </li>

          <!-- 2. Connect the dashboard -->
          <li data-testid="onboarding-step-mcp" class="k-step" :class="stepClass(1, 'mcp')" :aria-current="currentStep === 1 ? 'step' : undefined">
            <span class="k-step__mark" aria-hidden="true">{{ mark(1, 'mcp') }}</span>
            <span class="k-step__title">Connect the dashboard</span>
            <div class="k-step__body">
              <p v-if="stepDone.mcp" class="small">
                Connected
              </p>
              <p v-else-if="skipped.has('mcp')" class="small">
                Skipped. Terminal sessions will not reach the dashboard.
              </p>
              <template v-else-if="currentStep === 1">
                <div class="wiz-actions">
                  <AppButton data-testid="onboarding-connect-mcp" variant="primary" :disabled="connecting" @click="onConnectMcp">
                    {{ connecting ? 'Connecting...' : 'Connect the dashboard' }}
                  </AppButton>
                  <AppButton variant="secondary" :disabled="rechecking" @click="recheck">
                    Re-check
                  </AppButton>
                  <AppButton data-testid="onboarding-skip-mcp" variant="ghost" @click="skipStep('mcp')">
                    Skip
                  </AppButton>
                </div>
                <p v-if="connectError" role="alert" class="k-field__error">
                  {{ connectError }}
                </p>
                <p v-if="manualMcpCommand" class="small">
                  or run it yourself:
                </p>
                <div v-if="manualMcpCommand" role="region" aria-label="CLI command" class="k-code">
                  <span>{{ manualMcpCommand }}</span>
                  <button type="button" class="k-btn k-btn--ghost k-btn--sm" aria-label="Copy CLI command" @click="copyText('mcp-manual', manualMcpCommand)">
                    {{ copiedKey === 'mcp-manual' ? 'Copied' : 'Copy' }}
                  </button>
                </div>
              </template>
            </div>
          </li>

          <!-- 3. Projects -->
          <li data-testid="onboarding-step-projects" class="k-step" :class="stepClass(2, 'projects')" :aria-current="currentStep === 2 ? 'step' : undefined">
            <span class="k-step__mark" aria-hidden="true">{{ mark(2, 'projects') }}</span>
            <span class="k-step__title">Add your projects</span>
            <div class="k-step__body">
              <p v-if="stepDone.projects" class="small">
                {{ projects.length === 1 ? '1 project' : `${projects.length} projects` }}. Add more under Settings › Agents › Projects.
              </p>
              <p v-else-if="skipped.has('projects')" class="small">
                Skipped. Add them later under Settings › Agents › Projects.
              </p>
              <template v-else-if="currentStep === 2">
                <p class="small">
                  Pick the folders your agents work in, from your past Claude sessions or any other.
                </p>
                <div class="wiz-actions">
                  <AppButton data-testid="onboarding-add-projects" variant="primary" @click="addingProjects = true">
                    Add projects…
                  </AppButton>
                  <AppButton data-testid="onboarding-skip-projects" variant="ghost" @click="skipStep('projects')">
                    Skip
                  </AppButton>
                </div>
              </template>
            </div>
          </li>

          <!-- 4. Make a session controllable -->
          <li data-testid="onboarding-step-session" class="k-step" :class="stepClass(3, 'session')" :aria-current="currentStep === 3 ? 'step' : undefined">
            <span class="k-step__mark" aria-hidden="true">{{ mark(3, 'session') }}</span>
            <span class="k-step__title">Make a session controllable</span>
            <div class="k-step__body">
              <p v-if="skipped.has('session')" class="small">
                Skipped. Start a session from a terminal later.
              </p>
              <template v-else-if="currentStep === 3">
                <p v-if="sessionError" role="alert" class="k-field__error">
                  {{ sessionError }}
                </p>
                <p v-if="sessionsLoading" class="small">
                  Loading sessions...
                </p>
                <div v-else-if="controllableSessions.length === 0" class="small">
                  <p class="mb-2">
                    No existing sessions found. Start one from a terminal, then come back here.
                  </p>
                  <ChannelScriptCallout />
                </div>
                <ul v-else class="wiz-sessions">
                  <li v-for="s in controllableSessions" :key="s.sessionId" class="wiz-session">
                    <div class="min-w-0">
                      <p class="body-strong truncate">
                        {{ s.firstPrompt ?? s.projectName }}
                      </p>
                      <code class="mono-small break-all block">{{ homeRelative(s.projectPath, homedir) }}</code>
                      <p class="small">
                        Last used {{ formatRelativeThenDate(s.lastModified) }}
                      </p>
                    </div>
                    <AppButton
                      data-testid="onboarding-session-connect"
                      size="sm"
                      variant="secondary"
                      :disabled="connectingSessionId === s.sessionId"
                      @click="connectSession(s)"
                    >
                      {{ connectingSessionId === s.sessionId ? 'Connecting...' : 'Connect' }}
                    </AppButton>
                  </li>
                </ul>
                <div class="wiz-actions">
                  <AppButton data-testid="onboarding-skip-session" variant="ghost" @click="skipStep('session')">
                    Skip
                  </AppButton>
                </div>
              </template>
            </div>
          </li>

          <!-- 5. Done -->
          <li data-testid="onboarding-step-done" class="k-step" :class="currentStep === 4 ? 'k-step--current' : 'k-step--todo'" :aria-current="currentStep === 4 ? 'step' : undefined">
            <span class="k-step__mark" aria-hidden="true">5</span>
            <span class="k-step__title">Done</span>
            <div v-if="currentStep === 4" class="k-step__body">
              <ul class="wiz-summary">
                <li>Claude CLI: {{ stepDone.cli ? `v${status?.cliVersion} detected` : 'Skipped' }}</li>
                <li>Dashboard connection: {{ stepDone.mcp ? 'Connected' : 'Skipped' }}</li>
                <li>Projects: {{ stepDone.projects ? projects.length : 'Skipped' }}</li>
                <li>Controllable session: {{ stepDone.session ? 'Connected' : 'Skipped' }}</li>
              </ul>
              <div class="wiz-actions">
                <AppButton data-testid="onboarding-done" variant="primary" @click="finish">
                  Done
                </AppButton>
              </div>
            </div>
          </li>
        </ol>
      </div>

      <footer class="k-dialog__foot">
        <AppButton data-testid="onboarding-skip" variant="ghost" @click="skip">
          Skip for now
        </AppButton>
      </footer>
    </div>
  </AppModal>
  <AddProjectsDialog v-if="addingProjects" @close="addingProjects = false" />
</template>

<style scoped>
.k-step { grid-template-columns: 24px minmax(0, 1fr); }
.wiz-actions { display: flex; flex-wrap: wrap; gap: var(--space-8); align-items: center; }
.wiz-summary { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-4); }
.wiz-sessions { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-8); }
.wiz-session { display: flex; align-items: center; justify-content: space-between; gap: var(--space-16); padding: var(--space-8) var(--space-16); border-radius: var(--radius-md); background: var(--surface-2); }
</style>
