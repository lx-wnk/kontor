import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

// What an own tile may read, always the answer of one GET route. Mirrors Sources
// in server/internal/owntiles/owntiles.go; guide.md there tells the session the shapes.
export const TILE_SOURCES: Readonly<Record<string, { label: string, url: () => string }>> = {
  agents: { label: 'Your running sessions', url: () => '/api/agents' },
  calendar: { label: 'Your appointments of today and tomorrow', url: () => `/api/calendar/agenda?tz=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone)}` },
  costs: { label: 'Your costs of the last 30 days', url: () => '/api/cost/summary' },
  github: { label: 'Your pull requests and issues on GitHub', url: () => '/api/github/summary' },
  limits: { label: 'The limits of your Claude accounts', url: () => '/api/plan-usage' },
  projects: { label: 'Your projects', url: () => '/api/projects' },
  schedules: { label: 'Your schedules', url: () => '/api/schedules' },
  tasks: { label: 'Your tasks', url: () => '/api/tasks' },
}

export const REFRESH_MS = 30_000

// Tiles share an answer: several of them must not multiply the requests.
const answers = new Map<string, { at: number, value: Promise<unknown> }>()

async function request(name: string): Promise<unknown> {
  const res = await fetchWithRateLimitRetry(TILE_SOURCES[name].url())
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return res.json()
}

function read(name: string): Promise<unknown> {
  const known = answers.get(name)
  if (known && Date.now() - known.at < REFRESH_MS / 2)
    return known.value
  const value = request(name)
  answers.set(name, { at: Date.now(), value })
  return value
}

/** The answers by name; a source that failed is missing and named in `errors`. */
export async function readSources(names: readonly string[]): Promise<Record<string, unknown>> {
  const errors: Record<string, string> = {}
  const data: Record<string, unknown> = { errors }
  await Promise.all(names.filter(n => Object.hasOwn(TILE_SOURCES, n)).map(async (name) => {
    try {
      data[name] = await read(name)
    }
    catch (e) {
      errors[name] = errorMessage(e, 'could not be read')
    }
  }))
  return data
}
