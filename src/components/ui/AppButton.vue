<script setup lang="ts">
type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'info' | 'success' | 'outline'
type Size = 'sm' | 'md'
type ButtonType = 'button' | 'submit' | 'reset'

withDefaults(defineProps<{
  variant?: Variant
  size?: Size
  disabled?: boolean
  type?: ButtonType
}>(), {
  variant: 'secondary',
  size: 'md',
  disabled: false,
  type: 'button',
})

// info and success have no k-btn variant: fills with the contrast-safe text tokens.
const variantClass: Record<Variant, string> = {
  primary: 'k-btn--primary',
  secondary: 'k-btn--secondary',
  ghost: 'k-btn--ghost',
  danger: 'k-btn--danger',
  info: 'bg-info text-accent-contrast hover:brightness-110',
  success: 'bg-success text-on-success hover:brightness-110',
  outline: 'bg-transparent border-[var(--line-strong)] text-[var(--ink-soft)] hover:bg-[var(--surface-2)]',
}
</script>

<template>
  <button
    :type="type"
    :disabled="disabled"
    class="k-btn"
    :class="[
      size === 'sm' && 'k-btn--sm',
      variantClass[variant],
    ]"
  >
    <slot />
  </button>
</template>
