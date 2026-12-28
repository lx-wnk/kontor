<script setup lang="ts">
import AppButton from '@/components/ui/AppButton.vue'
import { useClipboardCopy } from '@/composables/useCopyId'
import { usePairing } from '@/composables/usePairing'

defineProps<{
  /** What to do without pairing. */
  instead: string
  /** For actions that answer nobody's prompt. */
  neutral?: boolean
}>()

const { pairCommand, address, obstacle } = usePairing()
const { copy, copied } = useClipboardCopy()
</script>

<template>
  <div data-testid="pairing-hint" class="flex flex-col gap-1.5 text-[0.75rem] text-fg-soft">
    <p v-if="obstacle === 'insecure'">
      {{ instead }} This page can't {{ neutral ? 'do that' : 'answer it' }}: that needs https, or Kontor opened as 127.0.0.1 on its own machine.
    </p>
    <template v-else>
      <p v-if="obstacle === 'localhost'">
        {{ instead }} To {{ neutral ? 'do that' : 'answer' }} here, open <a :href="address" data-testid="pairing-address" class="font-mono underline">{{ address }}</a>
        instead of localhost. If it can't {{ neutral ? 'do that' : 'answer' }} yet either, run this once in a terminal of your own:
      </p>
      <p v-else>
        {{ instead }} To {{ neutral ? 'do that' : 'answer' }} here, run this once in a terminal of your own:
      </p>
      <div class="flex flex-wrap items-center gap-2">
        <code data-testid="pairing-command" class="break-all rounded border border-line bg-app px-2 py-1 font-mono text-fg">{{ pairCommand }}</code>
        <AppButton variant="outline" size="sm" data-testid="pairing-copy" :aria-label="`Copy ${pairCommand}`" @click="copy(pairCommand)">
          {{ copied ? 'Copied' : 'Copy' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>
