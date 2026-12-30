import { expect, test } from '@playwright/test'
import { landOnOpsBoard, sessionTools } from './helpers'
import { APP_BASE_URL } from './servers'

const headers = { Origin: APP_BASE_URL }

// The server is shared with every other spec.
test.afterEach(async ({ request }) => {
  for (const key of ['appearance.palette', 'workspace.layout'])
    await request.patch(`/api/settings/${key}`, { headers, data: { value: '' } })
})

test('what the Kontor session changes shows at once and can be undone', async ({ page, request }) => {
  await landOnOpsBoard(page)
  await page.addInitScript(() => localStorage.setItem('agent-theme', 'light'))
  // A change made before the stream is open shows too, but is not announced.
  const live = () => page.waitForResponse(r => r.url().includes('/api/stream') && r.ok())
  let open = live()
  await page.goto('/', { waitUntil: 'domcontentloaded' })
  const html = page.locator('html')
  await expect(html).toHaveAttribute('data-theme', 'light')
  await expect(page.getByTestId('workspace-page-zentrale')).toBeVisible()
  await open
  const call = await sessionTools(request)
  const undo = page.getByTestId('toast-action')

  await call('change_setting', { key: 'appearance.palette', value: 'plum' })
  await expect(html).toHaveAttribute('data-theme', 'plum-light')
  await expect(page.getByText('The Kontor session changed Palette: each browser\'s own → Plum')).toBeVisible()
  open = live()
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(html).toHaveAttribute('data-theme', 'plum-light')

  await open
  const { layout } = await call('get_customization', {})
  layout.pages.push({ id: 'costs', title: 'Costs', tiles: [{ widget: 'cost-today', col: 1, row: 1, colSpan: 6, rowSpan: 3 }] })
  await call('change_setting', { key: 'workspace.layout', value: layout })
  const nav = page.getByRole('navigation').getByText('Costs', { exact: true })
  await expect(nav).toHaveCount(1) // the sidebar may be folded to its icons
  if (process.env.SHOTS)
    await page.screenshot({ path: `${process.env.SHOTS}/hinweis-rueckgaengig.png` })
  await undo.click()
  await expect(nav).toHaveCount(0)

  // The older change is undone from Settings.
  await page.getByTestId('footer-settings').click()
  await page.getByTestId('settings-nav-session-changes').click()
  const palette = page.getByTestId('setting-change').filter({ hasText: 'Palette' })
  if (process.env.SHOTS)
    await page.screenshot({ path: `${process.env.SHOTS}/einstellungen-verlauf.png` })
  await palette.first().getByRole('button').click()
  await expect(html).toHaveAttribute('data-theme', 'light')
  await expect(palette.nth(1)).toContainText('Undone') // below the undo itself
})
