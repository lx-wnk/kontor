import type { TokenUsage } from '../types'
import { describe, expect, it } from 'vitest'
import { formatBurnRate, formatCost, formatDateTime, formatRelativeActivity, formatRelativeThenDate, formatScope, formatTokens, formatUptime, isAwaitingInput, isStalled, maskToken, secondsSince, shortModel, STALLED_THRESHOLD_SECONDS, totalTokenCount } from './format'

describe('totalTokenCount', () => {
  it('sums all four token fields', () => {
    const usage: TokenUsage = {
      inputTokens: 100,
      outputTokens: 200,
      cacheReadTokens: 50,
      cacheCreationTokens: 25,
    }
    expect(totalTokenCount(usage)).toBe(375)
  })

  it('returns 0 when all fields are zero', () => {
    const usage: TokenUsage = {
      inputTokens: 0,
      outputTokens: 0,
      cacheReadTokens: 0,
      cacheCreationTokens: 0,
    }
    expect(totalTokenCount(usage)).toBe(0)
  })

  it('handles mixed zeros and positive values', () => {
    const usage: TokenUsage = {
      inputTokens: 1000,
      outputTokens: 0,
      cacheReadTokens: 0,
      cacheCreationTokens: 500,
    }
    expect(totalTokenCount(usage)).toBe(1500)
  })

  it('handles large token counts without overflow', () => {
    const usage: TokenUsage = {
      inputTokens: 1_000_000,
      outputTokens: 2_000_000,
      cacheReadTokens: 500_000,
      cacheCreationTokens: 250_000,
    }
    expect(totalTokenCount(usage)).toBe(3_750_000)
  })
})

describe('formatTokens', () => {
  it('returns em-dash for 0', () => {
    expect(formatTokens(0)).toBe('—')
  })

  it('returns the number as a string for values below 1000', () => {
    expect(formatTokens(1)).toBe('1')
    expect(formatTokens(999)).toBe('999')
    expect(formatTokens(500)).toBe('500')
  })

  it('formats thousands with one decimal and k suffix', () => {
    expect(formatTokens(1000)).toBe('1.0k')
    expect(formatTokens(1500)).toBe('1.5k')
    expect(formatTokens(999_999)).toBe('1000.0k')
  })

  it('formats millions with two decimals and M suffix', () => {
    expect(formatTokens(1_000_000)).toBe('1.00M')
    expect(formatTokens(2_500_000)).toBe('2.50M')
    expect(formatTokens(10_750_000)).toBe('10.75M')
  })

  it('boundary: 999 stays as string, 1000 gets k suffix', () => {
    expect(formatTokens(999)).toBe('999')
    expect(formatTokens(1000)).toBe('1.0k')
  })

  it('degrades to the em-dash sentinel for missing or non-finite input', () => {
    expect(formatTokens(undefined)).toBe('—')
    expect(formatTokens(null)).toBe('—')
    expect(formatTokens(Number.NaN)).toBe('—')
  })
})

describe('formatCost', () => {
  it('says when a part of the cost is unknown', () => {
    expect(formatCost(1.5, true)).toBe('≥ $1.50')
    expect(formatCost(0, true)).toBe('?')
  })

  it('returns em-dash for 0', () => {
    expect(formatCost(0)).toBe('—')
  })

  it('returns <$0.01 for very small positive costs', () => {
    expect(formatCost(0.001)).toBe('<$0.01')
    expect(formatCost(0.009)).toBe('<$0.01')
    // boundary: exactly 0.01 should NOT trigger the small-cost branch
    expect(formatCost(0.01)).toBe('$0.01')
  })

  it('formats normal costs with dollar sign and two decimals', () => {
    expect(formatCost(1)).toBe('$1.00')
    expect(formatCost(0.5)).toBe('$0.50')
    expect(formatCost(12.345)).toBe('$12.35')
  })

  it('formats large costs correctly', () => {
    expect(formatCost(100)).toBe('$100.00')
  })

  it('degrades to the em-dash sentinel for missing or non-finite input', () => {
    expect(formatCost(undefined)).toBe('—')
    expect(formatCost(null)).toBe('—')
    expect(formatCost(Number.NaN)).toBe('—')
  })

  it('formats a small fractional cost below the cent threshold', () => {
    expect(formatCost(0.005)).toBe('<$0.01')
  })

  it('formats typical costs', () => {
    expect(formatCost(1.5)).toBe('$1.50')
    expect(formatCost(1234)).toBe('$1234.00')
  })
})

describe('formatUptime', () => {
  it('shows seconds only when under 60s', () => {
    expect(formatUptime(0)).toBe('0s')
    expect(formatUptime(1)).toBe('1s')
    expect(formatUptime(59)).toBe('59s')
  })

  it('shows minutes only when under 1 hour', () => {
    expect(formatUptime(60)).toBe('1m')
    expect(formatUptime(90)).toBe('1m')
    expect(formatUptime(3599)).toBe('59m')
  })

  it('shows hours and minutes when under 24 hours', () => {
    expect(formatUptime(3600)).toBe('1h 0m')
    expect(formatUptime(3660)).toBe('1h 1m')
    expect(formatUptime(7384)).toBe('2h 3m')
    expect(formatUptime(86399)).toBe('23h 59m')
  })

  it('shows days and hours for 24 hours and above', () => {
    expect(formatUptime(86400)).toBe('1d 0h')
    expect(formatUptime(90000)).toBe('1d 1h')
    expect(formatUptime(172800)).toBe('2d 0h')
    expect(formatUptime(176400)).toBe('2d 1h')
  })

  it('boundary: 3600s shows hours, 3599s shows minutes', () => {
    expect(formatUptime(3599)).toBe('59m')
    expect(formatUptime(3600)).toBe('1h 0m')
  })
})

describe('shortModel', () => {
  it('returns em-dash for null', () => {
    expect(shortModel(null)).toBe('—')
  })

  it('returns em-dash for empty string', () => {
    expect(shortModel('')).toBe('—')
  })

  it('strips the claude- prefix and converts the trailing digit segment to a space-prefixed version', () => {
    // /-\d+$/ also matches the trailing single-segment digit e.g. "claude-opus-4" -> "opus 4"
    expect(shortModel('claude-opus-4')).toBe('opus 4')
    expect(shortModel('claude-haiku-3')).toBe('haiku 3')
  })

  it('replaces trailing date with a space-prefixed version', () => {
    // "-20250514" becomes " 20250514"
    expect(shortModel('claude-sonnet-4-20250514')).toBe('sonnet-4 20250514')
  })

  it('replaces any trailing digit segment (not just long dates)', () => {
    // "claude-sonnet-4-6": trailing "-6" becomes " 6", so result is "sonnet-4 6"
    expect(shortModel('claude-sonnet-4-6')).toBe('sonnet-4 6')
  })

  it('handles model names that do not start with claude-', () => {
    expect(shortModel('gpt-4o')).toBe('gpt-4o')
  })

  it('does not strip mid-string digits — only a single trailing number segment', () => {
    // "claude-opus-4-6" — the trailing "-6" is a version digit so it becomes " 6"
    expect(shortModel('claude-opus-4-6')).toBe('opus-4 6')
  })
})

describe('maskToken', () => {
  it('masks middle of token keeping first 8 and last 4 chars', () => {
    const token = 'mcp_abcdefghij1234'
    // length=18: first 8 = 'mcp_abcd', last 4 = '1234', middle = 18-12 = 6 bullets
    expect(maskToken(token)).toBe('mcp_abcd••••••1234')
  })

  it('hides short tokens completely — no tail revealed when token ≤ 12 chars', () => {
    const token = 'mcp_1234'
    // length=8: ≤12 chars → head only + 8 bullets, no tail
    expect(maskToken(token)).toBe('mcp_1234••••••••')
  })

  it('handles a realistic 40-char MCP token', () => {
    const token = `mcp_${'a'.repeat(36)}`
    // length=40: first 8 = 'mcp_aaaa', last 4 = 'aaaa', middle = 28 bullets
    expect(maskToken(token)).toBe(`mcp_aaaa${'•'.repeat(28)}aaaa`)
  })

  it('never reveals more than first 8 + last 4 chars', () => {
    const token = `mcp_${'x'.repeat(100)}`
    const masked = maskToken(token)
    expect(masked.startsWith('mcp_')).toBe(true)
    expect(masked.endsWith('xxxx')).toBe(true)
    expect(masked).toContain('•')
    const visible = masked.replace(/•/g, '')
    expect(visible).toBe(token.slice(0, 8) + token.slice(-4))
  })
})

describe('secondsSince', () => {
  it('returns null for null input', () => {
    expect(secondsSince(null)).toBeNull()
  })

  it('returns null for unparseable input', () => {
    expect(secondsSince('not-a-date')).toBeNull()
  })

  it('returns correct seconds for a valid ISO timestamp', () => {
    const nowMs = 1_700_000_000_000
    const iso = new Date(nowMs - 45_000).toISOString()
    expect(secondsSince(iso, nowMs)).toBe(45)
  })

  it('returns 0 when timestamp is now', () => {
    const nowMs = 1_700_000_000_000
    const iso = new Date(nowMs).toISOString()
    expect(secondsSince(iso, nowMs)).toBe(0)
  })

  it('clamps to 0 for future timestamps', () => {
    const nowMs = 1_700_000_000_000
    const iso = new Date(nowMs + 10_000).toISOString()
    expect(secondsSince(iso, nowMs)).toBe(0)
  })
})

describe('formatRelativeActivity', () => {
  it('returns em-dash for null', () => {
    expect(formatRelativeActivity(null)).toBe('—')
  })

  it('formats seconds under 60 as Ns ago', () => {
    expect(formatRelativeActivity(0)).toBe('0s ago')
    expect(formatRelativeActivity(12)).toBe('12s ago')
    expect(formatRelativeActivity(59)).toBe('59s ago')
  })

  it('formats minutes under 60 as Nm ago', () => {
    expect(formatRelativeActivity(60)).toBe('1m ago')
    expect(formatRelativeActivity(90)).toBe('1m ago')
    expect(formatRelativeActivity(3599)).toBe('59m ago')
  })

  it('formats hours and minutes as Nh Mm ago', () => {
    expect(formatRelativeActivity(3600)).toBe('1h 0m ago')
    expect(formatRelativeActivity(3660)).toBe('1h 1m ago')
    expect(formatRelativeActivity(7384)).toBe('2h 3m ago')
  })

  it('boundary: 59s shows seconds, 60s shows minutes', () => {
    expect(formatRelativeActivity(59)).toBe('59s ago')
    expect(formatRelativeActivity(60)).toBe('1m ago')
  })
})

describe('formatBurnRate', () => {
  it('returns em-dash when cost is 0', () => {
    expect(formatBurnRate(0, 120)).toBe('—')
  })

  it('returns em-dash when uptime is 0', () => {
    expect(formatBurnRate(0.5, 0)).toBe('—')
  })

  it('calculates rate as cost / (uptime / 60)', () => {
    // $0.12 over 60s = $0.12/min
    expect(formatBurnRate(0.12, 60)).toBe('$0.12/min')
  })

  it('uses Math.max(1, uptime/60) so uptime < 60s is treated as 1 minute', () => {
    // $0.05 over 30s → denominator = max(1, 0.5) = 1 → $0.05/min
    expect(formatBurnRate(0.05, 30)).toBe('$0.05/min')
  })

  it('formats to two decimal places', () => {
    // $1 over 120s = $1 / 2 = $0.50/min
    expect(formatBurnRate(1, 120)).toBe('$0.50/min')
  })
})

describe('isStalled', () => {
  it('returns false when status is not active', () => {
    expect(isStalled('waiting', 300)).toBe(false)
    expect(isStalled('idle', 300)).toBe(false)
    expect(isStalled('error', 300)).toBe(false)
  })

  it('returns false when secondsSinceActivity is null', () => {
    expect(isStalled('active', null)).toBe(false)
  })

  it('returns false when seconds are at or below threshold', () => {
    expect(isStalled('active', STALLED_THRESHOLD_SECONDS)).toBe(false)
    expect(isStalled('active', STALLED_THRESHOLD_SECONDS - 1)).toBe(false)
  })

  it('returns true when active and seconds exceed threshold', () => {
    expect(isStalled('active', STALLED_THRESHOLD_SECONDS + 1)).toBe(true)
    expect(isStalled('active', 500)).toBe(true)
  })

  it('sTALLED_THRESHOLD_SECONDS is 180', () => {
    expect(STALLED_THRESHOLD_SECONDS).toBe(180)
  })
})

describe('isAwaitingInput', () => {
  // The marker answers "will anything happen here without me?" — so it must not
  // fire while a tool runs, and must not claim a dead process can be continued.
  it('marks a live session that has stopped on its own', () => {
    expect(isAwaitingInput({ status: 'idle', working: false })).toBe(true)
    expect(isAwaitingInput({ status: 'active', working: false })).toBe(true)
  })

  it('stays silent while the agent is working', () => {
    expect(isAwaitingInput({ status: 'active', working: true })).toBe(false)
  })

  it('stays silent for a finished agent — its process is gone', () => {
    expect(isAwaitingInput({ status: 'finished', working: false })).toBe(false)
  })

  it('stays silent when the flag is missing rather than guessing', () => {
    expect(isAwaitingInput({ status: 'active' })).toBe(false)
  })
})

describe('formatScope', () => {
  it('keeps the ref, so two rows with the same slug in different projects stay distinguishable', () => {
    expect(formatScope('project', '/tmp/a')).toBe('project: /tmp/a')
    expect(formatScope('project', '/tmp/b')).toBe('project: /tmp/b')
  })

  it('drops the separator when the kind carries no ref', () => {
    expect(formatScope('global', '')).toBe('global')
  })
})

describe('formatDateTime', () => {
  it('renders an em dash for a missing timestamp rather than "Invalid Date"', () => {
    expect(formatDateTime(null)).toBe('\u2014')
  })

  it('renders date and time for a real timestamp', () => {
    const out = formatDateTime('2026-01-02T03:04:00Z')
    expect(out).not.toBe('\u2014')
    expect(out).toMatch(/2026/)
    expect(out).toMatch(/:/)
  })

  it('renders an em dash for undefined, not just null', () => {
    expect(formatDateTime(undefined)).toBe('\u2014')
  })

  // toLocaleString answers "Invalid Date" instead of throwing, so without an
  // explicit check this is what a malformed timestamp would render.
  it('falls back to the raw string for an unparseable timestamp', () => {
    expect(formatDateTime('not-a-date')).toBe('not-a-date')
  })
})

describe('formatRelativeThenDate', () => {
  const now = Date.parse('2026-01-10T12:00:00Z')

  it('renders an em dash for a missing timestamp', () => {
    expect(formatRelativeThenDate(null, now)).toBe('\u2014')
    expect(formatRelativeThenDate(undefined, now)).toBe('\u2014')
  })

  it('renders minutes under an hour', () => {
    expect(formatRelativeThenDate('2026-01-10T11:40:00Z', now)).toBe('20m ago')
  })

  it('renders hours between one hour and a day', () => {
    expect(formatRelativeThenDate('2026-01-10T07:00:00Z', now)).toBe('5h ago')
  })

  it('renders days between a day and a week', () => {
    expect(formatRelativeThenDate('2026-01-07T12:00:00Z', now)).toBe('3d ago')
  })

  it('falls back to a calendar date beyond a week', () => {
    const out = formatRelativeThenDate('2025-11-01T12:00:00Z', now)
    expect(out).not.toMatch(/ago/)
    expect(out).toMatch(/2025/)
  })

  it('switches from hours to days exactly at 24 hours, not before', () => {
    expect(formatRelativeThenDate('2026-01-09T12:00:01Z', now)).toBe('24h ago')
    expect(formatRelativeThenDate('2026-01-09T11:59:59Z', now)).toBe('1d ago')
  })

  it('falls back to the raw string for an unparseable timestamp', () => {
    expect(formatRelativeThenDate('not-a-date', now)).toBe('not-a-date')
  })
})
