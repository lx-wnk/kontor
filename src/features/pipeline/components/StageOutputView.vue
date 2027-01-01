<script setup lang="ts">
import type { StageRunStatus } from '@/types'
import { computed } from 'vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'

const props = defineProps<{
  stage: string
  output: unknown
  status?: StageRunStatus | null
}>()

interface SelfReviewFinding { severity?: string, description?: string, file?: string }

function asRecord(o: unknown): Record<string, unknown> | null {
  return (o && typeof o === 'object' && !Array.isArray(o)) ? o as Record<string, unknown> : null
}

const record = computed(() => asRecord(props.output))
const outputError = computed(() => {
  const r = record.value
  const e = r?.error
  return typeof e === 'string' ? e : null
})
const agentMessage = computed(() => {
  const r = record.value
  const m = r?.agentMessage
  return typeof m === 'string' ? m : null
})

const pretty = computed(() => {
  const r = record.value
  if (!r || outputError.value)
    return null

  switch (props.stage) {
    // Hand-kept parity with validatePlanReview in server/internal/pipeline/completion_detector.go.
    case 'plan_review':
      return {
        kind: 'plan_review' as const,
        summary: String(r.summary ?? ''),
        steps: (Array.isArray(r.steps) ? r.steps : []) as string[],
        filesTouched: (Array.isArray(r.filesTouched) ? r.filesTouched : []) as string[],
        testApproach: String(r.testApproach ?? ''),
      }
    case 'self_review':
      return {
        kind: 'self_review' as const,
        passed: Boolean(r.passed),
        summary: String(r.summary ?? ''),
        findings: (Array.isArray(r.findings) ? r.findings : []) as SelfReviewFinding[],
      }
    case 'finalization':
      return {
        kind: 'finalization' as const,
        summary: String(r.summary ?? ''),
        insights: (Array.isArray(r.insights) ? r.insights : []) as string[],
        openTodos: (Array.isArray(r.openTodos) ? r.openTodos : []) as string[],
        testPlan: (Array.isArray(r.testPlan) ? r.testPlan : []) as string[],
      }
    default:
      return null
  }
})

function shortPath(full: string): string {
  const parts = full.split('/')
  if (parts.length <= 3)
    return full
  return `…/${parts.slice(-3).join('/')}`
}
</script>

<template>
  <div class="flex flex-col gap-3.5">
    <!-- Plan -->
    <template v-if="pretty?.kind === 'plan_review'">
      <div>
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Summary
        </h4>
        <MarkdownText :text="pretty.summary" class="text-xs leading-relaxed text-fg bg-app px-2.5 py-2 rounded" />
      </div>
      <div v-if="pretty.steps.length > 0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Steps <span class="font-normal">({{ pretty.steps.length }})</span>
        </h4>
        <ol class="list-none p-0 m-0 flex flex-col gap-2">
          <li v-for="(step, i) in pretty.steps" :key="i" class="flex gap-2 bg-app rounded p-2 px-2.5 border-l-2 border-accent text-xs text-fg leading-relaxed">
            <span class="text-fg-mute tabular-nums">{{ i + 1 }}.</span>
            <MarkdownText :text="step" class="min-w-0" />
          </li>
        </ol>
      </div>
      <div v-if="pretty.filesTouched.length > 0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Files <span class="font-normal">({{ pretty.filesTouched.length }})</span>
        </h4>
        <ul class="list-none p-0 m-0 flex flex-wrap gap-1">
          <li v-for="f in pretty.filesTouched" :key="f">
            <code class="font-mono text-[0.6875rem] bg-raised text-fg-soft px-1.5 py-px rounded-sm inline-block break-all">{{ f }}</code>
          </li>
        </ul>
      </div>
      <div v-if="pretty.testApproach">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Test approach
        </h4>
        <MarkdownText :text="pretty.testApproach" class="text-xs leading-relaxed text-fg bg-app px-2.5 py-2 rounded" />
      </div>
    </template>

    <!-- Self-review -->
    <template v-else-if="pretty?.kind === 'self_review'">
      <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs mb-1">
        <div class="contents">
          <dt class="text-fg-mute uppercase text-[0.625rem]">
            Passed
          </dt>
          <dd class="text-fg">
            <code
              class="font-mono text-[0.625rem] px-1.5 py-px rounded font-semibold"
              :class="pretty.passed
                ? 'bg-success-soft text-success-text'
                : 'bg-danger-soft text-danger-text'"
            >
              {{ pretty.passed ? '✓ PASSED' : '✗ FAILED' }}
            </code>
          </dd>
        </div>
      </dl>
      <div class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Summary
        </h4>
        <MarkdownText :text="pretty.summary" class="text-xs leading-relaxed text-fg-mute bg-app px-2.5 py-2 rounded" />
      </div>
      <div v-if="pretty.findings.length > 0" class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Findings <span class="font-normal">({{ pretty.findings.length }})</span>
        </h4>
        <ul class="list-none p-0 m-0 flex flex-col gap-1 text-xs text-fg-mute">
          <li v-for="(f, i) in pretty.findings" :key="i" class="py-1 px-2 bg-app rounded leading-relaxed">
            <code v-if="f.severity" class="font-mono text-[0.625rem] bg-raised text-info-text px-1.5 py-px rounded font-semibold">{{ f.severity }}</code>
            <MarkdownText v-if="f.description" :text="f.description" class="inline-block align-top max-w-full" />
            <code v-if="f.file" class="font-mono text-[0.625rem] text-fg-mute ml-1">{{ shortPath(f.file) }}</code>
          </li>
        </ul>
      </div>
    </template>

    <!-- Finalization -->
    <template v-else-if="pretty?.kind === 'finalization'">
      <div class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Summary
        </h4>
        <MarkdownText :text="pretty.summary" class="text-xs leading-relaxed text-fg-mute bg-app px-2.5 py-2 rounded" />
      </div>
      <div v-if="pretty.insights.length > 0" class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Insights
        </h4>
        <ul class="list-none p-0 m-0 flex flex-col gap-1 text-xs text-fg-mute">
          <li v-for="(ins, i) in pretty.insights" :key="i" class="flex gap-1.5 py-1 px-2 bg-app rounded leading-relaxed">
            ★ <MarkdownText :text="ins" class="min-w-0" />
          </li>
        </ul>
      </div>
      <div v-if="pretty.openTodos.length > 0" class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Open Todos
        </h4>
        <ul class="list-none p-0 m-0 flex flex-col gap-1 text-xs text-fg-mute">
          <li v-for="(t, i) in pretty.openTodos" :key="i" class="flex gap-1.5 py-1 px-2 bg-app rounded leading-relaxed">
            <span class="text-fg-mute">☐</span> <MarkdownText :text="t" class="min-w-0" />
          </li>
        </ul>
      </div>
      <div v-if="pretty.testPlan.length > 0" class="mb-4 last:mb-0">
        <h4 class="text-[0.6875rem] font-semibold uppercase tracking-wider text-fg-mute mb-2">
          Test Plan
        </h4>
        <ul class="list-none p-0 m-0 flex flex-col gap-1 text-xs text-fg-mute">
          <li v-for="(t, i) in pretty.testPlan" :key="i" class="flex gap-1.5 py-1 px-2 bg-app rounded leading-relaxed">
            ✓ <MarkdownText :text="t" class="min-w-0" />
          </li>
        </ul>
      </div>
    </template>

    <!-- Error / unrecognized output -->
    <template v-else>
      <!-- Error banner -->
      <div v-if="outputError" class="rounded-md bg-danger-soft border border-danger-line px-3 py-2.5 mb-2">
        <div class="text-[0.625rem] font-semibold uppercase tracking-wider text-danger-text mb-1">
          Stage error
        </div>
        <p class="text-xs text-danger-text font-mono leading-relaxed whitespace-pre-wrap break-words">
          {{ outputError }}
        </p>
      </div>

      <!-- Agent prose captured alongside the error (e.g. "no json block" failure) -->
      <div v-if="agentMessage" class="mb-2">
        <div class="text-[0.625rem] font-semibold uppercase tracking-wider text-fg-faint mb-1.5">
          Agent output
        </div>
        <MarkdownText :text="agentMessage" class="text-xs text-fg-soft leading-relaxed bg-card/50 rounded px-3 py-2.5" />
      </div>

      <!-- Raw JSON collapse (only when there's something beyond error+agentMessage) -->
      <details v-if="!outputError && !agentMessage" class="mt-1">
        <summary class="cursor-pointer text-fg-mute text-[0.6875rem] select-none hover:text-fg-soft">
          Raw output
        </summary>
        <pre class="bg-raised/60 p-2 rounded text-[0.6875rem] text-fg-soft max-h-60 overflow-auto mt-1.5 whitespace-pre-wrap break-words">{{ JSON.stringify(output, null, 2) }}</pre>
      </details>
    </template>
  </div>
</template>
