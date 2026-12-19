import { onMounted, ref } from 'vue'
import { errorMessage } from '../utils/errorMessage'

export interface ToolPattern {
  tools: string
  frequency: number
}

export function usePatterns() {
  const patterns = ref<ToolPattern[]>([])
  const isLoading = ref(false)
  const error = ref<string | null>(null)

  async function load() {
    isLoading.value = true
    error.value = null
    try {
      const res = await fetch('/api/analytics/patterns')
      if (!res.ok)
        throw new Error(`HTTP ${res.status}`)
      const data = await res.json() as { patterns: ToolPattern[] }
      patterns.value = data.patterns ?? []
    }
    catch (e) {
      error.value = errorMessage(e, 'Failed to load patterns')
      patterns.value = []
    }
    finally {
      isLoading.value = false
    }
  }

  // The server recomputes patterns on its own schedule; this asks for it now.
  async function refresh() {
    isLoading.value = true
    error.value = null
    try {
      const res = await fetch('/api/analytics/patterns/refresh', { method: 'POST' })
      if (!res.ok)
        throw new Error(`HTTP ${res.status}`)
    }
    catch (e) {
      error.value = errorMessage(e, 'Failed to refresh patterns')
      isLoading.value = false
      return
    }
    await load()
  }

  onMounted(() => {
    void load()
  })

  return { patterns, isLoading, error, reload: load, refresh }
}
