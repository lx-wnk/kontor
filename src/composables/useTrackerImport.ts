export interface TrackerIssue {
  tracker: string
  key: string
  title: string
  body: string
  url: string
  labels: string[]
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

export function useTrackerImport() {
  async function fetchIssue(ref: string, projectId?: string, connectionId?: string): Promise<TrackerIssue> {
    const res = await fetch('/api/tracker/fetch', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'Origin': globalThis.location.origin,
      },
      body: JSON.stringify({ ref, projectId, connectionId }),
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
    return res.json()
  }

  return { fetchIssue }
}
