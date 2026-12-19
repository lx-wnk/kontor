// FleetView loads lazily from App.vue; this barrel stays free of it so importing a count never pulls the view.
export type { FleetRow } from './fleetRows'
export { useFleetCounts } from './useFleetCounts'
