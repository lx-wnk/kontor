import { beforeEach, describe, expect, it, vi } from 'vitest'

// Provide a minimal localStorage stub (jsdom not active at this test path level).
const store: Record<string, string> = {}
globalThis.localStorage = {
  getItem: (k: string) => store[k] ?? null,
  setItem: (k: string, v: string) => { store[k] = v },
  removeItem: (k: string) => { delete store[k] },
  clear: () => { Object.keys(store).forEach(k => delete store[k]) },
  length: 0,
  key: () => null,
}

async function freshModule() {
  vi.resetModules()
  return import('./useViewState')
}

describe('useViewState', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('defaults to zentrale/cards with no stored state', async () => {
    const { useViewState } = await freshModule()
    const { activeView, dashboardLayout } = useViewState()
    expect(activeView.value).toBe('zentrale')
    expect(dashboardLayout.value).toBe('cards')
  })

  it('migrates legacy agent-view-mode="pipeline" to activeView=pipeline', async () => {
    localStorage.setItem('agent-view-mode', 'pipeline')
    const { useViewState } = await freshModule()
    expect(useViewState().activeView.value).toBe('pipeline')
  })

  it('migrates legacy "cost-analytics" to insights + cost tab', async () => {
    localStorage.setItem('agent-view-mode', 'cost-analytics')
    expect((await freshModule()).useViewState().activeView.value).toBe('insights')
    expect(localStorage.getItem('insights-tab')).toBe('cost')
  })

  it('migrates legacy "workflows" to insights + workflows tab', async () => {
    localStorage.setItem('agent-view-mode', 'workflows')
    expect((await freshModule()).useViewState().activeView.value).toBe('insights')
    expect(localStorage.getItem('insights-tab')).toBe('workflows')
  })

  it.each([['cost', 'cost'], ['eval', 'quality'], ['workflows', 'workflows']])('migrates stored %s view to insights + %s tab', async (stored, tab) => {
    localStorage.setItem('agent-active-view', stored)
    expect((await freshModule()).useViewState().activeView.value).toBe('insights')
    expect(localStorage.getItem('insights-tab')).toBe(tab)
    expect(localStorage.getItem('agent-active-view')).toBe('insights')
  })

  it('migrates stored cost view when setItem throws', async () => {
    localStorage.setItem('agent-active-view', 'cost')
    const real = globalThis.localStorage
    globalThis.localStorage = { ...real, setItem: () => {
      throw new Error('denied')
    } } as Storage
    try {
      expect((await freshModule()).useViewState().activeView.value).toBe('insights')
      expect((await import('@/features/insights/insightsTab')).readInsightsTab()).toBe('cost')
    }
    finally {
      globalThis.localStorage = real
    }
  })

  it('migrates legacy "list" to fleet view + list layout', async () => {
    localStorage.setItem('agent-view-mode', 'list')
    const { useViewState } = await freshModule()
    const vs = useViewState()
    expect(vs.activeView.value).toBe('fleet')
    expect(vs.dashboardLayout.value).toBe('list')
  })

  it.each(['cards', 'config-explorer'])('migrates legacy "%s" to the fleet view', async (legacy) => {
    localStorage.setItem('agent-view-mode', legacy)
    expect((await freshModule()).useViewState().activeView.value).toBe('fleet')
  })

  // Fleet replaced both; the stale value is overwritten so the fold runs once.
  it.each(['dashboard', 'cloud'])('reads a stored %s view as fleet', async (old) => {
    localStorage.setItem('agent-active-view', old)
    expect((await freshModule()).useViewState().activeView.value).toBe('fleet')
    expect(localStorage.getItem('agent-active-view')).toBe('fleet')
  })

  it.each(['zentrale', 'fleet', 'knowhow', 'github', 'pipeline', 'schedules', 'insights', 'history'])('keeps a stored %s view', async (view) => {
    localStorage.setItem('agent-active-view', view)
    expect((await freshModule()).useViewState().activeView.value).toBe(view)
  })

  it('persists activeView changes to localStorage', async () => {
    const { useViewState } = await freshModule()
    useViewState().activeView.value = 'insights'
    expect(localStorage.getItem('agent-active-view')).toBe('insights')
  })

  it('persists dashboardLayout changes', async () => {
    const { useViewState } = await freshModule()
    useViewState().dashboardLayout.value = 'list'
    expect(localStorage.getItem('agent-dashboard-layout')).toBe('list')
  })

  it('keeps a stored page view and recognises core views', async () => {
    localStorage.setItem('agent-active-view', 'page:p-abc')
    const { useViewState, isCoreView, pageIdOf, resolveView } = await freshModule()
    expect(useViewState().activeView.value).toBe('page:p-abc')
    expect(isCoreView('zentrale')).toBe(true)
    expect(isCoreView('history')).toBe(true)
    expect(isCoreView('dashboard')).toBe(false)
    expect(isCoreView('cloud')).toBe(false)
    expect(isCoreView('page:p-abc')).toBe(false)
    expect(pageIdOf('page:p-abc')).toBe('p-abc')
    expect(pageIdOf('zentrale')).toBeNull()
    // A page that no longer exists falls back instead of blanking the screen.
    expect(resolveView('page:p-gone', ['zentrale'])).toBe('zentrale')
    expect(resolveView('page:p-abc', ['zentrale', 'p-abc'])).toBe('page:p-abc')
  })

  // The customisable grid stored under the zentrale page id is the Ops board;
  // the core zentrale view is the fixed landing page, a different screen.
  it('keeps page:zentrale as the Ops board page view', async () => {
    const { pageView, resolveView, pageIdOf } = await freshModule()
    expect(pageView('zentrale')).toBe('page:zentrale')
    expect(pageIdOf('page:zentrale')).toBe('zentrale')
    expect(resolveView('page:zentrale', ['zentrale', 'morning'])).toBe('page:zentrale')
    expect(resolveView('zentrale', ['zentrale'])).toBe('zentrale')
  })

  it('keeps a stored Ops board view', async () => {
    localStorage.setItem('agent-active-view', 'page:zentrale')
    expect((await freshModule()).useViewState().activeView.value).toBe('page:zentrale')
  })

  it('falls back when a stored page id does not match the id pattern', async () => {
    const { resolveView } = await freshModule()
    expect(resolveView('page:Not Valid!', ['Not Valid!'])).toBe('zentrale')
  })

  it('ignores an unknown stored activeView and falls back to zentrale', async () => {
    localStorage.setItem('agent-active-view', 'kanban')
    const { useViewState } = await freshModule()
    expect(useViewState().activeView.value).toBe('zentrale')
  })

  // The two views folded into the Zentrale. Someone whose last view was one of
  // them falls back to the Zentrale, and the stale value is overwritten.
  it.each(['mission', 'cockpit'])('reads a stored %s view as zentrale', async (old) => {
    localStorage.setItem('agent-active-view', old)
    const { useViewState } = await freshModule()
    expect(useViewState().activeView.value).toBe('zentrale')
    expect(localStorage.getItem('agent-active-view')).toBe('zentrale')
  })
})

describe('useViewState grouping under a spawner filter', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('parks a grouping the filter removes and restores it when the filter clears', async () => {
    localStorage.setItem('agent-dashboard-group', 'spawner')
    const { dashboardGroup, dashboardSpawner } = (await freshModule()).useViewState()

    dashboardSpawner.value = 'spwn_a'
    expect(dashboardGroup.value).toBe('none')

    dashboardSpawner.value = 'all'
    expect(dashboardGroup.value).toBe('spawner')
  })

  it('keeps an explicit "No grouping" chosen while filtered', async () => {
    localStorage.setItem('agent-dashboard-group', 'spawner')
    const { dashboardGroup, dashboardSpawner, setDashboardGroup } = (await freshModule()).useViewState()

    dashboardSpawner.value = 'spwn_a'
    setDashboardGroup('none')
    dashboardSpawner.value = 'all'

    expect(dashboardGroup.value).toBe('none')
  })

  it('leaves a grouping the filter does not remove alone', async () => {
    localStorage.setItem('agent-dashboard-group', 'project')
    const { dashboardGroup, dashboardSpawner } = (await freshModule()).useViewState()

    dashboardSpawner.value = 'spwn_a'
    expect(dashboardGroup.value).toBe('project')
  })
})
