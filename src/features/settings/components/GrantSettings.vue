<script setup lang="ts">
import type { CreateGrantInput, GrantContextKind, GrantMode } from '@/features/settings/composables/useGrants'
import { computed, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { toast } from '@/composables/useToast'
import {
  GRANT_CONTEXT_GLOBAL,
  GRANT_CONTEXT_KINDS,
  GRANT_MODES,
  LEGACY_GRANTED_BY,
  useGrants,
} from '@/features/settings/composables/useGrants'
import { errorMessage } from '@/utils/errorMessage'
import { formatDateTime, formatScope } from '@/utils/format'

const { grants, capabilities, loading, fetchGrants, createGrant, revokeGrant } = useGrants()

// ── Capability filter ───────────────────────────────────────────────────────
const capabilityFilter = ref('')
const capabilityFilterOptions = computed(() => [
  { value: '', label: 'All capabilities' },
  ...capabilities.value.map(c => ({ value: c.name, label: c.name })),
])

function onFilterChange(value: string) {
  capabilityFilter.value = value
  void fetchGrants(value || undefined)
}

// ── Create form ──────────────────────────────────────────────────────────────
interface GrantFormState {
  capabilityName: string
  contextKind: GrantContextKind
  contextRef: string
  pattern: string
  mode: GrantMode
  limitCount: number
  limitWindowSeconds: number
  expiresInSeconds: number | null
  reason: string
}

function emptyForm(): GrantFormState {
  return {
    capabilityName: '',
    contextKind: 'global',
    contextRef: '',
    pattern: '',
    mode: 'allow',
    limitCount: 0,
    limitWindowSeconds: 0,
    expiresInSeconds: null,
    reason: '',
  }
}

const formVisible = ref(false)
const formSaving = ref(false)
const form = ref<GrantFormState>(emptyForm())

const capabilityOptions = computed(() => capabilities.value.map(c => ({ value: c.name, label: c.name })))
const contextKindOptions = computed(() => GRANT_CONTEXT_KINDS.map(k => ({ value: k, label: k })))
const modeOptions = computed(() => GRANT_MODES.map(m => ({ value: m, label: m })))

// The server refuses a ref on `global` and requires one on every other kind —
// clearing and disabling the field on `global` keeps that half of the rule
// unreachable from the form without re-implementing the server's check.
const contextRefDisabled = computed(() => form.value.contextKind === GRANT_CONTEXT_GLOBAL)
function onContextKindChange(kind: GrantContextKind) {
  form.value.contextKind = kind
  if (kind === GRANT_CONTEXT_GLOBAL)
    form.value.contextRef = ''
}

function openCreate() {
  form.value = emptyForm()
  formVisible.value = true
}

function closeForm() {
  formVisible.value = false
}

async function handleCreate() {
  if (!form.value.capabilityName) {
    toast.error('Capability is required')
    return
  }
  formSaving.value = true
  try {
    const input: CreateGrantInput = {
      capabilityName: form.value.capabilityName,
      contextKind: form.value.contextKind,
      contextRef: form.value.contextRef.trim(),
      pattern: form.value.pattern,
      mode: form.value.mode,
      limitCount: form.value.limitCount,
      limitWindowSeconds: form.value.limitWindowSeconds,
      reason: form.value.reason.trim(),
    }
    if (form.value.expiresInSeconds != null)
      input.expiresInSeconds = form.value.expiresInSeconds
    await createGrant(input)
    closeForm()
  }
  catch (e) {
    toast.error(errorMessage(e))
  }
  finally {
    formSaving.value = false
  }
}

// ── Revoke ───────────────────────────────────────────────────────────────────
const confirmRevokeId = ref<string | null>(null)
const revokingId = ref<string | null>(null)

async function handleRevoke(id: string) {
  revokingId.value = id
  try {
    await revokeGrant(id, capabilityFilter.value || undefined)
    confirmRevokeId.value = null
  }
  catch (e) {
    toast.error(errorMessage(e))
  }
  finally {
    revokingId.value = null
  }
}

// ── Display helpers ──────────────────────────────────────────────────────────
function formatLimit(count: number, windowSeconds: number): string {
  return count > 0 ? `${count} / ${windowSeconds}s` : 'unlimited'
}

// Mirrors isServerEnforceable / enforcementByCapability in
// server/internal/cli/cmd_grants.go:252-274 — "server" is the one production
// enforcement point that reads stored grants (internal/memory.Authorize), so a
// capability that does not name it produces a grant the system records and
// never applies.
const ENFORCER_SERVER = 'server'

const enforcementByCapability = computed(() => {
  const byName = new Map<string, string>()
  for (const c of capabilities.value)
    byName.set(c.name, c.enforceableBy.includes(ENFORCER_SERVER) ? ENFORCER_SERVER : 'none')
  return byName
})

// A grant whose capability is absent from the catalogue answers "unknown"
// rather than "none": the catalogue may simply not have loaded yet, and
// claiming the grant is inert would be a stronger statement than the data
// supports. Same fallback as the CLI table.
function enforcementOf(capabilityName: string): string {
  return enforcementByCapability.value.get(capabilityName) ?? 'unknown'
}

function isLegacy(grantedBy: string): boolean {
  return grantedBy === LEGACY_GRANTED_BY
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div class="flex items-start justify-between gap-3">
      <div>
        <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
          Grants
        </h3>
        <p class="text-xs text-fg-mute">
          Capability grants control which agents may exercise a capability, where, and under what limits. Revoking keeps the grant visible as history.
        </p>
      </div>
      <AppButton variant="info" data-testid="grant-new" @click="openCreate">
        + New Grant
      </AppButton>
    </div>

    <div class="flex items-center gap-2">
      <label for="grant-filter" class="text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute">Filter</label>
      <AppSelect
        id="grant-filter"
        :model-value="capabilityFilter"
        :options="capabilityFilterOptions"
        class="w-64"
        @update:model-value="onFilterChange"
      />
    </div>

    <!-- Mounted unconditionally, contents swapped: a live region inserted
         together with its text is not announced. -->
    <div
      role="status"
      aria-live="polite"
      aria-atomic="true"
      data-testid="grant-status"
      :class="loading ? 'text-center py-12 text-fg-mute text-sm' : 'sr-only'"
    >
      <span v-if="loading" data-testid="grant-loading">Loading grants...</span>
    </div>

    <div v-if="!loading && !grants.length && !formVisible" data-testid="grant-empty" class="text-center py-8 text-fg-mute text-sm">
      No grants yet. Create one to allow a capability in a given context.
    </div>

    <!-- The table is wider than the settings dialog. Without this the whole
         dialog body scrolls sideways and the last columns are simply gone; the
         table scrolls inside its own box instead. -->
    <div v-else-if="!loading && !formVisible" data-testid="grant-table-scroll" class="overflow-x-auto">
      <table class="w-full min-w-max border-collapse text-[0.8125rem]">
        <thead>
          <tr>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Capability
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Context
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Pattern
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Mode
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Enforcement
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Limit
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Expires
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Provenance
            </th>
            <th class="text-left text-[0.625rem] uppercase tracking-wide text-fg-mute px-3 py-2 border-b border-line">
              Actions
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="g in grants" :key="g.id" :data-testid="`grant-row-${g.id}`" :class="{ 'opacity-60': g.revokedAt }">
            <td class="px-3 py-2.5 border-b border-line text-fg font-medium whitespace-nowrap">
              {{ g.capabilityName }}
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute font-mono text-xs">
              {{ formatScope(g.contextKind, g.contextRef) }}
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute font-mono text-xs">
              {{ g.pattern || '*' }}
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute">
              {{ g.mode }}
              <span
                v-if="g.revokedAt"
                class="inline-block rounded px-1.5 py-0.5 ml-1 text-[0.625rem] font-semibold uppercase tracking-wide bg-raised text-fg-mute"
                :data-testid="`grant-mode-revoked-${g.id}`"
              >Revoked</span>
            </td>
            <td class="px-3 py-2.5 border-b border-line">
              <span
                v-if="enforcementOf(g.capabilityName) === 'server'"
                class="inline-block rounded px-2 py-0.5 text-[0.6875rem] font-semibold bg-success-soft text-success-text"
                :data-testid="`grant-enforcement-${g.id}`"
                title="Enforced server-side by internal/memory.Authorize"
              >server</span>
              <span
                v-else
                class="inline-block rounded px-2 py-0.5 text-[0.6875rem] font-semibold bg-warning-soft text-warning-text"
                :data-testid="`grant-enforcement-${g.id}`"
                :title="enforcementOf(g.capabilityName) === 'none'
                  ? 'No enforcement point reads stored grants for this capability today — the grant is recorded and will apply once a reader exists'
                  : 'This capability is not in the loaded catalogue — enforceability cannot be determined yet'"
              >{{ enforcementOf(g.capabilityName) }}</span>
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute whitespace-nowrap">
              {{ formatLimit(g.limitCount, g.limitWindowSeconds) }}
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute font-mono text-xs">
              {{ formatDateTime(g.expiresAt) }}
            </td>
            <td class="px-3 py-2.5 border-b border-line text-fg-mute">
              <div>
                <span v-if="isLegacy(g.grantedBy)" class="inline-block rounded px-1.5 py-0.5 text-[0.625rem] font-semibold uppercase tracking-wide bg-raised text-fg-mute" title="Written by the legacy grant migration, not a person">
                  Legacy migration
                </span>
                <span v-else>{{ g.grantedBy }}</span>
              </div>
              <div v-if="g.revokedAt" class="text-[0.6875rem] mt-0.5">
                Revoked {{ formatDateTime(g.revokedAt) }} by {{ g.revokedBy }}
              </div>
            </td>
            <td class="px-3 py-2.5 border-b border-line whitespace-nowrap">
              <template v-if="!g.revokedAt">
                <template v-if="confirmRevokeId === g.id">
                  <AppButton variant="danger" size="sm" class="mr-1" :disabled="revokingId === g.id" :data-testid="`grant-revoke-confirm-${g.id}`" @click="handleRevoke(g.id)">
                    {{ revokingId === g.id ? 'Revoking…' : 'Confirm' }}
                  </AppButton>
                  <AppButton variant="secondary" size="sm" @click="confirmRevokeId = null">
                    Cancel
                  </AppButton>
                </template>
                <button
                  v-else
                  type="button"
                  class="bg-transparent border-none text-fg-mute cursor-pointer text-sm px-2 py-1 rounded hover:bg-red-50 dark:hover:bg-red-950/30 hover:text-red-600 dark:hover:text-red-400"
                  :data-testid="`grant-revoke-${g.id}`"
                  @click="confirmRevokeId = g.id"
                >
                  Revoke
                </button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Create form -->
    <div v-if="formVisible" class="flex flex-col gap-4">
      <div class="flex items-center justify-between">
        <h4 class="text-sm font-semibold text-fg">
          New Grant
        </h4>
        <button type="button" class="bg-transparent border-none text-fg-mute text-lg cursor-pointer px-1 leading-none hover:text-fg" @click="closeForm">
          &times;
        </button>
      </div>

      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-capability">Capability</label>
          <AppSelect
            id="grant-capability"
            v-model="form.capabilityName"
            data-testid="grant-capability"
            :options="capabilityOptions"
            class="w-full"
          />
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-mode">Mode</label>
          <AppSelect
            id="grant-mode"
            v-model="form.mode"
            data-testid="grant-mode"
            :options="modeOptions"
            class="w-full"
          />
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-context-kind">Context kind</label>
          <AppSelect
            id="grant-context-kind"
            :model-value="form.contextKind"
            data-testid="grant-context-kind"
            :options="contextKindOptions"
            class="w-full"
            @update:model-value="onContextKindChange"
          />
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-context-ref">Context ref</label>
          <input
            id="grant-context-ref"
            v-model="form.contextRef"
            data-testid="grant-context-ref"
            type="text"
            :disabled="contextRefDisabled"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent disabled:opacity-50"
            :placeholder="contextRefDisabled ? 'not used for global' : 'e.g. project-123'"
          >
        </div>
        <div class="col-span-2">
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-pattern">Pattern</label>
          <input
            id="grant-pattern"
            v-model="form.pattern"
            data-testid="grant-pattern"
            type="text"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg font-mono focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
            placeholder="* or a prefix pattern, e.g. git status*"
          >
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-limit-count">Limit count (0 = unlimited)</label>
          <input
            id="grant-limit-count"
            v-model.number="form.limitCount"
            data-testid="grant-limit-count"
            type="number"
            min="0"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          >
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-limit-window">Limit window (seconds)</label>
          <input
            id="grant-limit-window"
            v-model.number="form.limitWindowSeconds"
            data-testid="grant-limit-window"
            type="number"
            min="0"
            :disabled="form.limitCount <= 0"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent disabled:opacity-50"
          >
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-expires">Expires in (seconds, optional)</label>
          <input
            id="grant-expires"
            v-model.number="form.expiresInSeconds"
            data-testid="grant-expires"
            type="number"
            min="1"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
            placeholder="never expires"
          >
        </div>
        <div class="col-span-2">
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="grant-reason">Reason (optional)</label>
          <input
            id="grant-reason"
            v-model="form.reason"
            data-testid="grant-reason"
            type="text"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
            placeholder="Why this grant exists"
          >
        </div>
      </div>

      <div class="flex gap-2">
        <AppButton variant="info" data-testid="grant-submit" :disabled="formSaving" @click="handleCreate">
          {{ formSaving ? 'Creating…' : 'Create Grant' }}
        </AppButton>
        <AppButton variant="secondary" @click="closeForm">
          Cancel
        </AppButton>
      </div>
    </div>
  </div>
</template>
