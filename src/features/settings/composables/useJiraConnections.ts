/** Hand-kept parity with Go `jiraView` in server/internal/api/tracker/jira_connections.go. */
export interface JiraConnection {
  id: string
  name: string
  baseUrl: string
  email: string
  allowedProjects: string[]
  /** The statuses a ticket gets when Kontor starts and after the merge; empty: the only one that fits. */
  startStatus: string
  doneStatus: string
}

/** An empty token keeps the stored one. */
export type JiraConnectionInput = Omit<JiraConnection, 'id'> & { token: string }

const PATH = '/api/tracker/jira-connections'

async function request(method: string, path: string, body?: unknown): Promise<Response> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  })
  if (!res.ok) {
    const b = await res.json().catch(() => null)
    throw new Error(b?.error ?? `HTTP ${res.status}`)
  }
  return res
}

export async function fetchJiraConnections(): Promise<JiraConnection[]> {
  return (await request('GET', PATH)).json()
}

/** Creates a connection, or replaces the one with this id. */
export async function saveJiraConnection(input: JiraConnectionInput, id?: string): Promise<void> {
  await request(id ? 'PUT' : 'POST', id ? `${PATH}/${id}` : PATH, input)
}

export async function deleteJiraConnection(id: string): Promise<void> {
  await request('DELETE', `${PATH}/${id}`)
}
