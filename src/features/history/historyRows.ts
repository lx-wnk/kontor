import type { SessionInfo } from '@/composables/useSessions'

export interface SessionOutcome {
  tone: 'working' | 'error' | 'idle'
  label: string
}

// /api/sessions lists the transcripts under ~/.claude/projects, so every row ran on this machine
// and carries no failure marker; shortcut: derive both from richer data once the server records them.
export function sessionWhere(_s: SessionInfo): string {
  return 'This Mac'
}

export function sessionOutcome(_s: SessionInfo): SessionOutcome {
  return { tone: 'working', label: 'Finished' }
}

/** Past sessions matching `query` on title, project, path, where or outcome; running ones are left out. */
export function filterSessions(sessions: SessionInfo[], query: string): SessionInfo[] {
  const q = query.trim().toLowerCase()
  const past = sessions.filter(s => !s.isRunning)
  if (!q)
    return past
  return past.filter(s =>
    [s.firstPrompt ?? '', s.projectName, s.projectPath, sessionWhere(s), sessionOutcome(s).label]
      .some(field => field.toLowerCase().includes(q)),
  )
}
