<script setup lang="ts">
import type { OwnTileVersion } from '../ownTiles'
import { computed, ref, watch } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppModalHeader from '@/components/ui/AppModalHeader.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { usePairing } from '@/composables/usePairing'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { formatDateTime } from '@/utils/format'
import { TILE_SOURCES } from '../ownTileData'
import { shownVersion, useOwnTiles, waitingVersion } from '../ownTiles'
import OwnTileFrame from './OwnTileFrame.vue'

const props = defineProps<{ tile: string }>()
const emit = defineEmits<{ close: [] }>()
const { tiles, approve, discard } = useOwnTiles()
const { paired } = usePairing()

const tile = computed(() => tiles.value.find(t => t.id === props.tile))
const shown = computed(() => tile.value && shownVersion(tile.value))

// Kept as it is on screen: when the session hands in a newer version meanwhile,
// a click must not approve one nobody has looked at.
const version = ref<OwnTileVersion>()
function showLatest() {
  version.value = tile.value && (waitingVersion(tile.value) ?? shownVersion(tile.value) ?? tile.value.versions[0])
}
watch(tile, () => version.value ?? showLatest(), { immediate: true })
const gone = computed(() => !tile.value?.versions.some(v => v.id === version.value?.id))

const options = computed(() => (tile.value?.versions ?? []).map(v => ({
  value: v.id,
  label: `Version ${v.n}, ${formatDateTime(v.at)}${v.id === tile.value?.active ? ' · shown now' : v.approvedAt ? ' · approved before' : ' · waits for you'}`,
})))
function pick(id: string) {
  version.value = tile.value?.versions.find(v => v.id === id)
}

function isNew(source: string): boolean {
  return !!shown.value && !shown.value.reads.includes(source)
}

const code = ref('')
const codeError = ref('')
const hidden = ref(false)
watch(() => version.value?.id, async (id) => {
  code.value = codeError.value = ''
  hidden.value = false
  if (!id)
    return
  try {
    const res = await fetch(`/api/own-tiles/${props.tile}/versions/${id}`)
    if (!res.ok)
      throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
    const body = await res.json() as { code: string, hidden: boolean }
    if (id !== version.value?.id)
      return
    code.value = body.code
    hidden.value = body.hidden
  }
  catch (e) {
    if (id === version.value?.id)
      codeError.value = errorMessage(e, 'The code could not be loaded')
  }
}, { immediate: true })

const busy = ref(false)
async function decide(action: (id: string, version: string) => Promise<boolean>) {
  if (busy.value || !version.value)
    return
  busy.value = true
  const done = await action(props.tile, version.value.id)
  busy.value = false
  if (done)
    emit('close')
}
</script>

<template>
  <AppModal open width="860px" labelled-by="own-tile-review-title" @close="emit('close')">
    <AppModalHeader id="own-tile-review-title" :title="version?.title ?? tile?.versions[0].title ?? 'Own tile'" @close="emit('close')" />
    <div v-if="version" class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5 text-[0.8125rem]" data-testid="own-tile-review-dialog">
      <AppSelect v-if="options.length > 1 && !gone" :model-value="version.id" :options="options" aria-label="Version" data-testid="own-tile-version" @update:model-value="pick" />
      <p v-if="gone" role="alert" class="m-0 flex items-center gap-2 text-warning-text">
        This version is gone, because the Kontor session handed in another one or it was discarded.
        <AppButton v-if="tile" size="sm" variant="secondary" @click="showLatest">
          Show the latest
        </AppButton>
      </p>
      <div v-else class="h-[340px] shrink-0 overflow-hidden rounded-xl border border-line bg-card">
        <OwnTileFrame :key="version.id" :tile="props.tile" :version="version.id" :title="`Preview of ${version.title}`" :reads="version.reads" />
      </div>
      <div>
        <h3 class="m-0 mb-1 text-[0.8125rem] font-semibold text-fg">
          What it can see
        </h3>
        <p v-if="!version.reads.length" class="m-0 text-fg-soft">
          None of your data.
        </p>
        <ul v-else class="m-0 flex list-none flex-col gap-0.5 p-0 text-fg-soft" data-testid="own-tile-reads">
          <li v-for="source in version.reads" :key="source">
            {{ TILE_SOURCES[source]?.label ?? source }}<strong v-if="isNew(source)" class="text-warning-text"> · new</strong>
          </li>
        </ul>
        <p class="mb-0 mt-2 text-fg-mute">
          Its code runs closed off: it cannot change anything in Kontor or reach the network.
        </p>
      </div>
      <details>
        <summary class="cursor-pointer text-fg-soft">
          Code
        </summary>
        <p v-if="codeError" role="alert" class="text-danger-text">
          {{ codeError }}
        </p>
        <pre v-else class="mt-2 max-h-[40vh] overflow-auto whitespace-pre-wrap break-all rounded border border-line bg-app p-3 text-[0.75rem]" tabindex="0" data-testid="own-tile-code">{{ code }}</pre>
      </details>
      <p v-if="hidden" class="m-0 text-warning-text">
        The code holds invisible characters. They are written out as \u{…}.
      </p>
      <PairingHint v-if="paired === false" instead="Only a paired browser approves a tile." neutral />
    </div>
    <footer class="flex justify-end gap-2 border-t border-line px-5 py-3">
      <AppButton v-if="version && !version.approvedAt && !gone" variant="secondary" :disabled="busy" data-testid="own-tile-discard" @click="decide(discard)">
        Discard this version
      </AppButton>
      <AppButton v-if="version?.id !== tile?.active" variant="primary" :disabled="busy || gone || !paired" data-testid="own-tile-approve" @click="decide(approve)">
        {{ version?.approvedAt ? 'Show this version again' : 'Approve and show' }}
      </AppButton>
      <AppButton v-else variant="secondary" @click="emit('close')">
        Close
      </AppButton>
    </footer>
  </AppModal>
</template>
