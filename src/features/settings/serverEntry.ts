import type { ApplicationEntry } from '@/features/settings/composables/useApplications'

/** A server definition as the form holds it: one text per field. */
export interface EntryDraft {
  type: string
  command: string
  args: string
  env: string
  url: string
  headers: string
}

export const ENV_NAME_RE = /^[A-Z_][A-Z0-9_]*$/
const WHITESPACE_RE = /\s+/

function lines(map: Record<string, string> | undefined, separator: string) {
  return Object.entries(map ?? {}).map(([k, v]) => `${k}${separator}${v}`).join('\n')
}

export function entryToDraft(entry: ApplicationEntry = {}): EntryDraft {
  return {
    type: entry.type || 'stdio',
    command: entry.command ?? '',
    args: (entry.args ?? []).join(' '),
    env: lines(entry.env, '='),
    url: entry.url ?? '',
    headers: lines(entry.headers, ': '),
  }
}

function parseLines(text: string, separator: string, error: string, validKey?: RegExp): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n').map(l => l.trim()).filter(Boolean)) {
    const at = line.indexOf(separator)
    const key = line.slice(0, at).trim()
    if (at <= 0 || (validKey && !validKey.test(key)))
      throw new Error(error)
    out[key] = line.slice(at + 1).trim()
  }
  return out
}

/** Throws with a message for the user when a line cannot be read. */
export function draftToEntry(draft: EntryDraft): ApplicationEntry {
  if (draft.type !== 'stdio') {
    return {
      type: draft.type,
      url: draft.url.trim(),
      headers: parseLines(draft.headers, ':', 'Headers must be Name: value, one per line'),
    }
  }
  return {
    command: draft.command.trim(),
    args: draft.args.trim().split(WHITESPACE_RE).filter(Boolean),
    env: parseLines(draft.env, '=', 'Environment must be KEY=value, one per line', ENV_NAME_RE),
  }
}
