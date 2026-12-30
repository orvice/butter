import { expect, test, type Page } from '@playwright/test'
import { create, fromBinary } from '@bufbuild/protobuf'
import { MeResponseSchema } from '../src/gen/agents/v1/auth_pb'
import * as plane from '../src/gen/agents/v1/plane_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

type Answer = 'delivered' | 'unavailable'

interface Options {
  records: Array<{
    activityId: string
    replyDeliveryStatus: string
    batchActivityIds?: string[]
  }>
  // What the server has stored of the delivery; not_found if null.
  delivery?: { status: string; attempts: number; lastError: string } | null
  // The caller's role in the workspace; a global admin if absent.
  role?: string
}

async function setup(page: Page, options: Options) {
  const state = {
    records: options.records.map((record) =>
      create(plane.PlaneProcessingRecordSchema, {
        id: `record-${record.activityId}`,
        installationId: 'inst',
        runId: 'run',
        botUserId: 'bot',
        eventAction: `prompt ${record.activityId}`,
        status: plane.PlaneProcessingStatus.SUCCEEDED,
        ...record,
      })
    ),
    delivery:
      options.delivery === undefined
        ? { status: 'unknown', attempts: 3, lastError: 'Plane timed out' }
        : options.delivery,
    answer: 'delivered' as Answer,
    // Why an unavailable Plane did not take the reply.
    lastError: 'Plane is down',
    // Holds the answer to a retry back until it resolves.
    hold: Promise.resolve(),
    reads: [] as string[],
    retries: [] as Array<{ key: string; owner: string }>,
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('PlaneAppService/ListPlaneProcessingRecords')) {
      return fulfillProto(
        route,
        plane.ListPlaneProcessingRecordsResponseSchema,
        { records: state.records }
      )
    }
    if (url.includes('PlaneAppService/GetPlaneDelivery')) {
      const { key } = fromBinary(
        plane.GetPlaneDeliveryRequestSchema,
        route.request().postDataBuffer()!
      )
      state.reads.push(key)
      if (!state.delivery) {
        return fulfillConnectError(route, 'not_found', 'plane delivery not found')
      }
      return fulfillProto(route, plane.GetPlaneDeliveryResponseSchema, {
        delivery: { key, ...state.delivery },
      })
    }
    if (url.includes('PlaneAppService/RetryPlaneDelivery')) {
      const { key, owner } = fromBinary(
        plane.RetryPlaneDeliveryRequestSchema,
        route.request().postDataBuffer()!
      )
      state.retries.push({ key, owner })
      await state.hold
      const attempts = (state.delivery?.attempts ?? 0) + 1
      if (state.answer === 'unavailable') {
        const { lastError } = state
        state.delivery = { status: 'unknown', attempts, lastError }
        return fulfillConnectError(
          route,
          'unavailable',
          `plane did not confirm the reply: ${lastError}`
        )
      }
      state.delivery = { status: 'delivered', attempts, lastError: '' }
      for (const record of state.records) record.replyDeliveryStatus = 'delivered'
      return fulfillProto(route, plane.RetryPlaneDeliveryResponseSchema, {
        delivery: { key, ...state.delivery },
      })
    }
    return false
  })
  if (options.role) {
    await page.route('**/api/agents.v1.AuthService/Me', (route) =>
      fulfillProto(route, MeResponseSchema, {
        user: { id: 'test-user-1', username: 'someone', role: 'user' },
      })
    )
    await page.route(
      '**/api/agents.v1.WorkspaceService/ListWorkspaceMembers',
      (route) =>
        fulfillProto(route, ListWorkspaceMembersResponseSchema, {
          members: [
            {
              workspaceId: 'default',
              userId: 'test-user-1',
              role: options.role,
            },
          ],
        })
    )
  }
  await page.goto('/')
  return state
}

const row = (page: Page, activityId: string) =>
  page.getByRole('listitem').filter({ hasText: `prompt ${activityId}` })
const retryButton = (page: Page, activityId: string) =>
  row(page, activityId).getByRole('button', { name: /^Retry reply/ })
const dialogOf = (page: Page) =>
  page.getByRole('alertdialog', { name: 'Send this reply again?' })

test('sends the one reply of a batch again after a confirmation', async ({
  page,
}) => {
  const batchActivityIds = ['first', 'second']
  const state = await setup(page, {
    records: [
      { activityId: 'second', replyDeliveryStatus: 'unknown', batchActivityIds },
      { activityId: 'first', replyDeliveryStatus: 'unknown', batchActivityIds },
    ],
  })

  await retryButton(page, 'second').click()
  const dialog = dialogOf(page)
  await expect(dialog).toContainText('appears there twice')
  await expect(dialog).toContainText('does not run the agent again')
  await expect(dialog).toContainText('Attempts so far: 3')
  await expect(dialog).toContainText('Plane timed out')
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  expect(state.reads).toEqual(['inst:run:first:reply'])
  expect(state.retries).toEqual([])

  await dialog.getByRole('button', { name: 'Send again' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByText('Plane confirmed the reply')).toBeVisible()
  await expect(row(page, 'second')).toContainText('Reply delivery: delivered')
  await expect(page.getByRole('button', { name: /^Retry reply/ })).toHaveCount(0)
  await expect(row(page, 'second')).toBeFocused()
  expect(state.retries).toEqual([{ key: 'inst:run:first:reply', owner: 'bot' }])
})

test('cancelling sends nothing', async ({ page }) => {
  const state = await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'permanent_failure' }],
  })
  await retryButton(page, 'a').click()
  await dialogOf(page).getByRole('button', { name: 'Cancel' }).click()
  await expect(dialogOf(page)).toHaveCount(0)
  await expect(retryButton(page, 'a')).toBeFocused()

  // Each opening shows what the server knows by then.
  state.delivery = { status: 'unknown', attempts: 7, lastError: '' }
  await retryButton(page, 'a').click()
  await expect(dialogOf(page)).toContainText('Attempts so far: 7')
  await page.keyboard.press('Escape')
  await expect(dialogOf(page)).toHaveCount(0)
  await expect(retryButton(page, 'a')).toBeFocused()
  expect(state.retries).toEqual([])
})

test('says in the dialog why a retry failed, and can go on', async ({
  page,
}) => {
  const state = await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
  })
  state.answer = 'unavailable'
  await retryButton(page, 'a').click()
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Send again' }).click()
  await expect(dialog.getByRole('alert')).toContainText(
    'plane did not confirm the reply: Plane is down'
  )
  await expect(dialog).toContainText('Attempts so far: 4')
  // Said once: not in a toast behind the dialog, nor as the last error.
  await expect(page.getByText('Plane is down')).toHaveCount(1)

  // The next opening starts afresh, with what the server knows.
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await retryButton(page, 'a').click()
  await expect(dialog.getByRole('alert')).toHaveCount(0)
  await expect(dialog).toContainText('Last error: Plane is down')

  state.answer = 'delivered'
  await dialog.getByRole('button', { name: 'Send again' }).click()
  await expect(dialog).toHaveCount(0)
  expect(state.retries).toHaveLength(2)
})

test('stays open while it sends, and sends once', async ({ page }) => {
  const state = await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
  })
  let release = () => {}
  state.hold = new Promise((resolve) => (release = resolve))
  await retryButton(page, 'a').click()
  const dialog = dialogOf(page)
  await dialog.getByRole('button', { name: 'Send again' }).click()
  await expect(dialog.getByRole('button', { name: 'Sending…' })).toBeDisabled()
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await expect(dialog).toContainText('up to 30 seconds')
  await page.keyboard.press('Escape')
  // Visible would not do: a closing dialog is, until its animation ends.
  expect(await dialog.getAttribute('data-state')).toBe('open')
  release()
  await expect(dialog).toHaveCount(0)
  expect(state.retries).toHaveLength(1)
})

test('does not offer to send what Plane has confirmed meanwhile', async ({
  page,
}) => {
  await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
    delivery: { status: 'delivered', attempts: 4, lastError: '' },
  })
  await retryButton(page, 'a').click()
  const dialog = dialogOf(page)
  await expect(dialog).toContainText('Plane has confirmed this reply')
  await expect(dialog.getByRole('button', { name: 'Send again' })).toBeDisabled()
})

test('says when the reply is no longer stored', async ({ page }) => {
  await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
    delivery: null,
  })
  await retryButton(page, 'a').click()
  const dialog = dialogOf(page)
  await expect(dialog).toContainText('no longer has this reply')
  await expect(dialog.getByRole('button', { name: 'Send again' })).toBeDisabled()
})

test('offers a retry only for replies Butter gave up on', async ({ page }) => {
  const statuses = ['', 'pending', 'retryable', 'delivered', 'not_recorded']
  await setup(page, {
    records: [...statuses, 'unknown', 'permanent_failure'].map((status) => ({
      activityId: `<${status}>`,
      replyDeliveryStatus: status,
    })),
  })
  await expect(retryButton(page, '<unknown>')).toBeVisible()
  await expect(retryButton(page, '<permanent_failure>')).toBeVisible()
  await expect(page.getByRole('button', { name: /^Retry reply/ })).toHaveCount(2)
})

for (const [role, count] of [
  ['owner', 1],
  ['admin', 1],
  ['member', 0],
] as const) {
  test(`a workspace ${role} is offered ${count} retries`, async ({ page }) => {
    const members = page.waitForResponse(/ListWorkspaceMembers/)
    await setup(page, {
      records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
      role,
    })
    await members
    await expect(row(page, 'a')).toBeVisible()
    await expect(retryButton(page, 'a')).toHaveCount(count)
  })
}

test('reaches the replies of older records', async ({ page }) => {
  await setup(page, {
    records: Array.from({ length: 10 }, (_, i) => ({
      activityId: `<${i}>`,
      replyDeliveryStatus: i === 9 ? 'unknown' : 'delivered',
    })),
  })
  await expect(row(page, '<7>')).toBeVisible()
  await expect(row(page, '<8>')).toHaveCount(0)

  const all = page.getByRole('button', { name: 'Show all 10' })
  await all.click()
  await expect(retryButton(page, '<9>')).toBeVisible()
  await page.getByRole('button', { name: 'Show fewer' }).click()
  await expect(row(page, '<8>')).toHaveCount(0)
  await expect(all).toBeFocused()
})

test('fits a phone, whatever Plane answered', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 })
  const url = `https://plane.example/${'segment'.repeat(12)}`
  const state = await setup(page, {
    records: [{ activityId: 'a', replyDeliveryStatus: 'unknown' }],
    delivery: { status: 'unknown', attempts: 3, lastError: `Post ${url}` },
  })
  state.records[0].status = plane.PlaneProcessingStatus.FAILED_UNCERTAIN
  state.lastError = `Post ${url}`
  state.answer = 'unavailable'
  await page.reload()

  const badge = row(page, 'a').getByText('Uncertain — review required')
  const [button, status] = await Promise.all([
    retryButton(page, 'a').boundingBox(),
    badge.boundingBox(),
  ])
  const apart =
    button!.x + button!.width <= status!.x ||
    button!.y >= status!.y + status!.height
  expect(apart).toBe(true)

  await retryButton(page, 'a').click()
  const dialog = dialogOf(page)
  const fits = () =>
    dialog.evaluate((element) => element.scrollWidth <= element.clientWidth)
  await expect(dialog).toContainText('Last error: Post https://plane.example')
  expect(await fits()).toBe(true)
  await dialog.getByRole('button', { name: 'Send again' }).click()
  await expect(dialog.getByRole('alert')).toContainText('https://plane.example')
  expect(await fits()).toBe(true)
})
