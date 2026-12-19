<script setup lang="ts">
import type { ChipTone } from '../../utils/statusColors'

const props = withDefaults(defineProps<{
  tone?: ChipTone
  mono?: boolean
  uppercase?: boolean
  bordered?: boolean
}>(), {
  tone: 'neutral',
  mono: false,
  uppercase: false,
  bordered: true,
})

// Full literal class strings per tone so Tailwind v4 can statically extract them.
const toneClasses: Record<ChipTone, string> = {
  success: 'k-pill--working',
  warning: 'k-pill--waiting',
  danger: 'k-pill--error',
  info: 'k-pill--info',
  neutral: 'k-pill--idle',
  accent: 'bg-[var(--brick-soft)] text-[var(--brick)]',
}
</script>

<template>
  <span
    class="k-pill !h-auto !px-1.5 !py-px !rounded !text-[0.625rem] !leading-tight"
    :class="[
      toneClasses[props.tone],
      props.bordered ? 'border border-[color-mix(in_srgb,currentColor_30%,transparent)]' : '',
      props.mono ? 'font-mono' : '',
      props.uppercase ? 'uppercase' : '',
    ]"
  ><slot /></span>
</template>
