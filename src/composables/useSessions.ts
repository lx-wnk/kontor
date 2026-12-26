import { ref } from 'vue'

export interface SessionInfo {
  sessionId: string
  projectPath: string
  projectName: string
  lastModified: string
  model: string | null
  firstPrompt: string | null
  lastResponse: string | null
  totalInputTokens: number
  totalOutputTokens: number
  costEstimate: number
  costUnknown: boolean
  isRunning: boolean
}

export function useSessions() {
  const sessions = ref<SessionInfo[]>([])
  const loading = ref(false)
  const error = ref<string | null>(null)

  async function fetchSessions() {
    loading.value = true
    error.value = null
    try {
      const res = await fetch('/api/sessions')
      if (res.ok) {
        const data = await res.json()
        sessions.value = Array.isArray(data) ? data : []
      }
      else {
        error.value = `Failed to load sessions (${res.status})`
      }
    }
    catch {
      error.value = 'Network error loading sessions.'
    }
    finally {
      loading.value = false
    }
  }

  return {
    sessions,
    loading,
    error,
    refetch: fetchSessions,
  }
}
