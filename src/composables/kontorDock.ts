import { readonly, ref } from 'vue'

// Something the user handed to the Kontor session: it rides along with the next
// message they send, it never sends one by itself.
export interface DockRef {
  kind: 'note' | 'agent' | 'page'
  id: string
  label: string
}

// Module singletons: the topbar, the views and the dock itself share one dock.
const open = ref(false)
// Shown in a large dialog instead of the column at the side.
const popout = ref(false)
const context = ref<DockRef[]>([])
const pendingPrefill = ref<string | null>(null)
const queued = ref<string[]>([])

export const DOCK_WIDTH = { min: 320, standard: 400, max: 900 } as const
const WIDTH_KEY = 'kontor-dock-width'
const clampWidth = (px: number) => Math.round(Math.min(DOCK_WIDTH.max, Math.max(DOCK_WIDTH.min, px)))
const width = ref(clampWidth(Number(localStorage.getItem(WIDTH_KEY)) || DOCK_WIDTH.standard))

function setWidth(px: number): void {
  width.value = clampWidth(px)
  localStorage.setItem(WIDTH_KEY, String(width.value))
}

function setOpen(next: boolean): void {
  open.value = next
  popout.value = false
}

function attach(item: DockRef, opts: { open?: boolean } = {}): void {
  if (!context.value.some(r => r.kind === item.kind && r.id === item.id))
    context.value = [...context.value, item]
  if (opts.open)
    open.value = true
}

function detach(id: string): void {
  context.value = context.value.filter(r => r.id !== id)
}

function takePrefill(): string | null {
  const text = pendingPrefill.value
  pendingPrefill.value = null
  return text
}

function queue(text: string): void {
  if (text.trim())
    queued.value = [...queued.value, text]
}

function takeQueued(): string[] {
  const texts = queued.value
  queued.value = []
  return texts
}

export function useKontorDock() {
  return {
    open,
    toggle: () => setOpen(!open.value),
    show: () => { open.value = true },
    hide: () => setOpen(false),
    popout,
    width: readonly(width),
    setWidth,
    context: readonly(context),
    attach,
    detach,
    // Text for the composer, not a message: the dock puts it in the field.
    prefill: (text: string) => { pendingPrefill.value = text },
    takePrefill,
    // A message the user already wrote elsewhere (the Zentrale composer); the dock sends it once open.
    queue,
    takeQueued,
  }
}
