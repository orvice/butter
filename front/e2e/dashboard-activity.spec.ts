import { expect, test, type Page } from '@playwright/test'
import { GetActivityFeedResponseSchema } from '../src/gen/agents/v1/dashboard_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

// The section of the home page under a heading.
const section = (page: Page, title: string) =>
  page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: title, exact: true }) })

test('a stopped run is neither active nor in need of attention', async ({
  page,
}) => {
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (!url.includes('DashboardService/GetActivityFeed')) return false
    return fulfillProto(route, GetActivityFeedResponseSchema, {
      events: [
        { id: '1', kind: 'invocation', actor: 'writer', message: 'going on' },
        {
          id: '2',
          kind: 'execution_cancelled',
          actor: 'writer',
          message: 'stopped by hand',
        },
        { id: '3', kind: 'error', actor: 'writer', message: 'went wrong' },
      ],
    })
  })
  await page.goto('/')

  const active = section(page, 'Active now')
  await expect(active).toContainText('going on')
  await expect(active).toContainText('1 running')
  await expect(active).not.toContainText('stopped by hand')

  const attention = section(page, 'Needs attention')
  await expect(attention).toContainText('went wrong')
  await expect(attention).not.toContainText('stopped by hand')

  const recent = section(page, 'Recent activity').getByRole('listitem')
  const spinner = page.locator('.animate-spin')
  await expect(
    recent.filter({ hasText: 'going on' }).filter({ has: spinner })
  ).toHaveCount(1)
  const stopped = recent.filter({ hasText: 'stopped by hand' })
  await expect(stopped.locator('.lucide-circle-stop')).toBeVisible()
  await expect(stopped.filter({ has: spinner })).toHaveCount(0)
})
