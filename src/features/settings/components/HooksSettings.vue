<script setup lang="ts">
import { computed, ref } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { usePairing } from '@/composables/usePairing'
import { toast } from '@/composables/useToast'
import { useHooksBridge } from '@/features/settings/composables/useHooksBridge'
import { errorMessage } from '@/utils/errorMessage'

const { bridge, install } = useHooksBridge()
const { paired } = usePairing()
const busy = ref(false)

const STATE_TEXT = {
  installed: 'Installed and up to date.',
  outdated: 'Installed by an older version of Kontor. Update them so permission prompts and questions can be answered here.',
  missing: 'Not installed.',
} as const

const stateText = computed(() => bridge.value?.hooks ? STATE_TEXT[bridge.value.hooks] : '')

async function run() {
  busy.value = true
  try {
    await install()
    toast.success('Hooks installed. Restart running Claude Code sessions to pick them up.')
  }
  catch (e) {
    toast.error(errorMessage(e, 'Could not install the hooks'))
  }
  finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="hooks-settings">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        Claude Code hooks
      </h3>
      <p class="text-xs text-fg-mute">
        Shows the permission prompts and questions of sessions you started yourself, outside Kontor, here as
        well as in their terminal. Whichever answer comes first counts. Installing adds two hook entries and
        the plan-usage statusline to your Claude Code settings and keeps everything else in that file.
        It is the same as running <code class="font-mono">kontor hooks install</code>.
      </p>
    </div>

    <div v-if="!bridge" class="text-fg-mute text-sm">
      Loading…
    </div>
    <template v-else>
      <p class="text-sm text-fg" data-testid="hooks-state">
        {{ stateText }}
        <span v-if="bridge.settingsPath" class="block text-xs text-fg-mute font-mono break-all">{{ bridge.settingsPath }}</span>
      </p>
      <p v-if="bridge.error" class="text-xs text-danger-text" role="alert">
        {{ bridge.error }}
      </p>
      <PairingHint v-if="paired === false" instead="Permission prompts are shown here, but this browser may not answer them." />
      <p v-else-if="paired" class="text-xs text-fg-mute" data-testid="hooks-paired">
        This browser may answer permission prompts.
      </p>
      <div>
        <AppButton
          variant="primary"
          size="sm"
          data-testid="hooks-install"
          :disabled="busy || bridge.hooks === 'installed'"
          @click="run"
        >
          {{ bridge.hooks === 'outdated' ? 'Update hooks' : 'Install hooks' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>
