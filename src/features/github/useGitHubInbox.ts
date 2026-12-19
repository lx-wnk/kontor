import { computed, ref } from 'vue'
import { useGitHubSummary } from '@/features/cockpit'
import { flattenItems, isFresh } from './githubModel'

export const SEEN_AT_KEY = 'github-seen-at'

// One shared summary for the page and the sidebar count, so the count never
// costs a second round of GitHub searches.
const summary = useGitHubSummary()
const items = computed(() => flattenItems(summary.repos.value))

function readSeenAt(): number | null {
  const n = Number(localStorage.getItem(SEEN_AT_KEY))
  return n > 0 ? n : null
}
const seenAt = ref(readSeenAt())

let started = false
function ensureLoaded() {
  if (started)
    return
  started = true
  void summary.fetchSummary().then(() => {
    // First ever load: nothing is "new" yet, the visit clock starts here.
    if (seenAt.value === null)
      markSeen()
  })
}

function markSeen() {
  const now = Date.now()
  localStorage.setItem(SEEN_AT_KEY, String(now))
  seenAt.value = now
}

/** Items updated after the last visit of the GitHub page (`github-seen-at`). */
export function useGitHubFresh() {
  ensureLoaded()
  const fresh = computed(() => (seenAt.value === null ? 0 : items.value.filter(i => isFresh(i, seenAt.value as number)).length))
  return { fresh, markSeen }
}

export function useGitHubInbox() {
  ensureLoaded()
  return { ...summary, items, seenAt, markSeen }
}

/** Test seam: forget module state. */
export function resetGitHubInbox() {
  started = false
  seenAt.value = readSeenAt()
}
