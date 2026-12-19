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
const context = ref<DockRef[]>([])
const pendingPrefill = ref<string | null>(null)
const queued = ref<string[]>([])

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
    toggle: () => { open.value = !open.value },
    show: () => { open.value = true },
    hide: () => { open.value = false },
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
