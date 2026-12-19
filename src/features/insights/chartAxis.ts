const STEPS = [1, 2, 2.5, 5]
const TICKS = 5
const MAX_DAY_LABELS = 14

/** A y axis of five equal steps with a round step size that covers `max`. */
export function axisTicks(max: number): { step: number, top: number, ticks: number[] } {
  let step = 1
  if (max > 0) {
    const mag = 10 ** Math.floor(Math.log10(max / TICKS))
    step = [...STEPS, 10].map(s => s * mag).find(s => s * TICKS >= max) ?? mag * 10
  }
  const top = step * TICKS
  // Ten significant digits only strip float noise; the step's own precision (2.5, 0.125) stays.
  const ticks = Array.from({ length: TICKS + 1 }, (_, i) => Number((top - i * step).toPrecision(10)))
  return { step, top, ticks }
}

/** Day-of-month labels for the x axis; blank where a long range would overlap. */
export function dayLabels(days: string[]): string[] {
  const every = Math.ceil(days.length / MAX_DAY_LABELS)
  return days.map((d, i) => (days.length - 1 - i) % every === 0 ? String(Number(d.slice(8, 10))) : '')
}
