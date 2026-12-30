export interface TrackerIssue {
  tracker: string
  key: string
  title: string
  body: string
  url: string
  labels: string[]
  /** The Jira connection it was read with; not set for GitHub. */
  connectionId?: string
}

export interface JiraChoice {
  id: string
  name: string
  baseUrl: string
}

/** Several Jira connections fit: ask the user, then fetch again with the chosen id. */
export class JiraChoiceError extends Error {
  constructor(message: string, readonly choices: JiraChoice[]) {
    super(message)
  }
}

async function send(method: string, path: string, body: unknown): Promise<Response> {
  const res = await fetch(path, {
    method,
    headers: {
      'Content-Type': 'application/json',
      'Origin': globalThis.location.origin,
    },
    body: JSON.stringify(body),
  })
  if (!res.ok) {
    let detail = `HTTP ${res.status}`
    let choices: JiraChoice[] | undefined
    try {
      const b = await res.json()
      if (b?.error)
        detail = b.error
      choices = b?.connections
    }
    catch { /* no body */ }
    throw choices ? new JiraChoiceError(detail, choices) : new Error(detail)
  }
  return res
}

/** Links a task to the ticket ref names; an empty ref removes the link. */
export async function linkTicket(taskId: string, ref: string, connectionId?: string): Promise<void> {
  await send('PUT', `/api/tasks/${taskId}/ticket`, { ref, connectionId })
}

export function useTrackerImport() {
  async function fetchIssue(ref: string, projectId?: string, connectionId?: string): Promise<TrackerIssue> {
    return (await send('POST', '/api/tracker/fetch', { ref, projectId, connectionId })).json()
  }

  return { fetchIssue }
}
