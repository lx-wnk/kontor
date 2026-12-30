export interface LaterChoice { label: string, at: Date }

const MORNING_HOUR = 9

function morning(from: Date, days: number): Date {
  return new Date(from.getFullYear(), from.getMonth(), from.getDate() + days, MORNING_HOUR)
}

/** When an item can come back. A mail expires after three days, so it gets no "next week". */
export function laterChoices(now: Date, isMail: boolean): LaterChoice[] {
  const choices = [
    { label: 'In 1 hour', at: new Date(now.getTime() + 3_600_000) },
    { label: 'Tomorrow, 9:00', at: morning(now, 1) },
  ]
  const toMonday = (8 - now.getDay()) % 7 || 7
  if (!isMail && toMonday > 1)
    choices.push({ label: 'Monday, 9:00', at: morning(now, toMonday) })
  return choices
}
