<script setup lang="ts">
import type { PipelineTask } from '@/types'
import { computed, onUnmounted, ref, watch } from 'vue'
import { toast } from '@/composables/useToast'
import StageOutputView from '@/features/pipeline/components/StageOutputView.vue'
import { usePlanReview } from '@/features/pipeline/composables/usePlanReview'

defineOptions({ name: 'PlanReviewPanel' })

const props = defineProps<{
  open: boolean
  task: PipelineTask | null
}>()

const emit = defineEmits<{
  close: []
  approved: [task: PipelineTask]
  rejected: []
}>()

const showRejectForm = ref(false)
const feedbackText = ref('')
const isActing = ref(false)

const { gateState, approvedPlan, planReady, loading, error, start, stop, approve, reject } = usePlanReview(
  () => props.task?.id ?? null,
)

const awaitingUser = computed(() => gateState.value === 'awaiting_user')

// Surface plan-review load/action failures as toasts; the panel keeps its state.
watch(error, (msg) => {
  if (msg)
    toast.error(msg)
})

watch(
  () => [props.open, props.task?.id] as const,
  ([open, id]) => {
    if (open && id)
      void start()
    else if (!open)
      stop()
  },
  { immediate: true },
)

onUnmounted(stop)

async function handleApprove() {
  isActing.value = true
  const updated = await approve()
  isActing.value = false
  if (updated)
    emit('approved', updated)
}

async function handleReject() {
  isActing.value = true
  await reject(feedbackText.value)
  isActing.value = false
  if (!error.value) {
    feedbackText.value = ''
    showRejectForm.value = false
    emit('rejected')
  }
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 bg-black/60 flex items-center justify-center z-[100] backdrop-blur-sm"
    data-testid="plan-review-panel"
    @click.self="emit('close')"
  >
    <div
      class="bg-card border border-line rounded-2xl flex flex-col overflow-hidden shadow-2xl"
      style="width: min(820px, 96vw); height: min(86dvh, 90dvh)"
    >
      <!-- Header -->
      <div class="flex justify-between items-center px-5 py-4 border-b border-line shrink-0">
        <span class="text-base font-semibold tracking-tight text-fg">Plan Review</span>
        <button
          data-testid="plan-review-close-btn"
          class="bg-transparent border-none cursor-pointer text-base text-fg-faint px-2 py-1 rounded-md transition-all hover:text-fg-soft hover:bg-raised"
          @click="emit('close')"
        >
          ✕
        </button>
      </div>

      <!-- Body -->
      <div class="flex-1 overflow-y-auto px-5 py-4 flex flex-col gap-4 min-h-0">
        <div v-if="loading" class="text-sm text-fg-mute animate-pulse">
          Loading plan…
        </div>

        <template v-else>
          <p v-if="gateState && gateState !== 'awaiting_user'" class="text-sm text-fg-mute">
            Gate state: {{ gateState }}
          </p>

          <p v-if="gateState === 'running'" data-testid="plan-review-pending-hint" class="text-sm text-fg-mute italic">
            Plan is still being written…
          </p>

          <StageOutputView v-if="approvedPlan" stage="plan_review" :output="approvedPlan" />
          <p v-else class="text-sm text-fg-mute italic">
            No plan output available yet.
          </p>
        </template>
      </div>

      <!-- Reject feedback form -->
      <div v-if="showRejectForm" class="px-5 py-3 border-t border-line shrink-0 flex flex-col gap-2">
        <label class="text-xs font-semibold text-fg-mute uppercase tracking-wide" for="plan-review-feedback">
          Feedback for revision
        </label>
        <textarea
          id="plan-review-feedback"
          v-model="feedbackText"
          data-testid="reject-feedback-textarea"
          class="w-full px-3 py-2 rounded-xl border border-line bg-raised text-fg placeholder:text-fg-faint text-[0.8125rem] font-mono leading-relaxed resize-none min-h-[80px] max-h-[160px] transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          placeholder="Describe what should be changed…"
        />
        <div class="flex gap-2 justify-end">
          <button
            class="px-4 py-2 rounded-xl border border-line bg-raised text-fg-mute text-sm cursor-pointer hover:text-fg transition-colors"
            @click="showRejectForm = false; feedbackText = ''"
          >
            Cancel
          </button>
          <button
            data-testid="submit-reject-btn"
            class="px-4 py-2 rounded-xl bg-warning text-on-warning font-semibold text-sm border-none cursor-pointer transition-all hover:enabled:opacity-90 disabled:opacity-40 disabled:cursor-default"
            :disabled="!feedbackText.trim() || isActing"
            @click="handleReject"
          >
            {{ isActing ? 'Submitting…' : 'Submit Feedback' }}
          </button>
        </div>
      </div>

      <!-- Approval bar -->
      <div v-else class="px-5 py-3 border-t border-line shrink-0 flex flex-wrap gap-3">
        <p
          v-if="awaitingUser && !planReady"
          data-testid="plan-not-ready-hint"
          class="basis-full text-sm text-fg-mute italic"
        >
          No submitted plan — request changes to have it rewritten.
        </p>
        <button
          data-testid="reject-plan-btn"
          class="flex-1 py-3 px-4 rounded-xl bg-raised border border-line text-fg-mute font-semibold text-[0.95rem] cursor-pointer transition-all hover:enabled:border-warning-line hover:enabled:text-warning-text disabled:opacity-40 disabled:cursor-default"
          :disabled="!awaitingUser || isActing || loading"
          @click="showRejectForm = true"
        >
          Request Changes
        </button>
        <button
          data-testid="approve-plan-btn"
          class="flex-1 py-3 px-4 rounded-xl bg-success text-on-success font-bold text-[0.95rem] tracking-tight border-none cursor-pointer transition-all hover:enabled:opacity-90 hover:enabled:-translate-y-px disabled:opacity-40 disabled:cursor-default"
          :disabled="!awaitingUser || !planReady || isActing || loading"
          @click="handleApprove"
        >
          {{ isActing ? 'Approving…' : 'Approve Plan →' }}
        </button>
      </div>
    </div>
  </div>
</template>
