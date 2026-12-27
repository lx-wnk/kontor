<script setup lang="ts">
import type { DraftComment } from '@/features/pipeline/composables/useLineComments'
import type { DiffLine } from '@/features/pipeline/composables/useTaskChanges'
import type { ChangedFile, TaskChanges } from '@/features/pipeline/taskWork'
import { computed, nextTick, ref, shallowRef, useId, useTemplateRef, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useClipboardCopy } from '@/composables/useCopyId'
import DiffComment from '@/features/pipeline/components/task/DiffComment.vue'
import { useInjectedTaskWork } from '@/features/pipeline/composables/taskModalContext'
import { textOf } from '@/features/pipeline/composables/useLineComments'
import { fetchFilePatch, parseDiffLines } from '@/features/pipeline/composables/useTaskChanges'
import { errorMessage } from '@/utils/errorMessage'

const props = defineProps<{ taskId: string, changes: TaskChanges, file: ChangedFile }>()

const MAX_LINES = 2000
const MAX_QUOTE = 300

const { comments } = useInjectedTaskWork()
const { copy, copied } = useClipboardCopy()

const STATUS: Record<ChangedFile['status'], { label: string, tone: string }> = {
  added: { label: 'Added', tone: 'text-success-text' },
  modified: { label: 'Modified', tone: 'text-info-text' },
  deleted: { label: 'Deleted', tone: 'text-danger-text' },
  renamed: { label: 'Renamed', tone: 'text-warning-text' },
}
const LINE_CLASS: Record<DiffLine['kind'], string> = {
  add: 'bg-success-soft text-success-text',
  del: 'bg-danger-soft text-danger-text',
  context: 'text-fg-soft',
  meta: 'text-fg-mute',
}
const SIGN: Record<DiffLine['kind'], string> = { add: '+', del: '-', context: '', meta: '' }

// The same array while this file's comments are the same, so typing in one file doesn't render the others again.
const items = computed<DraftComment[]>((old) => {
  const now = comments.drafts.value.comments.filter(c => c.path === props.file.path)
  return old?.length === now.length && now.every((c, i) => c === old[i]) ? old : now
})
const count = computed(() => items.value.filter(textOf).length)
// A file with comments opens by itself, so none is overlooked.
const open = ref(items.value.length > 0)
const panelId = useId()

const table = useTemplateRef<HTMLTableElement>('table')
const toggle = useTemplateRef<HTMLElement>('toggle')
const panel = useTemplateRef<HTMLElement>('panel')

function fieldOf(id: string): HTMLTextAreaElement | null | undefined {
  return [...panel.value?.querySelectorAll<HTMLElement>('[data-comment]') ?? []].find(el => el.dataset.comment === id)?.querySelector('textarea')
}
/** Changes what is shown; a field that is being typed in keeps the focus when it moves with its comment. */
async function keepingFocus(change: () => void): Promise<void> {
  const field = document.activeElement
  const id = field instanceof HTMLTextAreaElement && panel.value?.contains(field) && field.closest<HTMLElement>('[data-comment]')?.dataset.comment
  const at = id ? field.selectionStart : 0
  change()
  if (!id)
    return
  await nextTick()
  if (!field.isConnected) {
    fieldOf(id)?.focus()
    fieldOf(id)?.setSelectionRange(at, at)
  }
}

const lines = shallowRef<DiffLine[]>([])
const tooLarge = ref(false)
const loaded = ref(false)
const error = ref('')
let latest = 0

async function load(): Promise<void> {
  const call = ++latest
  error.value = ''
  try {
    const body = await fetchFilePatch(props.taskId, props.changes, props.file)
    const parsed = parseDiffLines(body.patch)
    if (call !== latest)
      return
    await keepingFocus(() => {
      lines.value = parsed
      tooLarge.value = body.tooLarge
      loaded.value = true
    })
  }
  catch (e) {
    if (call === latest)
      await keepingFocus(() => error.value = errorMessage(e))
  }
}

watch([open, () => props.changes.revision, () => props.changes.base], () => {
  if (open.value && !props.file.binary)
    void load()
}, { immediate: true })

/** Where a line's comments belong: a removed line has only an old number. */
function anchor(line: DiffLine): { side: 'old' | 'new', line: number } | null {
  if (line.new !== null)
    return { side: 'new', line: line.new }
  return line.old !== null ? { side: 'old', line: line.old } : null
}
const quoteOf = (line: DiffLine) => line.text.slice(0, MAX_QUOTE)
const label = (c: { side: 'old' | 'new', line: number }) => `Comment on ${c.side === 'old' ? 'removed ' : ''}line ${c.line}`

const byLine = computed(() => {
  const open = new Map<string, DraftComment[]>()
  for (const c of items.value)
    open.set(`${c.side}:${c.line}`, [...open.get(`${c.side}:${c.line}`) ?? [], c])
  const found = new Map<number, DraftComment[]>()
  if (!open.size)
    return found
  lines.value.forEach((line, i) => {
    const at = anchor(line)
    const here = at && open.get(`${at.side}:${at.line}`)?.filter(c => c.quote === quoteOf(line))
    if (here?.length)
      found.set(i, here)
  })
  return found
})
const showAll = ref(false)
const shown = computed(() => showAll.value ? lines.value : lines.value.slice(0, MAX_LINES))

const placed = computed(() => new Set([...byLine.value.values()].flat()))
// Without its line on screen a comment is still shown and sent.
const detached = computed(() => {
  if (error.value)
    return items.value
  if (!loaded.value && !props.file.binary)
    return []
  const visible = new Set([...byLine.value].flatMap(([i, here]) => i < shown.value.length ? here : []))
  return items.value.filter(c => !visible.has(c))
})

// One tab stop per file; the arrow keys move between its lines.
const current = ref<number | null>(null)
const tabStop = computed(() => {
  if (current.value !== null && shown.value[current.value] && anchor(shown.value[current.value]))
    return current.value
  return shown.value.findIndex(l => anchor(l))
})
function move(event: KeyboardEvent, by: 1 | -1): void {
  event.preventDefault()
  const buttons = [...table.value?.querySelectorAll<HTMLElement>('button[data-line]') ?? []]
  buttons[buttons.indexOf(event.currentTarget as HTMLElement) + by]?.focus()
}

function start(line: DiffLine): void {
  const at = anchor(line)!
  const quote = quoteOf(line)
  const begun = items.value.find(c => !c.text && c.side === at.side && c.line === at.line && c.quote === quote)
  const id = begun?.id ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`
  if (!begun)
    comments.put(props.taskId, { ...at, id, path: props.file.path, quote, text: '', draft: '', revision: props.changes.revision })
  void nextTick(() => fieldOf(id)?.focus())
}

function focusLine(comment: DraftComment): void {
  void nextTick(() => (table.value?.querySelector<HTMLElement>(`[data-line="${comment.side}:${comment.line}"]`) ?? toggle.value)?.focus())
}
</script>

<template>
  <li class="rounded-md border border-line bg-app" data-testid="diff-file">
    <button
      ref="toggle"
      type="button"
      class="flex w-full items-center gap-2 px-3 py-2 text-left text-xs hover:bg-raised rounded-md"
      :aria-expanded="open"
      :aria-controls="open ? panelId : undefined"
      @click="open = !open"
    >
      <AppIcon name="chevron" class="text-fg-mute transition-transform" :class="open ? 'rotate-90' : ''" />
      <span class="min-w-0 flex-1 break-all font-mono text-fg"><span v-if="file.oldPath" class="text-fg-mute">{{ file.oldPath }} → </span>{{ file.path }}</span>
      <span v-if="count" class="k-count" :aria-label="`${count} comment${count === 1 ? '' : 's'}`">{{ count }}</span>
      <span class="shrink-0 text-[0.6875rem]" :class="STATUS[file.status].tone">{{ STATUS[file.status].label }}</span>
      <span v-if="!file.binary" class="shrink-0 font-mono text-[0.6875rem]">
        <span class="text-success-text">+{{ file.additions }}</span>
        <span class="text-danger-text"> -{{ file.deletions }}</span>
      </span>
    </button>

    <div v-if="open" :id="panelId" ref="panel" class="border-t border-line">
      <div v-if="detached.length" class="flex flex-col gap-2 border-b border-line p-3" data-testid="diff-detached">
        <DiffComment
          v-for="c in detached"
          :key="c.id"
          :comment="c"
          :label="label(c)"
          detached
          :task-id="taskId"
          :outdated="c.revision !== changes.revision && !placed.has(c)"
          @closed="focusLine(c)"
        />
      </div>

      <p v-if="file.binary" class="px-3 py-2 text-xs text-fg-mute">
        Binary file
      </p>
      <div v-else-if="error" role="alert" class="flex flex-wrap items-center gap-2 px-3 py-2 text-xs text-danger-text">
        Could not load this file's changes: {{ error }}
        <AppButton size="sm" variant="outline" @click="load">
          Try again
        </AppButton>
      </div>
      <p v-else-if="!loaded" class="px-3 py-2 text-xs text-fg-mute">
        Loading…
      </p>
      <div v-else-if="tooLarge" class="flex flex-wrap items-center gap-2 px-3 py-2 text-xs text-fg-mute">
        Too large to show here.
        <code class="break-all font-mono text-fg-soft">{{ file.path }}</code>
        <AppButton size="sm" variant="outline" @click="copy(file.path)">
          {{ copied ? 'Copied' : 'Copy path' }}
        </AppButton>
      </div>
      <p v-else-if="!lines.length" class="px-3 py-2 text-xs text-fg-mute">
        No lines changed.
      </p>
      <!-- A query container, so that a comment stays as wide as the visible part while long lines scroll. -->
      <div v-else class="@container overflow-x-auto">
        <table ref="table" class="min-w-full border-collapse font-mono text-xs leading-6" :aria-label="`Changes in ${file.path}`">
          <tbody>
            <template v-for="(line, i) in shown" :key="i">
              <tr :class="LINE_CLASS[line.kind]" data-testid="diff-line">
                <td class="sticky left-0 w-px select-none bg-app p-0">
                  <button
                    v-if="anchor(line)"
                    type="button"
                    :data-line="`${anchor(line)!.side}:${anchor(line)!.line}`"
                    :aria-label="label(anchor(line)!)"
                    :tabindex="i === tabStop ? 0 : -1"
                    class="flex w-full gap-2 border-r border-line px-2 text-[0.6875rem] text-fg-mute hover:bg-accent-soft hover:text-accent focus-visible:-outline-offset-2!"
                    @click="start(line)"
                    @focus="current = i"
                    @keydown.down="move($event, 1)"
                    @keydown.up="move($event, -1)"
                  >
                    <span class="min-w-[4ch] flex-1 text-right">{{ line.old }}</span>
                    <span class="min-w-[4ch] flex-1 text-right">{{ line.new }}</span>
                  </button>
                </td>
                <td class="w-px select-none pl-2 pr-1">
                  {{ SIGN[line.kind] }}
                </td>
                <td class="whitespace-pre pr-3" v-text="line.text" />
              </tr>
              <tr v-if="byLine.has(i)">
                <td colspan="3" class="p-0">
                  <div class="sticky left-0 flex w-[100cqw] flex-col gap-2 p-2 leading-5">
                    <DiffComment
                      v-for="c in byLine.get(i)"
                      :key="c.id"
                      :comment="c"
                      :label="label(c)"
                      :task-id="taskId"
                      @closed="focusLine(c)"
                    />
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
        <div v-if="shown.length < lines.length" class="sticky left-0 w-[100cqw] border-t border-line p-2">
          <AppButton size="sm" variant="outline" @click="showAll = true">
            Show the remaining {{ lines.length - shown.length }} lines
          </AppButton>
        </div>
      </div>
    </div>
  </li>
</template>
