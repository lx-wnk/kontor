// Types of a task's work after the run. Hand-kept parity with Go:
// server/internal/taskwork (Outcome, Actions, Refusal) and
// server/internal/api/tasks (changes_routes.go, followup_routes.go, landing_routes.go).

import type { PullRequestMerge } from '@/types'

export type TaskWorkAction = 'followUp' | 'merge' | 'pullRequest' | 'discard'
/** What the outcome bar may be busy with. */
export type RunningAction = TaskWorkAction | 'mergeApproval'

export interface TaskOutcome {
  kind: 'merged' | 'discarded'
  branch: string
  target: string
  at: string
  recoveryRef: string | null
  /** The command that brings discarded work back. */
  restoreCommand: string | null
}

export interface ChangedFile {
  path: string
  oldPath: string | null
  status: 'added' | 'modified' | 'deleted' | 'renamed'
  additions: number
  deletions: number
  binary: boolean
}

/** GET /api/tasks/{id}/changes */
export interface TaskChanges {
  available: boolean
  /** Why there is nothing to show; set when `available` is false. */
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
  files: ChangedFile[]
  /** More than 2000 files. */
  truncated: boolean
  dirty: string[]
  dirtyCount: number
  actions: Record<TaskWorkAction, { enabled: boolean, reason: string }>
  outcome: TaskOutcome | null
}

/** GET /api/tasks/{id}/changes/file */
export interface TaskFilePatch {
  patch: string
  tooLarge: boolean
}

export interface LineComment {
  path: string
  line: number
  side: 'old' | 'new'
  quote: string
  text: string
}

/** Body of POST /api/tasks/{id}/follow-up */
export interface FollowUpRequest {
  message: string
  comments: LineComment[]
  includeChecks: boolean
}

/** GET /api/tasks/{id}/pull-request */
export interface TaskPullRequest {
  number: number
  url: string
  state: 'draft' | 'open' | 'merged' | 'closed'
  headSha: string
  base: string
  /** How the project merges approved pull requests; '' is never. */
  mergeMethod: PullRequestMerge
  checks: {
    state: 'success' | 'failure' | 'pending' | 'none'
    failed: { name: string, url: string | null }[]
    total: number
  }
}

/** Answer of POST /api/tasks/{id}/merge and /discard; `kept` names what could not be cleaned up. */
export interface LandingReply {
  outcome: TaskOutcome
  kept: string[]
}

/** Body of a 409 from follow-up, merge, pull-request and discard. */
export interface TaskWorkRefusal {
  code:
    | 'busy'
    | 'stale'
    | 'dirty_worktree'
    | 'dirty_checkout'
    | 'wrong_branch'
    | 'conflict'
    | 'nested_repo'
    | 'unavailable'
  error: string
  files?: string[]
}
