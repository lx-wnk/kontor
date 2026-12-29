import { expect, test } from '@playwright/test'
import { stubAgents, stubJson } from './helpers'

test('a calendar is connected from the card, and its appointments show there', async ({ page }) => {
  await stubAgents(page)
  await page.goto('/', { waitUntil: 'domcontentloaded' })

  // The real server: nothing connected, no Mac app, and a link into the own network is refused.
  const card = page.getByTestId('zentrale-calendar')
  await card.getByRole('button', { name: 'Connect calendar' }).click()
  const settings = page.getByTestId('calendar-settings')
  await expect(settings.getByRole('switch', { name: 'Calendars of this Mac' })).toBeDisabled()
  await settings.getByLabel('Link').fill('https://127.0.0.1/secret-token.ics')
  await settings.getByRole('button', { name: 'Add calendar' }).click()
  await expect(settings.getByRole('alert')).toHaveText('The calendar could not be read: the address is private, local or reserved.')

  const now = Date.now()
  await stubJson(page, '/api/calendar/agenda', {
    connected: true,
    events: [{ id: '1', title: 'Sprint review', calendar: 'Work', start: new Date(now - 60_000).toISOString(), end: new Date(now + 60_000).toISOString(), allDay: false, joinUrl: 'https://meet.google.com/abc' }],
    problems: ['Team: the server answered HTTP 500.'],
  })
  await page.goto('/', { waitUntil: 'domcontentloaded' })
  await expect(card.getByTestId('zentrale-calendar-event')).toContainText('Sprint review')
  await expect(card.getByRole('link', { name: 'Join Sprint review' })).toHaveAttribute('href', 'https://meet.google.com/abc')
  await expect(card.getByRole('alert')).toContainText('HTTP 500')
})
