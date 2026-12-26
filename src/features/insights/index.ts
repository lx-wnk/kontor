export { estimateMark } from './estimateMark'
// InsightsView loads lazily from App.vue; this barrel stays free of it so importing the API never pulls the view.
export type { InsightsFilters, InsightsProject, InsightsSessionRow, InsightsSessionsPage, InsightsSummary, Preset } from './insightsApi'
export { fetchProjects, fetchSessions, fetchSummary, presetRange } from './insightsApi'
