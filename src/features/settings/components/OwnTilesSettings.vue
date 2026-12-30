<script setup lang="ts">
import type { OwnTile } from '@/features/workspace'
import { onMounted, ref } from 'vue'
import PairingHint from '@/components/PairingHint.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { leaveSafeStart, safeStart } from '@/composables/safeStart'
import { usePairing } from '@/composables/usePairing'
import { ownTileTitle, shownVersion, useOwnTiles, waitingVersion } from '@/features/workspace'

const { tiles, enabled, loaded, error, reviewing, refetch, turnOff, remove, setEnabled } = useOwnTiles()
const { paired } = usePairing()
onMounted(refetch)

const confirming = ref<string | null>(null)

function state(t: OwnTile): string {
  const shown = shownVersion(t)
  const waiting = waitingVersion(t)
  return [shown ? `Version ${shown.n} is shown` : 'Not shown', waiting && `version ${waiting.n} waits for you`].filter(Boolean).join(' · ')
}

async function onRemove(id: string) {
  confirming.value = null
  await remove(id)
}
</script>

<template>
  <span class="k-field__hint">
    Ask the Kontor session for a tile or a page of your own, for example <em>build me a tile with the costs per project</em>.
    Nothing it builds runs before you approve it here. Earlier versions stay, so you can go back.
    A tile you approved is on the list of <em>Edit layout</em>.
  </span>
  <div class="set-row">
    <div class="set-row__text">
      <span id="own-tiles-l" class="k-field__label">Run own tiles</span>
      <span id="own-tiles-h" class="k-field__hint">
        If a tile makes Kontor unusable, turn them all off here, or run <code>kontor settings set workspace.ownTiles false</code> and start Kontor again.
      </span>
    </div>
    <button type="button" class="k-toggle" role="switch" :aria-checked="enabled" aria-labelledby="own-tiles-l" aria-describedby="own-tiles-h" data-testid="own-tiles-enabled" @click="setEnabled(!enabled)" />
  </div>
  <div v-if="safeStart" class="set-row">
    <span class="k-field__hint">This page runs without own tiles and plugin add-ons.</span>
    <AppButton size="sm" variant="secondary" @click="leaveSafeStart">
      Start with them
    </AppButton>
  </div>
  <p v-if="error" role="alert" class="text-xs text-danger-text">
    {{ error }}
  </p>
  <p v-else-if="loaded && !tiles.length" class="text-xs text-fg-mute" data-testid="own-tiles-empty">
    No tiles yet.
  </p>
  <div v-for="t in tiles" :key="t.id" class="set-row" data-testid="own-tile-row">
    <div class="set-row__text">
      <span class="k-field__label">{{ ownTileTitle(t) }}</span>
      <span class="k-field__hint">{{ state(t) }}</span>
    </div>
    <div class="flex flex-wrap justify-end gap-2">
      <template v-if="confirming === t.id">
        <AppButton size="sm" variant="danger" data-testid="own-tile-delete-confirm" @click="onRemove(t.id)">
          Delete with all versions
        </AppButton>
        <AppButton size="sm" variant="secondary" @click="confirming = null">
          Cancel
        </AppButton>
      </template>
      <template v-else>
        <AppButton size="sm" variant="secondary" :aria-label="`${waitingVersion(t) ? 'Review' : 'Versions of'} ${ownTileTitle(t)}`" data-testid="own-tile-open" @click="reviewing = t.id">
          {{ waitingVersion(t) ? 'Review' : 'Versions' }}
        </AppButton>
        <AppButton v-if="t.active" size="sm" variant="secondary" :aria-label="`Turn off ${ownTileTitle(t)}`" @click="turnOff(t.id)">
          Turn off
        </AppButton>
        <AppButton size="sm" variant="secondary" :disabled="!paired" :aria-label="`Delete ${ownTileTitle(t)}`" data-testid="own-tile-delete" @click="confirming = t.id">
          Delete
        </AppButton>
      </template>
    </div>
  </div>
  <PairingHint v-if="tiles.length && paired === false" instead="Only a paired browser approves or deletes a tile." neutral />
</template>
