<script setup lang="ts">
import type { CustomPalette, PaletteColors } from '@/utils/palettes'
import { computed, reactive, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppInput from '@/components/ui/AppInput.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppModalHeader from '@/components/ui/AppModalHeader.vue'
import { backgroundFits, isHex, paletteTokens } from '@/utils/palettes'

/** `editing` is a saved palette that can also be deleted; otherwise `palette` is the start of a new one. */
const props = defineProps<{ palette: CustomPalette, editing: boolean }>()
const emit = defineEmits<{ close: [], save: [palette: CustomPalette], delete: [] }>()

const MODES = [{ id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }] as const
const COLORS: { id: keyof PaletteColors, label: string, hint?: string }[] = [
  { id: 'bg', label: 'Background' },
  { id: 'ink', label: 'Text' },
  { id: 'accent', label: 'Accent', hint: 'Selection, current page' },
  { id: 'green', label: 'Green', hint: 'Working, success' },
  { id: 'yellow', label: 'Yellow', hint: 'Needs you' },
  { id: 'red', label: 'Red', hint: 'Errors' },
  { id: 'blue', label: 'Blue', hint: 'Links, focus, info' },
]

const BARE_HEX = /^[0-9a-f]{6}$/i

const label = ref(props.palette.label)
const draft = reactive({ dark: { ...props.palette.dark }, light: { ...props.palette.light } })
// What the previews show: the last valid value of each field, so half-typed ones do not break them.
const valid = reactive({ dark: { ...props.palette.dark }, light: { ...props.palette.light } })
const confirmDelete = ref(false)

function setColor(mode: 'dark' | 'light', id: keyof PaletteColors, value: string) {
  const text = value.trim()
  const hex = BARE_HEX.test(text) ? `#${text}` : text
  draft[mode][id] = hex
  if (isHex(hex))
    valid[mode][id] = hex
}

const problem = computed(() => {
  for (const mode of MODES) {
    const wrong = COLORS.find(c => !isHex(draft[mode.id][c.id]))
    if (wrong)
      return `${mode.label}, ${wrong.label.toLowerCase()}: enter a colour like #1A2B3C.`
    if (!backgroundFits(draft[mode.id], mode.id))
      return `${mode.label}: this background is too ${mode.id === 'dark' ? 'light' : 'dark'} to read text on.`
  }
  return label.value.trim() ? '' : 'Give the palette a name.'
})

function save() {
  if (!problem.value)
    emit('save', { id: props.palette.id, label: label.value.trim(), dark: { ...draft.dark }, light: { ...draft.light } })
}
</script>

<template>
  <AppModal open width="560px" labelled-by="palette-title" @close="emit('close')">
    <AppModalHeader id="palette-title" :title="editing ? 'Edit palette' : 'New palette'" @close="emit('close')" />
    <form id="palette-form" class="k-dialog__body pt-4" novalidate @submit.prevent="save">
      <AppInput v-model="label" label="Name" maxlength="40" data-autofocus data-testid="palette-name" />
      <div class="palette-grid">
        <span />
        <span v-for="m in MODES" :key="m.id" class="k-field__label">{{ m.label }}</span>
        <span />
        <span v-for="m in MODES" :key="m.id" class="theme-prev" :data-theme="`custom-${m.id}`" :style="paletteTokens(valid[m.id], m.id)" aria-hidden="true"><i class="pv-side" /><i class="pv-l1" /><i class="pv-l2" /><i class="pv-chip" /><i class="pv-dots"><b /><b /><b /><b /></i></span>
        <template v-for="color in COLORS" :key="color.id">
          <span class="min-w-0"><span class="k-field__label block">{{ color.label }}</span><span v-if="color.hint" class="k-field__hint block">{{ color.hint }}</span></span>
          <span v-for="m in MODES" :key="m.id" class="palette-field">
            <input
              type="color"
              class="palette-swatch"
              :value="valid[m.id][color.id]"
              :aria-label="`${color.label}, ${m.label}, colour picker`"
              @input="setColor(m.id, color.id, ($event.target as HTMLInputElement).value)"
            >
            <input
              class="k-input k-input--mono"
              :value="draft[m.id][color.id]"
              :aria-label="`${color.label}, ${m.label}`"
              :aria-invalid="isHex(draft[m.id][color.id]) ? undefined : 'true'"
              spellcheck="false"
              :data-testid="`palette-${m.id}-${color.id}`"
              @input="setColor(m.id, color.id, ($event.target as HTMLInputElement).value)"
            >
          </span>
        </template>
      </div>
      <p class="k-field__hint">
        Kontor derives the surfaces and lines from these colours, and makes text lighter or darker where it would be hard to read. The palette is stored in this browser.
      </p>
    </form>
    <footer class="k-dialog__foot items-center">
      <span class="k-field__error mr-auto" role="status" data-testid="palette-problem">{{ problem }}</span>
      <AppButton v-if="editing" :variant="confirmDelete ? 'danger' : 'ghost'" data-testid="palette-delete" @click="confirmDelete ? emit('delete') : confirmDelete = true">
        {{ confirmDelete ? 'Delete for good' : 'Delete' }}
      </AppButton>
      <AppButton @click="emit('close')">
        Cancel
      </AppButton>
      <AppButton type="submit" form="palette-form" variant="primary" :disabled="!!problem" data-testid="palette-save">
        Save
      </AppButton>
    </footer>
  </AppModal>
</template>

<style scoped>
.palette-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1fr); gap: var(--space-8) var(--space-16); align-items: center; }
.palette-field { display: flex; gap: var(--space-8); min-width: 0; }
.palette-swatch { flex: none; width: var(--size-control); height: var(--size-control); padding: 2px; border: 1px solid var(--line-strong); border-radius: var(--radius-md); background: var(--surface-2); cursor: pointer; }
.pv-dots { left: 64px; top: 40px; display: flex !important; gap: var(--space-4); }
.pv-dots b { width: var(--space-8); height: var(--space-8); border-radius: var(--radius-full); background: var(--patina); }
.pv-dots b:nth-child(2) { background: var(--signal-fill); }
.pv-dots b:nth-child(3) { background: var(--danger); }
.pv-dots b:nth-child(4) { background: var(--info); }
@media (max-width: 520px) {
  .palette-grid { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  .palette-grid > span:nth-child(3n + 1) { grid-column: 1 / -1; }
  .palette-grid > span:empty { display: none; }
}
</style>
