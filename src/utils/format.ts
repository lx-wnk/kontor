import type { ErrorState } from '../sdk.generated'
import type { TokenUsage } from '../types'

const MODEL_RE = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?$/

const ERROR_STATE_LABELS: Record<ErrorState, string> = {
  quota_exhausted: 'Quota exhausted',
  rate_limited: 'Rate limited',
  auth_failed: 'Authentication failed',
}

export function formatErrorState(state: ErrorState): string {
  return ERROR_STATE_LABELS[state] ?? 'Run failed'
}

export const STALLED_THRESHOLD_SECONDS = 180

export function secondsSince(iso: string | null, nowMs: number = Date.now()): number | null {
  if (!iso)
    return null
  const t = Date.parse(iso)
  if (Number.isNaN(t))
    return null
  return Math.max(0, Math.floor((nowMs - t) / 1000))
}

export function formatRelativeActivity(seconds: number | null): string {
  if (seconds == null)
    return '—'
  if (seconds < 60)
    return `${seconds}s ago`
  const m = Math.floor(seconds / 60)
  if (m < 60)
    return `${m}m ago`
  const h = Math.floor(m / 60)
  return `${h}h ${m % 60}m ago`
}

export function formatBurnRate(costUsd: number, uptimeSeconds: number): string {
  if (costUsd === 0 || uptimeSeconds === 0)
    return '—'
  const rate = costUsd / Math.max(1, uptimeSeconds / 60)
  return `$${rate.toFixed(2)}/min`
}

export function isStalled(status: string, secondsSinceActivity: number | null): boolean {
  return status === 'active' && secondsSinceActivity != null && secondsSinceActivity > STALLED_THRESHOLD_SECONDS
}

/**
 * True when a live session has stopped on its own and will not move again until
 * someone types something.
 *
 * A session blocked on a permission prompt or an open question waits for an
 * answer, not for a new instruction. One that reports so is not `working`
 * either (server/internal/merger), so ask `attentionFor`, which names the
 * prompt first. A finished agent is excluded: its process is gone, so
 * there is nothing to continue.
 */
export function isAwaitingInput(agent: { status: string, working?: boolean }): boolean {
  return agent.status !== 'finished' && agent.working === false
}

export function totalTokenCount(usage: TokenUsage): number {
  return usage.inputTokens + usage.outputTokens + usage.cacheReadTokens + usage.cacheCreationTokens
}

export function formatTokens(n: number | undefined | null): string {
  if (n == null || !Number.isFinite(n) || n === 0)
    return '—'
  if (n < 1000)
    return String(n)
  if (n < 1_000_000)
    return `${(n / 1000).toFixed(1)}k`
  return `${(n / 1_000_000).toFixed(2)}M`
}

export const COST_UNKNOWN_TITLE = 'A model without a known price was used, so its cost is missing'

/** `unknown`: the amount leaves out usage of a model without a price. */
export function formatCost(cost: number | undefined | null, unknown = false): string {
  if (unknown)
    return cost ? `≥ ${formatCost(cost)}` : '?'
  if (cost == null || !Number.isFinite(cost) || cost === 0)
    return '—'
  if (cost < 0.01)
    return '<$0.01'
  return `$${cost.toFixed(2)}`
}

export function formatUptime(seconds: number): string {
  if (seconds < 60)
    return `${seconds}s`
  if (seconds < 3600)
    return `${Math.floor(seconds / 60)}m`
  if (seconds < 86400)
    return `${Math.floor(seconds / 3600)}h ${Math.floor((seconds % 3600) / 60)}m`
  return `${Math.floor(seconds / 86400)}d ${Math.floor((seconds % 86400) / 3600)}h`
}

export const formatDuration = formatUptime

export function shortModel(model: string | null): string {
  if (!model)
    return '—'
  const m = MODEL_RE.exec(model)
  if (!m)
    return model.replace('claude-', '')
  return `${m[1][0].toUpperCase()}${m[1].slice(1)} ${m[2]}${m[3] ? `.${m[3]}` : ''}`
}

export function maskToken(token: string): string {
  const head = token.slice(0, 8)
  if (token.length <= 12)
    return head + '•'.repeat(8)
  const tail = token.slice(-4)
  return head + '•'.repeat(token.length - 12) + tail
}

// A scope/context pair as one cell: `project: /tmp/x`, or the bare kind when it
// carries no ref (`global`).
export function formatScope(kind: string, ref: string): string {
  return ref ? `${kind}: ${ref}` : kind
}

// An unparseable timestamp falls back to the raw string. Neither the Date
// constructor nor toLocaleString throws on one — they yield the literal
// "Invalid Date" — so a try/catch around this can never fire and the check has
// to be explicit.
export function formatDateTime(iso: string | null | undefined): string {
  if (!iso)
    return '—'
  if (Number.isNaN(Date.parse(iso)))
    return iso
  return new Date(iso).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

const HOUR_MS = 3600000

// Recent timestamps read as an age ("20m ago"), older ones as a plain date:
// for a session list, how long ago is the question up to about a week out, and
// the calendar date after that. nowMs is injectable so the boundaries are
// testable, matching secondsSince above.
export function formatRelativeThenDate(iso: string | null | undefined, nowMs: number = Date.now()): string {
  if (!iso)
    return '—'
  const t = Date.parse(iso)
  if (Number.isNaN(t))
    return iso
  const diffMs = nowMs - t
  const diffH = diffMs / HOUR_MS
  if (diffH < 1)
    return `${Math.round(diffMs / 60000)}m ago`
  if (diffH < 24)
    return `${Math.round(diffH)}h ago`
  if (diffH < 168)
    return `${Math.round(diffH / 24)}d ago`
  return new Date(t).toLocaleDateString()
}

/** path with the home directory shown as `~`; path itself when home is unknown or not its parent. */
export function homeRelative(path: string, home: string): string {
  if (home && (path === home || path.startsWith(`${home}/`)))
    return `~${path.slice(home.length)}`
  return path
}
