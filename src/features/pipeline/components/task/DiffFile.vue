<script setup lang="ts">
import type { DraftComment } from '@/features/pipeline/composables/useLineComments'
import type { DiffLine } from '@/features/pipeline/composables/useTaskChanges'
import type { TaskChanges } from '@/features/pipeline/taskWork'
import { computed, nextTick, ref, shallowRef, useId, useTemplateRef, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useClipboardCopy } from '@/composables/useCopyId'
import DiffComment from '@/features/pipeline/components/task/DiffComment.vue'
import { useInjectedTaskWork } from '@/features/pipeline/composables/taskModalContext'
import { fetchFilePatch, parseDiffLines } from '@/features/pipeline/composables/useTaskChanges'
import { errorMessage } from '@/utils/errorMessage'

const props = defineProps<{ taskId: string, changes: TaskChanges, file: TaskChanges['files'][number] }>()

const MAX_LINES = 2000
const MAX_QUOTE = 300

const { comments } = useInjectedTaskWork()
const { copy, copied } = useClipboardCopy()

const STATUS: Record<TaskChanges['files'][number]['status'], { label: string, tone: string }> = {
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

const saved = computed(() => comments.drafts.value.comments.filter(c => c.path === props.file.path))
// A file with comments opens by itself, so none is overlooked.
const open = ref(saved.value.length > 0)
const panelId = useId()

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
    lines.value = parsed
    tooLarge.value = body.tooLarge
    loaded.value = true
  }
  catch (e) {
    if (call === latest)
      error.value = errorMessage(e)
  }
}

watch(() => [open.value, props.changes.revision, props.changes.base], () => {
  if (open.value && !props.file.binary)
    void load()
}, { immediate: true })

// Fields opened but not saved yet.
const started = ref<DraftComment[]>([])
const items = computed(() => [...saved.value, ...started.value.filter(s => !saved.value.some(c => c.id === s.id))])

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
// Without its line a comment is still shown and sent.
const detached = computed(() => {
  if (!loaded.value && !error.value && !props.file.binary)
    return []
  const placed = new Set([...byLine.value.values()].flat())
  return items.value.filter(c => !placed.has(c))
})

const showAll = ref(false)
const shown = computed(() =>
  showAll.value || Math.max(-1, ...byLine.value.keys()) >= MAX_LINES ? lines.value : lines.value.slice(0, MAX_LINES),
)

// One tab stop per file; the arrow keys move between its lines.
const table = useTemplateRef<HTMLTableElement>('table')
const toggle = useTemplateRef<HTMLElement>('toggle')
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
  if (started.value.some(s => s.side === at.side && s.line === at.line))
    return
  started.value = [...started.value, {
    ...at,
    id: `${Date.now()}-${Math.random().toString(36).slice(2)}`,
    path: props.file.path,
    quote: quoteOf(line),
    text: '',
    revision: props.changes.revision,
  }]
}

function close(comment: DraftComment): void {
  started.value = started.value.filter(s => s.id !== comment.id)
  void nextTick(() => (table.value?.querySelector<HTMLElement>(`[data-line="${comment.side}:${comment.line}"]`) ?? toggle.value)?.focus())
}
function save(comment: DraftComment, text: string): void {
  comments.put(props.taskId, { ...comment, text })
  close(comment)
}
function remove(comment: DraftComment): void {
  comments.remove(props.taskId, comment.id)
  close(comment)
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
      <span v-if="saved.length" class="k-count" :aria-label="`${saved.length} comment${saved.length === 1 ? '' : 's'}`">{{ saved.length }}</span>
      <span class="shrink-0 text-[0.6875rem]" :class="STATUS[file.status].tone">{{ STATUS[file.status].label }}</span>
      <span v-if="!file.binary" class="shrink-0 font-mono text-[0.6875rem]">
        <span class="text-success-text">+{{ file.additions }}</span>
        <span class="text-danger-text"> -{{ file.deletions }}</span>
      </span>
    </button>

    <div v-if="open" :id="panelId" class="border-t border-line">
      <div v-if="detached.length" class="flex flex-col gap-2 border-b border-line p-3" data-testid="diff-detached">
        <DiffComment
          v-for="c in detached"
          :key="c.id"
          :comment="c"
          :label="label(c)"
          detached
          :outdated="c.revision !== changes.revision"
          @save="text => save(c, text)"
          @cancel="close(c)"
          @remove="remove(c)"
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
                      @save="text => save(c, text)"
                      @cancel="close(c)"
                      @remove="remove(c)"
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
