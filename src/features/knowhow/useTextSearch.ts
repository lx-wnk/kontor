import type { Ref } from 'vue'
import { watchDebounced } from '@vueuse/core'
import { computed, ref } from 'vue'

const MIN_SEARCH = 2

/**
 * What the server finds in the text of the documents, as path and passage. A change of
 * `where` (another branch, a newer list) searches again.
 */
export function useTextSearch(query: Ref<string>, search: (text: string) => Promise<[path: string, snippet: string][]>, where: Ref<unknown> = ref()) {
  const text = computed(() => query.value.trim())
  const found = ref<{ query: string, snippets: Map<string, string>, failed?: boolean } | null>(null)
  let latest = 0
  watchDebounced([text, where], async ([asked]) => {
    const run = ++latest
    if (asked.length < MIN_SEARCH)
      return
    let result: typeof found.value
    try {
      result = { query: asked, snippets: new Map(await search(asked)) }
    }
    catch {
      result = { query: asked, snippets: new Map(), failed: true }
    }
    if (run === latest && asked === text.value)
      found.value = result
  }, { debounce: 300 })
  const hits = computed(() => found.value?.query === text.value ? found.value : null)
  const searching = computed(() => text.value.length >= MIN_SEARCH && !hits.value)
  return { hits, searching }
}
