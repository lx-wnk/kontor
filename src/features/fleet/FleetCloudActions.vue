<script setup lang="ts">
import type { FleetRow } from './fleetRows'
import { nextTick, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppInput from '@/components/ui/AppInput.vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'
import { importSession, removeSession, sendMessage } from '@/features/cloud'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate } from '@/utils/format'

const props = defineProps<{ row: FleetRow }>()
const emit = defineEmits<{ removed: [] }>()

const draft = ref('')
const sending = ref(false)
const sendError = ref('')
const confirmRemove = ref(false)
const removeError = ref('')
const tracking = ref(false)
const trackError = ref('')
const confirmButton = ref<HTMLElement | null>(null)

// A new selection starts clean: drafts and confirmations belong to one session.
watch(() => props.row.key, () => {
  draft.value = ''
  sendError.value = ''
  confirmRemove.value = false
  removeError.value = ''
  trackError.value = ''
})

async function send(id: string) {
  const text = draft.value.trim()
  if (!text || sending.value)
    return
  sending.value = true
  sendError.value = ''
  try {
    await sendMessage(id, text)
    draft.value = ''
  }
  catch (err) {
    sendError.value = errorMessage(err)
  }
  finally {
    sending.value = false
  }
}

async function askRemove() {
  confirmRemove.value = true
  await nextTick()
  confirmButton.value?.focus()
}

async function remove(id: string) {
  removeError.value = ''
  try {
    await removeSession(id)
    emit('removed')
  }
  catch (err) {
    removeError.value = errorMessage(err)
  }
  finally {
    confirmRemove.value = false
  }
}

async function track() {
  const remote = props.row.remote
  if (!remote || !props.row.spawnerId || tracking.value)
    return
  tracking.value = true
  trackError.value = ''
  try {
    await importSession({ spawnerId: props.row.spawnerId, url: remote.url, title: remote.title || undefined })
  }
  catch (err) {
    trackError.value = errorMessage(err)
  }
  finally {
    tracking.value = false
  }
}
</script>

<template>
  <div v-if="row.cloud" class="flex flex-col gap-3" data-testid="fleet-cloud-actions">
    <div v-if="row.cloud.lastMessage" class="text-fg-soft">
      <p class="body line-clamp-3 break-words" :title="row.cloud.lastMessage" :data-testid="`last-message-${row.cloud.id}`">
        <MarkdownText :text="row.cloud.lastMessage" preview />
      </p>
      <span class="small text-fg-mute">{{ formatRelativeThenDate(row.cloud.lastMessageAt) }}</span>
    </div>
    <p v-if="row.cloud.lastError" role="alert" class="body text-danger-text" :data-testid="`last-error-${row.cloud.id}`">
      {{ row.cloud.lastError }}
    </p>

    <div class="flex items-start gap-2">
      <AppInput
        v-model="draft"
        type="textarea"
        :rows="2"
        :aria-label="`Message to ${row.cloud.title}`"
        placeholder="Send a message to this session"
        :disabled="sending"
        :error="sendError"
        :data-testid="`send-box-${row.cloud.id}`"
        @update:model-value="sendError = ''"
      />
      <button
        type="button"
        class="k-btn k-btn--secondary"
        :disabled="sending || !draft.trim()"
        :aria-label="`Send message to ${row.cloud.title}`"
        :data-testid="`send-${row.cloud.id}`"
        @click="send(row.cloud.id)"
      >
        {{ sending ? 'Sending…' : 'Send' }}
      </button>
      <span class="sr-only" role="status" :data-testid="`send-status-${row.cloud.id}`">{{ sending ? 'Sending…' : '' }}</span>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <template v-if="confirmRemove">
        <span class="small text-fg-mute">Removes the session from Kontor only. It stays on claude.ai.</span>
        <AppButton
          :ref="(el: unknown) => { confirmButton = (el as { $el?: HTMLElement } | null)?.$el ?? null }"
          variant="danger"
          size="sm"
          :aria-label="`Confirm removing ${row.cloud.title}`"
          :data-testid="`remove-confirm-${row.cloud.id}`"
          @click="remove(row.cloud.id)"
        >
          Confirm
        </AppButton>
        <AppButton variant="secondary" size="sm" :aria-label="`Cancel removing ${row.cloud.title}`" :data-testid="`remove-cancel-${row.cloud.id}`" @click="confirmRemove = false">
          Cancel
        </AppButton>
      </template>
      <button v-else type="button" class="k-btn k-btn--ghost k-btn--sm" :aria-label="`Remove from Kontor: ${row.cloud.title}`" :data-testid="`remove-${row.cloud.id}`" @click="askRemove">
        Remove from Kontor
      </button>
      <span v-if="removeError" role="alert" class="small text-danger-text" :data-testid="`remove-error-${row.cloud.id}`">{{ removeError }}</span>
    </div>
  </div>

  <div v-else-if="row.remote" class="flex flex-wrap items-center gap-2" data-testid="fleet-track">
    <button type="button" class="k-btn k-btn--secondary" :disabled="tracking || !row.spawnerId" :aria-describedby="row.spawnerId ? undefined : `track-why-${row.remote.id}`" :aria-label="`Track in Kontor: ${row.remote.title || row.remote.id}`" :data-testid="`track-${row.remote.id}`" @click="track">
      {{ tracking ? 'Tracking…' : 'Track in Kontor' }}
    </button>
    <span v-if="!row.spawnerId" :id="`track-why-${row.remote.id}`" class="small text-fg-mute" data-testid="track-why">No Claude spawner is linked to this account, so Kontor cannot track the session.</span>
    <span v-else class="small text-fg-mute">Tracked sessions accept messages from here.</span>
    <span v-if="trackError" role="alert" class="small text-danger-text w-full">{{ trackError }}</span>
  </div>
</template>
