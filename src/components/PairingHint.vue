<script setup lang="ts">
import AppButton from '@/components/ui/AppButton.vue'
import { useClipboardCopy } from '@/composables/useCopyId'
import { usePairing } from '@/composables/usePairing'

defineProps<{
  /** What to do without pairing. */
  instead: string
}>()

const { pairCommand } = usePairing()
const { copy, copied } = useClipboardCopy()
</script>

<template>
  <div data-testid="pairing-hint" class="flex flex-col gap-1.5 text-[0.75rem] text-fg-soft">
    <p>{{ instead }} To answer here, run this once in a terminal of your own:</p>
    <div class="flex flex-wrap items-center gap-2">
      <code data-testid="pairing-command" class="break-all rounded border border-line bg-app px-2 py-1 font-mono text-fg">{{ pairCommand }}</code>
      <AppButton variant="outline" size="sm" data-testid="pairing-copy" :aria-label="`Copy ${pairCommand}`" @click="copy(pairCommand)">
        {{ copied ? 'Copied' : 'Copy' }}
      </AppButton>
    </div>
  </div>
</template>
