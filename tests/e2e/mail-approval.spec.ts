import type { PipelineTask } from '../../src/types'
import { expect, test } from '@playwright/test'
import { stubAgents, stubAuthDisabled, stubJson } from './helpers'

const TASK = {
  id: 't1',
  slug: 'answer-client',
  title: 'Answer the client',
  description: 'desc',
  cwd: '/repo',
  worktreePath: null,
  sourceBranch: null,
  targetBranch: null,
  currentStage: 'implementation',
  latestStageRunStatus: 'awaiting_user',
  needsUser: true,
  waitReason: 'Awaiting mail approval',
  parentTaskId: null,
  maxIterations: 20,
  tokenBudget: 0,
  costBudgetCents: 0,
  createdAt: '2026-12-26T09:00:00Z',
  updatedAt: '2026-12-26T10:00:00Z',
  metadata: {},
  silverBullet: false,
  planMode: false,
  priority: 'medium',
  userId: '',
} satisfies PipelineTask & Record<string, unknown>

test('reads an agent\'s mail in the needs-you list and sends it', async ({ page }) => {
  let mails: unknown[] = [{
    id: 'm1',
    taskId: 't1',
    application: 'mail-work',
    draftRef: { account: 'work', folder: 'Drafts' },
    status: 'pending',
    content: {
      to: 'client@example.com',
      subject: 'Your offer',
      html: '<p style="display:none">Fine print</p><p>Hello, see <a href="https://example.com/real">https://example.com/offer</a></p><script>document.title = "x"</script>',
    },
    requestedAt: '2026-12-26T10:00:00Z',
  }]
  await stubAuthDisabled(page)
  await stubAgents(page)
  await stubJson(page, '/api/projects', [])
  await stubJson(page, '/api/pairing', { paired: true, nonce: 'n' })
  await stubJson(page, '/api/tasks', [TASK])
  await page.route('/api/outbound-mail', route => route.fulfill({ json: mails }))
  await page.route('/api/outbound-mail/m1/approve', (route) => {
    const sent = { ...mails[0] as object, status: 'sent' }
    mails = []
    return route.fulfill({ json: sent })
  })
  await page.goto('/')

  await page.getByTestId('mission-mail-read').click()
  const mail = page.getByTestId('mail-approval')
  await expect(mail).toContainText('client@example.com')
  await expect(mail).toContainText('Your offer')
  // What the sender hid is shown, and a link says where it really goes.
  await expect(mail.getByTestId('mail-html').getByText('Fine print')).toBeVisible()
  await expect(mail.getByTestId('mail-html')).toContainText('https://example.com/real')

  const request = page.waitForRequest('/api/outbound-mail/m1/approve')
  await mail.getByTestId('mail-send').click()
  expect((await request).method()).toBe('POST')
  await expect(page.getByText('Sent to client@example.com')).toBeVisible()
  await expect(mail).toHaveCount(0)
})
