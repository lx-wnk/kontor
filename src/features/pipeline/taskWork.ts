// Hand-kept parity with server/internal/api/tasks (GET /changes, GET /pull-request, POST /follow-up).

export interface TaskChanges {
  available: boolean
  /** Why there is nothing to show; set when not available. */
  reason: string
  branch: string
  target: string | null
  hasWorktree: boolean
  branchIsKontors: boolean
  base: string | null
  head: string
  revision: string
  /** Newest first, at most 100. */
  commits: { sha: string, subject: string }[]
  files: { path: string, oldPath: string | null, status: 'added' | 'modified' | 'deleted' | 'renamed', additions: number, deletions: number, binary: boolean }[]
  /** More than 2000 files. */
  truncated: boolean
  dirty: string[]
  dirtyCount: number
  actions: Record<'followUp' | 'merge' | 'pullRequest' | 'discard', { enabled: boolean, reason: string }>
  outcome: TaskOutcome | null
}

export interface TaskOutcome { kind: 'merged' | 'discarded', branch: string, target: string, at: string, recoveryRef: string | null }

export interface LineComment { path: string, line: number, side: 'old' | 'new', quote: string, text: string }

export interface TaskPullRequest {
  number: number
  url: string
  state: 'draft' | 'open' | 'merged' | 'closed'
  headSha: string
  checks: { state: 'success' | 'failure' | 'pending' | 'none', failed: { name: string, url: string | null }[], total: number }
}
