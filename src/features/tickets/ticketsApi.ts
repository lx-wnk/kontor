/** Hand-kept parity with Go `ticketView` in server/internal/api/tracker/tickets.go. */
export interface JiraTicket {
  key: string
  title: string
  url: string
  type: string
  status: string
  /** Jira's own grouping: new, indeterminate or done. */
  statusCategory: string
  priority: string
  assignee: string
  updated: string
  connectionId: string
  connectionName: string
  /** Projects a task for it can be in; empty means any. */
  allowedProjects: string[]
}

/** Hand-kept parity with Go `ticketsResponse`. */
export interface JiraTicketList {
  configured: boolean
  tickets: JiraTicket[]
  /** There are further tickets than these. */
  more: boolean
  failures: { connectionName: string, message: string }[]
}

export async function fetchTickets(everyone: boolean, text: string): Promise<JiraTicketList> {
  const res = await fetch(`/api/tracker/jira-tickets?${new URLSearchParams({ everyone: String(everyone), q: text })}`)
  if (!res.ok) {
    const b = await res.json().catch(() => null)
    throw new Error(b?.error ?? `HTTP ${res.status}`)
  }
  return res.json()
}
