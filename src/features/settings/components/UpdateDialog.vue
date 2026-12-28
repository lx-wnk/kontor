<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { toast } from '@/composables/useToast'
import { useAgents } from '@/features/agents'
import { useTasks } from '@/features/pipeline'
import { useSettings } from '@/features/settings/composables/useSettings'
import { useUpdate } from '@/features/settings/composables/useUpdate'
import { SKIPPED_KEY } from '@/features/settings/settingLabels'
import { liveStatus } from '@/features/zentrale'
import { errorMessage } from '@/utils/errorMessage'
import { renderMarkdown } from '@/utils/markdown'

const { status, dialogOpen, apply, cancel, follow } = useUpdate()
const { update: saveSetting } = useSettings()
const { agents } = useAgents({ autoStart: false })
const { tasks } = useTasks({ autoStart: false })

const busy = ref(false)
const error = ref('')
const body = ref<HTMLElement | null>(null)

const latest = computed(() => status.value?.latest)
const progress = computed(() => status.value?.progress)
const running = computed(() => !!progress.value && progress.value.state !== 'failed')
const failure = computed(() => error.value || (progress.value?.state === 'failed' ? progress.value.error : ''))

// GitHub's release page appends install commands (.goreleaser.yml, release.footer).
const INSTALL_FOOTER_RE = /^## Install$[\s\S]*/m
const notes = computed(() => renderMarkdown((latest.value?.notes ?? '').replace(INSTALL_FOOTER_RE, '').trim()))

const working = computed(() => agents.value.filter(a => liveStatus(a).tone === 'working').length)
// A run without a process of its own (ACP or API spawner) and a refinement chat live inside the server.
const inside = computed(() => tasks.value.filter(t => (t.latestStageRunStatus === 'running' && !t.activePid) || t.refineStatus === 'refining').length)

const step = computed(() => {
  const p = progress.value
  switch (p?.state) {
    case 'downloading': {
      const done = Math.round(p.done / 1e6)
      return p.total
        ? { text: `Downloading, ${done} of ${Math.round(p.total / 1e6)} MB`, pct: Math.round(p.done / p.total * 80) }
        : { text: `Downloading, ${done} MB`, pct: 0 }
    }
    case 'checking': return { text: 'Checking the download', pct: 85 }
    case 'installing': return { text: 'Installing', pct: 95 }
    default: return { text: 'Restarting', pct: 100 }
  }
})
const canCancel = computed(() => progress.value?.state === 'downloading' || progress.value?.state === 'checking')

// The button that was pressed is gone in the other view, and with it the focus.
watch(running, () => nextTick(() => body.value?.focus()))

onMounted(() => {
  if (running.value)
    void follow()
})

function close() {
  if (!running.value)
    dialogOpen.value = false
}

async function run(what: () => Promise<unknown>, fallback: string) {
  busy.value = true
  error.value = ''
  try {
    await what()
  }
  catch (e) {
    error.value = errorMessage(e, fallback)
  }
  finally {
    busy.value = false
  }
}

async function skip() {
  await saveSetting(SKIPPED_KEY, latest.value!.version)
  dialogOpen.value = false
  toast.info('Kontor tells you again with the next version.')
}

// Too late to cancel is no error: the update goes on and the dialog shows it.
const stop = () => cancel().catch(() => {})
</script>

<template>
  <AppModal :open="!!latest" width="560px" labelled-by="update-title" @close="close">
    <header class="k-dialog__head">
      <img src="/icon.svg" alt="" class="w-10 h-10 rounded-lg shrink-0">
      <div class="flex-1 min-w-0">
        <h2 id="update-title" class="k-dialog__title">
          Kontor {{ latest?.version }}
        </h2>
        <p class="text-xs text-fg-mute">
          You are running {{ status?.current }}
        </p>
      </div>
      <button v-if="!running" type="button" class="k-btn k-btn--ghost k-btn--icon self-start" aria-label="Close" @click="close">
        <AppIcon name="x" />
      </button>
    </header>

    <div ref="body" class="k-dialog__body outline-none" tabindex="-1" data-testid="update-dialog">
      <template v-if="running">
        <div
          class="h-2 shrink-0 overflow-hidden rounded-full bg-raised"
          role="progressbar"
          aria-label="Update"
          aria-valuemin="0"
          aria-valuemax="100"
          :aria-valuenow="step.pct"
          :aria-valuetext="step.text"
        >
          <div class="h-full rounded-full bg-accent transition-[width]" :style="{ width: `${step.pct}%` }" />
        </div>
        <p class="text-fg-soft tabular-nums" data-testid="update-step">
          {{ step.text }}
        </p>
      </template>
      <template v-else>
        <p v-if="failure" class="k-notice k-notice--danger" role="alert" data-testid="update-failure">
          <AppIcon name="alert" /> <span class="block min-w-0 break-words first-letter:uppercase">{{ failure }}</span>
        </p>
        <section v-if="notes">
          <h3 class="font-semibold text-fg mb-2">
            What is new
          </h3>
          <!-- Scrolls by itself, so long notes never hide what follows. -->
          <!-- eslint-disable-next-line vue/no-v-html -- sanitized by renderMarkdown -->
          <div class="markdown-body text-fg-soft max-h-[40dvh] overflow-y-auto" tabindex="0" role="region" aria-label="What is new" data-testid="update-notes" v-html="notes" />
        </section>
        <p v-if="status?.method === 'self' && (working || inside)" class="k-notice k-notice--info" data-testid="update-agents">
          <AppIcon name="info" />
          <span>
            <template v-if="working">{{ working === 1 ? '1 agent is' : `${working} agents are` }} working and {{ working === 1 ? 'keeps' : 'keep' }} running during the restart. </template>
            <template v-if="inside">{{ inside === 1 ? '1 task runs' : `${inside} tasks run` }} inside Kontor. The restart interrupts {{ inside === 1 ? 'it' : 'them' }}.</template>
          </span>
        </p>
        <div v-if="status?.command" class="flex flex-col gap-2">
          <p>
            This copy is managed by {{ status.method === 'homebrew' ? 'Homebrew' : 'Docker' }}. Update it with
          </p>
          <code class="k-code"><span class="select-all" data-testid="update-command">{{ status.command }}</span></code>
          <p v-if="status.method === 'docker'">
            Then recreate the container.
          </p>
        </div>
        <p v-else-if="status?.method === 'manual'" data-testid="update-reason">
          Kontor cannot update this copy itself. {{ status.reason }}
        </p>
      </template>
    </div>

    <footer class="k-dialog__foot items-center">
      <template v-if="running">
        <span class="mr-auto text-xs text-fg-mute">Kontor restarts by itself when it is done.</span>
        <AppButton data-testid="update-cancel" :disabled="!canCancel" @click="stop">
          Cancel
        </AppButton>
      </template>
      <template v-else>
        <AppButton v-if="!status?.skipped" variant="ghost" class="mr-auto" data-testid="update-skip" :disabled="busy" @click="run(skip, 'Could not skip this version')">
          Skip this version
        </AppButton>
        <AppButton data-testid="update-later" @click="close">
          Later
        </AppButton>
        <AppButton v-if="status?.method === 'self'" variant="primary" data-testid="update-apply" :disabled="busy" @click="run(apply, 'Could not start the update')">
          {{ failure ? 'Try again' : 'Update and restart' }}
        </AppButton>
        <a v-else-if="status?.method === 'manual'" class="k-btn k-btn--primary" :href="latest?.url" target="_blank" rel="noopener noreferrer" data-testid="update-download">
          Open the download page
        </a>
      </template>
    </footer>
  </AppModal>
</template>
