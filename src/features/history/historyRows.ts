import type { SessionInfo } from '@/composables/useSessions'

export interface SessionOutcome {
  tone: 'working' | 'error' | 'idle'
  label: string
}

// /api/sessions is built from the local transcripts under ~/.claude/projects, so every row ran on this machine.
export function sessionWhere(_s: SessionInfo): string {
  return 'This Mac'
}

// The server records no outcome yet; shortcut: show it as unknown until it does.
export function sessionOutcome(_s: SessionInfo): SessionOutcome {
  return { tone: 'idle', label: 'Unknown' }
}

/** Past sessions matching `query` on title, project or path; running ones are left out. */
export function filterSessions(sessions: SessionInfo[], query: string): SessionInfo[] {
  const q = query.trim().toLowerCase()
  const past = sessions.filter(s => !s.isRunning)
  if (!q)
    return past
  return past.filter(s =>
    [s.firstPrompt ?? '', s.projectName, s.projectPath]
      .some(field => field.toLowerCase().includes(q)),
  )
}
