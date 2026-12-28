import { ref } from 'vue'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'

// Mirrors pullRequestView / issueView / repoSummary in
// server/internal/api/github/handler.go. That handler owns the wire shape; these
// names must match its json tags. "none" covers both "GitHub reports no check
// runs" and "the lookup itself failed" -- the handler collapses them on purpose,
// so nothing here may try to tell them apart. `total` can exceed
// passed + failed while runs are queued.
export interface GitHubChecks {
  state: 'success' | 'failure' | 'pending' | 'none'
  passed: number
  failed: number
  total: number
  url: string
}

// Why an item is listed for the user. Optional on the items below: a server
// older than involvement tracking omits both keys.
export type Involvement = 'review_requested' | 'author' | 'assignee' | 'mentioned'
export type GitHubReviewState = 'approved' | 'changes_requested' | 'review_required' | null

export interface GitHubPullRequest {
  number: number
  title: string
  author: string
  url: string
  draft: boolean
  updatedAt: string
  createdAt?: string
  // Optional: a server older than the check-run field omits the key entirely.
  checks?: GitHubChecks
  involvement?: Involvement[]
  reviewState?: GitHubReviewState
}

export interface GitHubIssue {
  number: number
  title: string
  author: string
  url: string
  updatedAt: string
  createdAt?: string
  involvement?: Involvement[]
}

export interface GitHubRepoSummary {
  repo: string
  pullRequests: GitHubPullRequest[]
  // Optional: a server older than issue tracking omits the key entirely.
  issues?: GitHubIssue[]
  error?: string
}

// States only what is known. The route maps every Gate.Authorize failure to
// 403 — missing grant, rate limit, unreadable grant store alike — so the
// fallback names no cause, matching useResources' DENIED_FALLBACK.
const DENIED_FALLBACK = 'The GitHub route refused this read (HTTP 403) without giving a reason.'

export function useGitHubSummary() {
  const repos = ref<GitHubRepoSummary[]>([])
  const loading = ref(true)
  // The first answer is in. A later load keeps it on screen until the next one arrives.
  const loaded = ref(false)
  const error = ref<string | null>(null)
  const denied = ref<string | null>(null)
  // 503 from the route means github.token is unset: the request was answered,
  // but nothing was ever asked of GitHub. Held apart from
  // `error` because the fix is different — configure it, not repair it.
  const unconfigured = ref(false)

  // Concurrent callers share one request: one summary costs nine GitHub searches.
  let inflight: Promise<void> | null = null
  let inflightRefresh = false

  // `refresh` asks the server to skip its short search cache (an explicit user
  // action only). `afterWrite` is for a caller that has just changed what the
  // summary shows (exclude, undo, merge): a request already in flight was sent
  // before that write, so it must not answer for it. Either case queues a new
  // load behind the one in flight instead of joining it.
  function fetchSummary(opts: { refresh?: boolean, afterWrite?: boolean } = {}): Promise<void> {
    const refresh = opts.refresh ?? false
    if (inflight && !opts.afterWrite && (inflightRefresh || !refresh))
      return inflight
    const next: Promise<void> = (inflight ? inflight.then(() => load(refresh)) : load(refresh)).finally(() => {
      if (inflight === next)
        inflight = null
    })
    inflight = next
    inflightRefresh = refresh
    return next
  }

  async function load(refresh: boolean): Promise<void> {
    loading.value = true
    let failure: string | null = null
    let refusal: string | null = null
    let withoutToken = false
    try {
      const res = await fetch(refresh ? '/api/github/summary?refresh=1' : '/api/github/summary')
      if (res.status === 503) {
        withoutToken = true
        repos.value = []
        return
      }
      if (res.status === 403) {
        refusal = await readErrorMessage(res, DENIED_FALLBACK)
        repos.value = []
        return
      }
      if (!res.ok)
        throw new Error(await readErrorMessage(res, `Failed to load the GitHub summary (HTTP ${res.status})`))
      const body = await res.json() as { repos?: GitHubRepoSummary[] }
      repos.value = body.repos ?? []
    }
    catch (e) {
      // Cleared on failure: leaving the previous answer on screen under a
      // failure notice would misreport what GitHub holds now.
      repos.value = []
      failure = errorMessage(e, 'Failed to load the GitHub summary')
    }
    finally {
      error.value = failure
      denied.value = refusal
      unconfigured.value = withoutToken
      loading.value = false
      loaded.value = true
    }
  }

  return { repos, loading, loaded, error, denied, unconfigured, fetchSummary }
}

/**
 * Thrown by mergePullRequest so the panel can tell a refusal apart from a
 * GitHub-side failure: 403 is this server refusing (the repository is in
 * `github.exclude`, or no `github.merge` grant exists), anything else came back
 * from GitHub — a conflict, branch protection, an unmergeable head.
 */
export class MergeRefused extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'MergeRefused'
    this.status = status
  }
}

export async function mergePullRequest(repo: string, number: number): Promise<string> {
  const res = await fetch('/api/github/merge', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Origin': window.location.origin },
    body: JSON.stringify({ repo, number }),
  })
  if (!res.ok)
    throw new MergeRefused(await readErrorMessage(res, `Merge failed (HTTP ${res.status})`), res.status)
  const body = await res.json() as { sha?: string }
  return body.sha ?? ''
}
