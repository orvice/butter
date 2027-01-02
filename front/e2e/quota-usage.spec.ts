import { expect, test, type Page } from '@playwright/test'
import {
  ListAgentFilesRequestSchema,
  ListAgentFileSpacesResponseSchema,
} from '../src/gen/agents/v1/agent_file_pb'
import {
  DeleteSessionRequestSchema,
  GetSessionResponseSchema,
  ListSessionsResponseSchema,
} from '../src/gen/agents/v1/agent_service_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import { fromBinary } from '@bufbuild/protobuf'
import { aguiSession } from './support/agui'
import { fulfillProto } from './support/connect'
import { GIB, MIB, Resource, setupQuotas } from './support/quotas'

const storage = {
  breakdown: {
    agentFiles: BigInt(200 * MIB),
    agentFileVersions: BigInt(100 * MIB),
    skills: BigInt(12 * MIB),
    sessionImages: BigInt(500 * MIB),
  },
  sessions: [
    {
      appName: 'agui',
      userId: 'test-user-1',
      sessionId: 'agui-1',
      title: 'Floor plans',
      bytes: BigInt(500 * MIB),
    },
  ],
  fileSpaces: [
    {
      spaceId: 'notes',
      name: 'Notes',
      bytes: BigInt(300 * MIB),
      versionBytes: BigInt(100 * MIB),
    },
  ],
  skills: [
    { name: 'pdf-forms', bytes: BigInt(9 * MIB) },
    { name: 'release-notes', bytes: 1536n },
  ],
}

// What the page says about one resource.
const item = (page: Page, name: string) =>
  page
    .getByRole('listitem')
    .filter({ has: page.getByRole('heading', { name, exact: true, level: 2 }) })

async function open(page: Page) {
  await page.goto('/usage')
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByRole('heading', { level: 1 }).waitFor()
}

// asMember signs in as a member of the workspace without any other role.
async function asMember(page: Page, role = 'member') {
  await page.route(
    '**/api/agents.v1.WorkspaceService/ListWorkspaceMembers',
    (route) =>
      fulfillProto(route, ListWorkspaceMembersResponseSchema, {
        members: [{ workspaceId: 'default', userId: 'test-user-1', role }],
      })
  )
}

test('shows what is in use, and warns of a limit that is close or reached', async ({
  page,
}) => {
  await setupQuotas(page, {
    limits: {
      [Resource.AGENTS]: 50,
      [Resource.AUTOMATIONS]: 20,
      [Resource.CONCURRENT_RUNS]: 5,
      [Resource.RUNS_PER_DAY]: 1000,
      [Resource.STORAGE_BYTES]: GIB,
    },
    workspaces: [
      {
        id: 'default',
        name: 'Default',
        used: {
          [Resource.AGENTS]: 12,
          [Resource.AUTOMATIONS]: 23,
          [Resource.SKILLS]: 7,
          [Resource.CONCURRENT_RUNS]: null,
          [Resource.RUNS_PER_DAY]: 1000,
          [Resource.STORAGE_BYTES]: 900 * MIB,
        },
      },
    ],
  })
  await open(page)

  const agents = item(page, 'Agents')
  await expect(agents).toContainText('12 of 50')
  await expect(agents.getByRole('meter')).toHaveAttribute('aria-valuenow', '24')
  await expect(agents).not.toContainText('limit')

  const storageItem = item(page, 'Storage')
  await expect(storageItem).toContainText('900 MiB of 1 GiB')
  await expect(storageItem).toContainText('Close to the limit')

  const runs = item(page, 'Runs in 24 hours')
  await expect(runs).toContainText('1,000 of 1,000')
  await expect(runs).toContainText('Limit reached')
  // More than the limit allows, as it was lowered.
  const automations = item(page, 'Automations')
  await expect(automations).toContainText('23 of 20')
  await expect(automations).toContainText('Limit reached')
  await expect(automations.getByRole('meter')).toHaveAttribute(
    'aria-valuenow',
    '100'
  )

  const skills = item(page, 'Skills')
  await expect(skills).toContainText('7 · Unlimited')
  await expect(skills.getByRole('meter')).toHaveCount(0)

  // Not known is not none.
  const concurrent = item(page, 'Runs at the same time')
  await expect(concurrent).toContainText('Not available right now (at most 5)')
  await expect(concurrent.getByRole('meter')).toHaveCount(0)
})

test('a usage that cannot be loaded says so, and can be tried again', async ({
  page,
}) => {
  const state = await setupQuotas(page, { fails: new Set(['GetWorkspaceUsage']) })
  await open(page)
  const error = page.getByRole('alert')
  await expect(error).toContainText('The usage could not be loaded')
  await expect(error).toContainText('the database is away')

  state.fails.clear()
  await error.getByRole('button', { name: 'Try again' }).click()
  await expect(item(page, 'Agents')).toContainText('0 · Unlimited')
  await expect(error).toHaveCount(0)
})

test('storage opens to what takes it, with links to where it can be deleted', async ({
  page,
}) => {
  const state = await setupQuotas(page, {
    storage,
    fails: new Set(['GetWorkspaceStorage']),
  })
  const openedSpaces: string[] = []
  const deletedSessions: string[] = []
  await page.route('**/api/agents.v1.AgentFileService/*', (route) => {
    const url = route.request().url()
    if (url.endsWith('ListAgentFileSpaces')) {
      return fulfillProto(route, ListAgentFileSpacesResponseSchema, {
        spaces: [
          { id: 'docs', name: 'Docs' },
          { id: 'notes', name: 'Notes' },
        ],
      })
    }
    if (url.endsWith('ListAgentFiles')) {
      const body = route.request().postDataBuffer()!
      openedSpaces.push(fromBinary(ListAgentFilesRequestSchema, body).spaceId)
    }
    return route.fallback()
  })
  await page.route('**/api/agents.v1.SessionService/*', (route) => {
    const url = route.request().url()
    if (url.endsWith('GetSession')) {
      return fulfillProto(route, GetSessionResponseSchema, {
        sessionDetail: {
          session: {
            appName: 'agui',
            userId: 'test-user-1',
            sessionId: 'agui-1',
          },
        },
      })
    }
    if (url.endsWith('DeleteSession')) {
      const body = route.request().postDataBuffer()!
      deletedSessions.push(
        fromBinary(DeleteSessionRequestSchema, body).sessionId
      )
    }
    return route.fallback()
  })
  await open(page)
  const details = item(page, 'Storage')
  await details.getByText('What takes the space').click()

  await expect(details.getByRole('alert')).toContainText(
    'The sizes could not be loaded'
  )
  state.fails.clear()
  await details.getByRole('button', { name: 'Try again' }).click()

  for (const [part, size] of [
    ['Files', '200 MiB'],
    ['Older versions', '100 MiB'],
    ['Skills', '12 MiB'],
    ['Images', '500 MiB'],
  ]) {
    await expect(
      details.locator('dl > div').filter({ hasText: part })
    ).toContainText(size)
  }
  await expect(
    details.getByRole('listitem').filter({ hasText: 'Notes' })
  ).toContainText('100 MiB of it in older versions300 MiB')

  await details.getByRole('link', { name: 'Notes' }).click()
  await expect(page.getByText('Notes', { exact: true }).nth(1)).toBeVisible()
  expect(openedSpaces).toEqual(['notes'])

  await page.goBack()
  await item(page, 'Storage').getByText('What takes the space').click()
  await page.getByRole('link', { name: 'Floor plans' }).click()
  await page.getByRole('button', { name: 'Delete' }).click()
  await page.getByRole('alertdialog').getByText('Delete', { exact: true }).click()
  await expect(page.getByText('Session deleted')).toBeVisible()
  await expect(page).toHaveURL(/\/sessions$/)
  expect(deletedSessions).toEqual(['agui-1'])
})

test('a thread that is deleted in the sidebar leaves the numbers, too', async ({
  page,
}) => {
  const state = await setupQuotas(page, {
    storage,
    limits: { [Resource.STORAGE_BYTES]: GIB },
    workspaces: [
      {
        id: 'default',
        name: 'Default',
        used: { [Resource.STORAGE_BYTES]: 812 * MIB },
      },
    ],
  })
  await page.route('**/api/agents.v1.SessionService/*', (route) => {
    const url = route.request().url()
    if (url.endsWith('ListSessions')) {
      return fulfillProto(route, ListSessionsResponseSchema, {
        sessions: [aguiSession('1', 'Floor plans', { agentId: 'writer' })],
      })
    }
    if (url.endsWith('DeleteSession')) {
      state.workspaces[0].used[Resource.STORAGE_BYTES] = 312 * MIB
      state.storage.sessions = []
    }
    return route.fallback()
  })
  await open(page)
  await expect(item(page, 'Storage')).toContainText('812 MiB of 1 GiB')
  const row = page
    .getByRole('navigation', { name: 'Threads' })
    .locator('[data-sidebar="menu-item"]')
    .filter({ hasText: 'Floor plans' })
  await row.hover()
  await row.getByRole('button', { name: 'Thread actions' }).click()
  await page.getByRole('menuitem', { name: 'Delete' }).click()
  await page.getByRole('alertdialog').getByText('Delete', { exact: true }).click()
  await expect(page.getByText('Thread deleted')).toBeVisible()
  await expect(item(page, 'Storage')).toContainText('312 MiB of 1 GiB')
})

test('a member is told that only their own sessions are listed', async ({
  page,
}) => {
  await setupQuotas(page, { storage }, { role: 'user' })
  await asMember(page)
  await open(page)
  await page.getByText('What takes the space').click()
  await expect(
    page.getByRole('heading', { name: 'Your sessions with the largest images' })
  ).toBeVisible()
})

test('Skills open to a list where one can be deleted, by keyboard alone', async ({
  page,
}) => {
  const state = await setupQuotas(page, { storage })
  await open(page)
  const skills = item(page, 'Skills')
  const summary = skills.getByText('All Skills')
  await summary.focus()
  await page.keyboard.press('Enter')
  await expect(
    skills.getByRole('listitem').filter({ hasText: 'release-notes' })
  ).toContainText('1.5 KiB')

  const remove = skills.getByRole('button', { name: 'Delete pdf-forms' })
  await page.keyboard.press('Tab')
  await expect(remove).toBeFocused()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('alertdialog', { name: 'Delete pdf-forms?' })
  await expect(dialog).toContainText('Agents that use it go on without it.')
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(remove).toBeFocused()
  expect(state.deletedSkills).toEqual([])

  await page.keyboard.press('Enter')
  await dialog.getByRole('button', { name: 'Delete Skill' }).press('Enter')
  await expect(page.getByText('Skill deleted')).toBeVisible()
  await expect(remove).toHaveCount(0)
  expect(state.deletedSkills).toEqual(['pdf-forms'])
  // The focus does not fall out of the page with the button.
  await expect(skills.locator('summary')).toBeFocused()
})

test('a member finds the usage page, and nothing of the administration', async ({
  page,
}) => {
  const adminCalls: string[] = []
  page.on('request', (request) => {
    if (request.url().includes('QuotaAdminService')) {
      adminCalls.push(request.url())
    }
  })
  for (const role of ['member', 'owner']) {
    await setupQuotas(page, {}, { role: 'user' })
    await asMember(page, role)
    await page.goto('/manage?tab=workspace')
    const link = page.getByRole('link', { name: /^Usage/ })
    await link.waitFor()
    await expect(page.getByRole('link', { name: /^Quotas/ })).toHaveCount(0)

    await link.click()
    await expect(item(page, 'Agents')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Change limits' })).toHaveCount(
      0
    )

    await page.goto('/admin/quotas')
    await expect(page).toHaveURL(/\/403$/)
  }
  expect(adminCalls).toEqual([])
})

test('the usage page fits a phone', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  await setupQuotas(page, {
    limits: { [Resource.STORAGE_BYTES]: GIB },
    workspaces: [
      {
        id: 'default',
        name: 'Default',
        used: {
          [Resource.CONCURRENT_RUNS]: null,
          [Resource.STORAGE_BYTES]: 1000 * MIB,
        },
      },
    ],
    storage: {
      ...storage,
      skills: [{ name: 'a'.repeat(64), bytes: 9n }],
      fileSpaces: [
        { spaceId: 'x', name: 'word'.repeat(30), bytes: 9n, versionBytes: 1n },
      ],
    },
  })
  await open(page)
  await page.getByText('All Skills').click()
  await page.getByText('What takes the space').click()
  await expect(page.getByRole('link', { name: 'Floor plans' })).toBeVisible()
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth
    )
  ).toBeLessThanOrEqual(0)
  // Nothing is cut off on the side either.
  const remove = page.getByRole('button', { name: /^Delete a+/ })
  const box = (await remove.boundingBox())!
  expect(box.x + box.width).toBeLessThanOrEqual(320)
})

// openCreateDialog opens the dialog that creates a workspace.
async function openCreateDialog(page: Page) {
  await page.getByRole('button', { name: 'Default Workspace' }).click()
  await page.getByRole('menuitem', { name: 'New workspace' }).click()
  const dialog = page.getByRole('dialog', { name: 'New workspace' })
  await expect(dialog).toBeVisible()
  return dialog
}

test('the dialog for a new workspace tells how many the user has', async ({
  page,
}) => {
  const state = await setupQuotas(
    page,
    { limits: { [Resource.WORKSPACES_PER_USER]: 3 }, created: 2 },
    { role: 'user' }
  )
  await asMember(page)
  await open(page)
  const dialog = await openCreateDialog(page)
  await expect(dialog).toContainText('You have created 2 of 3 workspaces.')
  await expect(dialog).not.toContainText('wait for 24 hours')
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  state.created = 3
  await openCreateDialog(page)
  await expect(dialog).toContainText(
    'You have created 3 of 3 workspaces. For another one, delete one and wait for 24 hours.'
  )
  // It counts for the user, so the page of the workspace does not have it.
  await expect(item(page, 'Workspaces per user')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  state.created = 5
  await openCreateDialog(page)
  await expect(dialog).toContainText(
    'You have created 5 of 3 workspaces. For another one, delete 3 and wait for 24 hours.'
  )
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  state.created = 0
  state.limits[Resource.WORKSPACES_PER_USER] = 0
  await openCreateDialog(page)
  await expect(dialog).toContainText(
    'You have created 0 of 0 workspaces. An administrator has to raise the limit.'
  )
  await expect(dialog).not.toContainText('delete')
})

test('the dialog for a new workspace is silent without a limit', async ({
  page,
}) => {
  const state = await setupQuotas(page, { created: 2 })
  await open(page)
  const asked = page.waitForResponse(/GetMyUsage/)
  const dialog = await openCreateDialog(page)
  await asked
  await expect(dialog).not.toContainText('You have created')
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  // Nor does it get in the way when nobody knows.
  state.fails.add('GetMyUsage')
  const failed = page.waitForResponse(/GetMyUsage/)
  await openCreateDialog(page)
  await failed
  await expect(
    dialog.getByRole('button', { name: 'Create workspace' })
  ).toBeEnabled()
  await expect(page.locator('[data-sonner-toast], [role="alert"]')).toHaveCount(0)
})
