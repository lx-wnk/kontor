<script setup lang="ts">
import type { PendingPermission } from '@/types'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { answerHeldPermission, permissionLabel } from '@/composables/heldPermission'
import { usePairing } from '@/composables/usePairing'
import { elidedTitle } from '@/utils/capabilityDecision'
import PairingHint from './PairingHint.vue'

const props = defineProps<{ request: PendingPermission, project: string }>()

const { paired } = usePairing()
const busy = ref<'allow' | 'deny' | null>(null)

// A click or a repeated Enter meant for what was here before must not land on
// a call nobody has read yet.
const GUARD_MS = 500
const guarding = ref(true)
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => props.request.id, () => {
  guarding.value = true
  clearTimeout(timer)
  timer = setTimeout(() => (guarding.value = false), GUARD_MS)
}, { immediate: true })
onUnmounted(() => clearTimeout(timer))

// A command can be padded so that what matters lies below the visible part.
const box = ref<HTMLElement | null>(null)
const more = ref(false)
function measure() {
  const el = box.value
  more.value = !!el && el.scrollHeight - el.scrollTop - el.clientHeight > 4
}
watch(() => props.request, measure, { flush: 'post' })
let observer: ResizeObserver | undefined
onMounted(() => {
  measure()
  if (typeof ResizeObserver !== 'undefined' && box.value) {
    observer = new ResizeObserver(measure)
    observer.observe(box.value)
  }
})
onUnmounted(() => observer?.disconnect())

const label = computed(() => permissionLabel(props.request))

async function decide(decision: 'allow' | 'deny') {
  if (busy.value || guarding.value)
    return
  busy.value = decision
  await answerHeldPermission(props.request, decision)
  busy.value = null
}
</script>

<template>
  <div data-testid="held-permission" class="flex min-w-0 flex-col gap-2">
    <dl ref="box" class="m-0 flex max-h-[40vh] flex-col gap-1.5 overflow-y-auto rounded border border-line bg-app px-2.5 py-1.5 text-[0.75rem]" tabindex="0" :aria-label="`${request.tool} call in full`" @scroll="measure">
      <div>
        <dt class="inline text-fg-faint">
          Tool
        </dt>
        <dd class="ml-1.5 inline whitespace-pre-wrap font-mono text-fg [overflow-wrap:anywhere]" v-text="request.tool" />
      </div>
      <div v-if="request.cwd">
        <dt class="inline text-fg-faint">
          Folder
        </dt>
        <dd data-testid="held-cwd" class="ml-1.5 inline whitespace-pre-wrap break-all font-mono text-fg" v-text="request.cwd" />
      </div>
      <div v-for="f in request.input" :key="f.name" data-testid="held-field">
        <dt class="text-fg-faint">
          {{ f.name }}
        </dt>
        <dd class="m-0 whitespace-pre-wrap break-words font-mono text-fg [overflow-wrap:anywhere]">
          {{ f.value }}
        </dd>
        <dd v-if="f.elided" data-testid="held-elided" class="m-0 text-warning-text">
          {{ elidedTitle(f.elided) }}. Read the rest in the terminal before you allow it.
        </dd>
      </div>
    </dl>
    <p v-if="more" data-testid="held-more" class="text-[0.75rem] text-warning-text">
      More below. Scroll to read the whole call.
    </p>
    <p v-if="request.hidden" data-testid="held-hidden" class="text-[0.75rem] text-warning-text">
      This call contains hidden characters. They are written as <span class="font-mono">\u{…}</span> above and can change what it does.
    </p>
    <p v-if="request.deniedBy" data-testid="permission-denied-by-rule" class="text-[0.75rem] text-fg-mute">
      Denied by your rule <span class="font-mono">{{ request.deniedBy }}</span><span
        v-if="request.deniedByElided"
        data-testid="denied-by-elided"
        :title="elidedTitle(request.deniedByElided)"
      >…</span>
    </p>
    <PairingHint v-if="paired === false" instead="Answer it in the terminal." />
    <div v-else-if="paired" class="flex flex-wrap justify-end gap-2">
      <AppButton
        variant="outline"
        size="sm"
        data-testid="held-deny"
        :disabled="busy !== null || guarding"
        :aria-label="`Deny ${label} for ${project}`"
        @click="decide('deny')"
      >
        {{ busy === 'deny' ? 'Working…' : 'Deny' }}
      </AppButton>
      <!-- No Allow against the user's own permissions.deny: a hook "allow" would override that rule. -->
      <AppButton
        v-if="!request.deniedBy"
        variant="success"
        size="sm"
        data-testid="held-allow"
        :disabled="busy !== null || guarding"
        :aria-label="`Allow ${label} once for ${project}`"
        @click="decide('allow')"
      >
        {{ busy === 'allow' ? 'Working…' : 'Allow' }}
      </AppButton>
    </div>
  </div>
</template>
