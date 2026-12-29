import { expect, test, type Page, type Route } from '@playwright/test'
import { create, fromBinary, type DescMessage } from '@bufbuild/protobuf'
import {
  ListUsersResponseSchema,
  MeResponseSchema,
  UserSchema,
} from '../src/gen/agents/v1/auth_pb'
import {
  AddWorkspaceMemberRequestSchema,
  AddWorkspaceMemberResponseSchema,
  CreateWorkspaceRequestSchema,
  CreateWorkspaceResponseSchema,
  DeleteWorkspaceRequestSchema,
  DeleteWorkspaceResponseSchema,
  ListWorkspaceMembersResponseSchema,
  ListWorkspacesResponseSchema,
  WorkspaceMemberSchema,
  WorkspaceSchema,
} from '../src/gen/agents/v1/workspace_pb'
import { fulfillConnectError, fulfillProto } from './support/connect'

function decode<T extends DescMessage>(schema: T, route: Route) {
  return fromBinary(schema, route.request().postDataBuffer() ?? Buffer.alloc(0))
}

const accounts = [
  { id: 'id-ann', username: 'gith_ann', displayName: 'Ann' },
  { id: 'id-bob', username: 'bob', displayName: 'Bob' },
].map((user) => create(UserSchema, user))

/** A server with these accounts, on which Ann is signed in. */
async function server(
  page: Page,
  options: { role?: string; slugs?: string[]; memberRole?: string } = {}
) {
  const { role = 'user', slugs = [], memberRole = 'owner' } = options
  const workspaces = slugs.map((slug) =>
    create(WorkspaceSchema, { id: `id-${slug}`, name: slug, slug })
  )
  const members = workspaces.map((workspace) =>
    create(WorkspaceMemberSchema, {
      workspaceId: workspace.id,
      userId: 'id-ann',
      username: 'gith_ann',
      displayName: 'Ann',
      role: memberRole,
    })
  )
  const seen = {
    usersListed: 0,
    agentsListedIn: [] as string[],
    deleted: [] as string[],
  }

  await page.addInitScript(() => {
    localStorage.setItem('butter_token', 'fake-test-token')
  })
  await page.route('**/api/agents.v1.**', async (route) => {
    const method = route.request().url().split('/').pop()
    const selected = route.request().headers()['x-workspace-id'] ?? ''
    switch (method) {
      case 'Me':
        return void (await fulfillProto(route, MeResponseSchema, {
          user: { ...accounts[0], role },
        }))
      case 'ListUsers':
        seen.usersListed++
        if (role !== 'admin') {
          return void (await fulfillConnectError(
            route,
            'permission_denied',
            'admin role required'
          ))
        }
        return void (await fulfillProto(route, ListUsersResponseSchema, {
          users: accounts,
        }))
      case 'ListWorkspaces':
        return void (await fulfillProto(route, ListWorkspacesResponseSchema, {
          workspaces,
        }))
      case 'CreateWorkspace': {
        const { workspace } = decode(CreateWorkspaceRequestSchema, route)
        const slug = workspace?.slug ?? ''
        if (slug === 'default' || workspaces.some((w) => w.slug === slug)) {
          return void (await fulfillConnectError(
            route,
            'already_exists',
            'workspace already exists'
          ))
        }
        const created = create(WorkspaceSchema, {
          id: `id-${slug}`,
          name: workspace?.name,
          slug,
        })
        workspaces.push(created)
        return void (await fulfillProto(route, CreateWorkspaceResponseSchema, {
          workspace: created,
        }))
      }
      case 'ListWorkspaceMembers':
        return void (await fulfillProto(
          route,
          ListWorkspaceMembersResponseSchema,
          { members: members.filter((m) => m.workspaceId === selected) }
        ))
      case 'AddWorkspaceMember': {
        const req = decode(AddWorkspaceMemberRequestSchema, route)
        const user = accounts.find((a) => a.username === req.username)
        if (!user) {
          return void (await fulfillConnectError(
            route,
            'not_found',
            `there is no user named "${req.username}"`
          ))
        }
        const member = create(WorkspaceMemberSchema, {
          workspaceId: req.workspaceId,
          userId: user.id,
          username: user.username,
          displayName: user.displayName,
          role: req.role,
        })
        members.push(member)
        return void (await fulfillProto(
          route,
          AddWorkspaceMemberResponseSchema,
          { member }
        ))
      }
      case 'DeleteWorkspace': {
        const { id } = decode(DeleteWorkspaceRequestSchema, route)
        seen.deleted.push(id)
        workspaces.splice(0, Infinity, ...workspaces.filter((w) => w.id !== id))
        return void (await fulfillProto(
          route,
          DeleteWorkspaceResponseSchema,
          {}
        ))
      }
      case 'ListAgents':
        seen.agentsListedIn.push(selected)
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/proto',
      body: Buffer.alloc(0),
    })
  })
  return seen
}

const switcher = (page: Page) =>
  page.locator('[data-slot=sidebar-header] [data-slot=dropdown-menu-trigger]')

test('a new user creates a first workspace without changing the form', async ({
  page,
}) => {
  await server(page)
  await page.goto('/agents')
  await expect(page.getByText('Create your first workspace')).toBeVisible()
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue("Ann's workspace")
  await expect(page.getByLabel('Slug')).toHaveValue('gith-ann')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await expect(switcher(page)).toContainText("Ann's workspace")
  await expect(page.getByText('Create your first workspace')).toBeHidden()
})

test('the slug follows the name until it is edited, and a taken one is reported', async ({
  page,
}) => {
  await server(page)
  await page.goto('/agents')
  const name = page.getByLabel('Name', { exact: true })
  const slug = page.getByLabel('Slug')
  await name.fill('Default')
  await expect(slug).toHaveValue('default')
  await name.fill('研发')
  await expect(slug).toHaveValue('gith-ann')
  await slug.fill('Default')
  await name.fill('Research')
  await expect(slug).toHaveValue('default')

  await page.getByRole('button', { name: 'Create workspace' }).click()
  await expect(slug).toBeFocused()
  await expect(slug).toHaveAttribute('aria-invalid', 'true')
  await expect(slug).toHaveAccessibleDescription(
    'This slug is taken. Choose another one.'
  )
  await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)

  await slug.fill('research-')
  await expect(slug).toHaveAttribute('aria-invalid', 'false')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await expect(switcher(page)).toContainText('Research')
})

test('a further workspace is created from the switcher and selected', async ({
  page,
}) => {
  const seen = await server(page, { slugs: ['alpha', 'beta'] })
  await page.goto('/agents')
  await expect(switcher(page)).toContainText('alpha')
  await switcher(page).click()
  await page.getByRole('menuitem', { name: 'New workspace' }).click()
  const dialog = page.getByRole('dialog', { name: 'New workspace' })
  await dialog.getByLabel('Name', { exact: true }).fill('Gamma Team')
  await expect(dialog.getByLabel('Slug')).toHaveValue('gamma-team')
  await dialog.getByRole('button', { name: 'Create workspace' }).click()

  await expect(dialog).toBeHidden()
  await expect(switcher(page)).toContainText('Gamma Team')
  // The page now shows the new workspace, not the one before.
  await expect.poll(() => seen.agentsListedIn.at(-1)).toBe('id-gamma-team')
  await page.reload()
  await expect(switcher(page)).toContainText('Gamma Team')
})

test('an owner adds a member by username without listing users', async ({
  page,
}) => {
  const seen = await server(page, { slugs: ['alpha'] })
  await page.goto('/workspaces')
  const username = page.getByLabel('Username')
  await username.fill('nobody')
  await username.press('Enter')
  await expect(username).toBeFocused()
  await expect(username).toHaveAccessibleDescription(
    'there is no user named "nobody"'
  )
  await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)

  await username.fill('bob')
  await page.getByRole('button', { name: 'Add member' }).click()
  const row = page.getByRole('row', { name: /@bob/ })
  await expect(row).toContainText('Bob')
  await expect(username).toHaveValue('')
  await expect(page.getByRole('row', { name: /@gith_ann/ })).toContainText(
    'Ann'
  )
  expect(seen.usersListed).toBe(0)
})

test('a workspace is deleted only once its name is typed', async ({ page }) => {
  const seen = await server(page, { slugs: ['alpha', 'beta'] })
  await page.goto('/workspaces')
  const open = page.getByRole('button', { name: 'Delete workspace' })
  const dialog = page.getByRole('alertdialog', { name: 'Delete workspace' })
  const name = dialog.getByLabel('Type alpha to confirm')
  const confirm = dialog.getByRole('button', { name: 'Delete workspace' })

  await open.click()
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await expect(dialog).toContainText('agents, conversations, skills, files')
  await expect(confirm).toBeDisabled()
  await name.fill('beta')
  await name.press('Enter')
  await expect(confirm).toBeDisabled()
  await name.fill('alpha')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  expect(seen.deleted).toEqual([])

  await open.click()
  await expect(name).toHaveValue('')
  await name.fill('alpha')
  await name.press('Enter')
  await expect(dialog).toBeHidden()
  expect(seen.deleted).toEqual(['id-alpha'])
  await expect(switcher(page)).toContainText('beta')
})

test('a member who is not an owner sees the members and cannot change them', async ({
  page,
}) => {
  await server(page, { slugs: ['alpha'], memberRole: 'member' })
  await page.goto('/workspaces')
  const row = page.getByRole('row', { name: /@gith_ann/ })
  await expect(row.getByRole('combobox')).toBeDisabled()
  await expect(row.getByRole('button', { name: 'Remove' })).toBeDisabled()
  await expect(page.getByLabel('Username')).toHaveCount(0)
})

test('a global admin is offered the users who are not members yet', async ({
  page,
}) => {
  await server(page, { role: 'admin', slugs: ['alpha'] })
  await page.goto('/workspaces')
  await expect(page.locator('#member-usernames option')).toHaveCount(1)
  await expect(page.locator('#member-usernames option')).toHaveAttribute(
    'value',
    'bob'
  )
})

test('a refused OAuth sign-up says what to do', async ({ page }) => {
  await page.route('**/api/agents.v1.**', (route) =>
    fulfillConnectError(
      route,
      'permission_denied',
      'there is no account for you yet; ask an administrator'
    )
  )
  await page.goto('/auth/oauth/callback/github?code=c&state=s')
  await expect(
    page.getByText('there is no account for you yet; ask an administrator', {
      exact: true,
    })
  ).toBeVisible()
})
