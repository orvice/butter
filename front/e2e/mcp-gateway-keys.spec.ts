import { create, fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { expect, test, type Page } from '@playwright/test'
import { MCPServerTransport } from '../src/gen/agents/v1/agent_pb'
import { ListMCPServersResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import { MeResponseSchema } from '../src/gen/agents/v1/auth_pb'
import {
  ListMCPToolsRequestSchema,
  ListMCPToolsResponseSchema,
} from '../src/gen/agents/v1/dashboard_pb'
import * as gateway from '../src/gen/agents/v1/mcp_gateway_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

const SECRET = 'mcpgw_the-secret'
const HTTP = MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP
const SSE = MCPServerTransport.MCP_SERVER_TRANSPORT_SSE

type Key = MessageInitShape<typeof gateway.MCPGatewayKeySchema>

interface Options {
  keys?: Key[]
  // The caller's role in the workspace; a global admin if absent.
  role?: string
}

const ago = (days: number) =>
  timestampFromDate(new Date(Date.now() - days * 86_400_000))

async function setup(page: Page, options: Options = {}) {
  const state = {
    keys: (options.keys ?? []).map((key) =>
      create(gateway.MCPGatewayKeySchema, { workspaceId: 'default', ...key })
    ),
    servers: [
      { id: 'notion', name: 'Notion', transport: HTTP },
      { id: 'my.github', name: 'GitHub', transport: HTTP },
      { id: 'legacy', name: 'Legacy', transport: SSE },
      { id: 'a/b', name: 'Slashed', transport: HTTP },
    ],
    // The servers asked for their tools, in order.
    probed: [] as string[],
    created: [] as gateway.CreateMCPGatewayKeyRequest[],
    updated: [] as gateway.UpdateMCPGatewayKeyRequest[],
    revoked: [] as string[],
    // Why the server refuses to create a key, if it does.
    refusal: '',
    listFails: false,
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = () => route.request().postDataBuffer()!
    if (url.includes('MCPServerService/ListMCPServers')) {
      return fulfillProto(route, ListMCPServersResponseSchema, {
        mcpServers: state.servers,
      })
    }
    if (url.includes('MCPServerService/ListMCPTools')) {
      const { serverId } = fromBinary(ListMCPToolsRequestSchema, body())
      state.probed.push(serverId)
      if (serverId !== 'notion') {
        return fulfillProto(route, ListMCPToolsResponseSchema, {
          errors: { [serverId]: 'connection refused' },
        })
      }
      return fulfillProto(route, ListMCPToolsResponseSchema, {
        tools: [
          { name: 'search', description: 'Finds pages', allowed: true },
          { name: 'delete', description: 'Deletes a page', allowed: false },
        ],
      })
    }
    if (url.includes('MCPGatewayService/ListMCPGatewayKeys')) {
      if (state.listFails)
        return fulfillConnectError(route, 'unavailable', 'no')
      return fulfillProto(route, gateway.ListMCPGatewayKeysResponseSchema, {
        keys: state.keys,
      })
    }
    if (url.includes('MCPGatewayService/CreateMCPGatewayKey')) {
      const req = fromBinary(gateway.CreateMCPGatewayKeyRequestSchema, body())
      state.created.push(req)
      if (state.refusal) {
        return fulfillConnectError(route, 'invalid_argument', state.refusal)
      }
      const key = create(gateway.MCPGatewayKeySchema, {
        id: `new-${state.created.length}`,
        prefix: 'mcpgw_the',
        workspaceId: 'default',
        name: req.name,
        grants: req.grants,
        expiresAt: req.expiresAt,
      })
      state.keys.unshift(key)
      return fulfillProto(route, gateway.CreateMCPGatewayKeyResponseSchema, {
        key,
        secret: SECRET,
      })
    }
    if (url.includes('MCPGatewayService/UpdateMCPGatewayKey')) {
      const req = fromBinary(gateway.UpdateMCPGatewayKeyRequestSchema, body())
      state.updated.push(req)
      const key = state.keys.find(({ id }) => id === req.id)!
      key.grants = req.grants
      return fulfillProto(route, gateway.UpdateMCPGatewayKeyResponseSchema, {
        key,
      })
    }
    if (url.includes('MCPGatewayService/RevokeMCPGatewayKey')) {
      const req = fromBinary(gateway.RevokeMCPGatewayKeyRequestSchema, body())
      state.revoked.push(req.id)
      const key = state.keys.find(({ id }) => id === req.id)!
      key.revoked = true
      return fulfillProto(route, gateway.RevokeMCPGatewayKeyResponseSchema, {
        key,
      })
    }
    return false
  })
  await page.route(
    '**/api/agents.v1.WorkspaceService/ListWorkspaceMembers',
    (route) =>
      fulfillProto(route, ListWorkspaceMembersResponseSchema, {
        members: [
          {
            workspaceId: 'default',
            userId: 'test-user-1',
            role: options.role ?? 'owner',
          },
          { workspaceId: 'default', userId: 'ada', displayName: 'Ada L.' },
        ],
      })
  )
  if (options.role) {
    await page.route('**/api/agents.v1.AuthService/Me', (route) =>
      fulfillProto(route, MeResponseSchema, {
        user: { id: 'test-user-1', username: 'someone', role: 'user' },
      })
    )
  }
  await page.goto('/mcp-gateway-keys')
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByRole('heading', { level: 1 }).waitFor()
  return state
}

const createButton = (page: Page) =>
  page.getByRole('button', { name: 'Create key' })
const newKeyDialog = (page: Page) =>
  page.getByRole('dialog', { name: 'New gateway key' })
const createdDialog = (page: Page) =>
  page.getByRole('dialog', { name: /^Key created/ })
const row = (page: Page, name: string) =>
  page.getByRole('row').filter({ hasText: name })
const grantsOf = (req: {
  grants: Array<{ serverId: string; allTools: boolean; tools: string[] }>
}) =>
  req.grants.map(({ serverId, allTools, tools }) => ({
    serverId,
    allTools,
    tools,
  }))

async function openNewKey(page: Page, name = 'Laptop') {
  await createButton(page).click()
  const dialog = newKeyDialog(page)
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  return dialog
}

async function choose(page: Page, key: string, action: string) {
  await row(page, key)
    .getByRole('button', { name: /^Actions for/ })
    .click()
  await page.getByRole('menuitem', { name: action }).click()
}

test('creates a key for a server whose tools cannot be loaded', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const state = await setup(page)
  const dialog = await openNewKey(page)
  // No server is asked before somebody opens it.
  await expect(dialog.getByRole('button', { name: /GitHub/ })).toBeVisible()
  expect(state.probed).toEqual([])

  await dialog.getByRole('button', { name: /GitHub/ }).click()
  const tools = dialog.getByRole('group', { name: 'Tools of GitHub' })
  await expect(tools.getByRole('alert')).toContainText('connection refused')
  expect(new Set(state.probed)).toEqual(new Set(['my.github']))

  const byName = tools.getByLabel('Add tools by name')
  await byName.fill('list_issues, get_issue')
  await byName.press('Enter')
  await expect(byName).toHaveValue('')
  await expect(tools.getByLabel('list_issues')).toBeChecked()
  await byName.fill('close_issue')
  await tools.getByRole('button', { name: 'Add' }).click()
  await tools.getByLabel('get_issue').uncheck()
  await expect(dialog.getByRole('button', { name: /GitHub/ })).toContainText(
    '2 tools'
  )
  expect(state.created).toHaveLength(0)

  await dialog.getByRole('button', { name: 'Create key' }).click()
  const created = createdDialog(page)
  await expect(created).toBeVisible()
  expect(grantsOf(state.created[0])).toEqual([
    {
      serverId: 'my.github',
      allTools: false,
      tools: ['list_issues', 'close_issue'],
    },
  ])

  const origin = new URL(page.url()).origin
  const url = `${origin}/api/workspaces/default/mcp-gateway/my.github`
  const copied = async (label: string) => {
    await created.getByRole('button', { name: `Copy ${label}` }).click()
    await expect(
      created.getByRole('group', { name: label }).getByRole('status')
    ).toHaveText(`${label} copied`)
    return page.evaluate(() => navigator.clipboard.readText())
  }
  expect(await copied('Claude Code')).toBe(
    `claude mcp add --transport http butter-my-github "${url}" --header "Authorization: Bearer ${SECRET}"`
  )
  expect(JSON.parse(await copied('Cursor'))).toEqual({
    mcpServers: {
      'butter-my-github': {
        url,
        headers: { Authorization: `Bearer ${SECRET}` },
      },
    },
  })
  await expect(created).toContainText('X-MCP-Key')
  // Claude Code refuses to add a server that an earlier key gave it.
  await expect(created).toContainText('claude mcp remove <name>')
})

test('shows the secret only once', async ({ page }) => {
  await setup(page)
  const dialog = await openNewKey(page)
  await dialog.getByRole('button', { name: /Notion/ }).click()
  await dialog.getByLabel('search').check()
  await dialog.getByRole('button', { name: 'Create key' }).click()
  const created = createdDialog(page)
  await expect(created.getByRole('group', { name: 'Key' })).toContainText(
    SECRET
  )

  // A click beside the dialog must not lose the secret.
  await page.mouse.click(5, 5)
  await expect(created).toBeVisible()
  await created.getByRole('button', { name: 'Done' }).click()
  await expect(created).toHaveCount(0)
  await expect(createButton(page)).toBeFocused()

  await expect(row(page, 'Laptop')).toContainText('Notion: 1 tool')
  const kept = () =>
    page.evaluate(() =>
      [
        document.documentElement.outerHTML,
        location.href,
        JSON.stringify(history.state),
        JSON.stringify(localStorage),
        JSON.stringify(sessionStorage),
        document.cookie,
      ].join('\n')
    )
  expect(await kept()).not.toContain(SECRET)
  await createButton(page).click()
  await expect(
    newKeyDialog(page).getByLabel('Name', { exact: true })
  ).toHaveValue('')
  expect(await kept()).not.toContain(SECRET)
})

test('says that a key without a selection cannot use anything', async ({
  page,
}) => {
  const state = await setup(page)
  const dialog = await openNewKey(page, 'Empty')
  const note = dialog.getByText('this key cannot use anything yet')
  await expect(note).toBeVisible()

  // Opening a server chooses nothing.
  await dialog.getByRole('button', { name: /Notion/ }).click()
  await expect(dialog.getByLabel('search')).not.toBeChecked()
  await expect(note).toBeVisible()
  await dialog.getByLabel('search').check()
  await expect(note).toHaveCount(0)
  await dialog.getByLabel('search').uncheck()
  await expect(note).toBeVisible()

  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toContainText('cannot use anything yet')
  await expect(createdDialog(page)).not.toContainText('claude mcp add')
  expect(state.created[0].grants).toEqual([])
  await createdDialog(page).getByRole('button', { name: 'Done' }).click()
  await expect(row(page, 'Empty')).toContainText('Nothing yet')
})

test('choosing all tools is a choice of its own', async ({ page }) => {
  const state = await setup(page)
  const dialog = await openNewKey(page)
  await dialog.getByRole('button', { name: /Notion/ }).click()
  await dialog.getByLabel('search').check()
  await expect(dialog.getByLabel('All tools')).not.toBeChecked()
  await dialog.getByLabel('All tools').check()
  await expect(dialog).toContainText('added to the server later are included')
  await expect(dialog.getByLabel('search')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  expect(grantsOf(state.created[0])).toEqual([
    { serverId: 'notion', allTools: true, tools: [] },
  ])
})

test('opens one server at a time, and not those it cannot serve', async ({
  page,
}) => {
  const state = await setup(page)
  const dialog = await openNewKey(page)
  await dialog.getByRole('button', { name: /Notion/ }).click()
  await expect(dialog.getByText('Turned off by the server')).toBeVisible()
  expect(new Set(state.probed)).toEqual(new Set(['notion']))
  await dialog.getByRole('button', { name: /GitHub/ }).click()
  await expect(
    dialog.getByRole('group', { name: 'Tools of GitHub' })
  ).toBeVisible()
  await expect(
    dialog.getByRole('group', { name: 'Tools of Notion' })
  ).toHaveCount(0)

  const item = (name: string) =>
    dialog.getByRole('listitem').filter({ hasText: name })
  await expect(item('Legacy').getByRole('button')).toBeDisabled()
  await expect(item('Legacy')).toContainText('HTTP transport')
  await expect(item('Slashed').getByRole('button')).toBeDisabled()
  await expect(item('Slashed')).toContainText('contains a slash')
})

test('does not drop a tool that was typed but not added', async ({ page }) => {
  const state = await setup(page)
  const dialog = await openNewKey(page)
  await dialog.getByRole('button', { name: /GitHub/ }).click()
  const byName = dialog.getByLabel('Add tools by name')
  await byName.fill('list_issues')
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(byName).toBeFocused()
  expect(
    await byName.evaluate((input: HTMLInputElement) => input.validationMessage)
  ).toContain('Add this tool first')
  expect(state.created).toHaveLength(0)
  await byName.press('Enter')
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  expect(state.created[0].grants[0].tools).toEqual(['list_issues'])
})

test('adds the tools that were typed when their server is closed', async ({
  page,
}) => {
  const state = await setup(page)
  const dialog = await openNewKey(page)
  const github = dialog.getByRole('button', { name: /GitHub/ })
  const byName = dialog.getByLabel('Add tools by name')
  await github.click()
  await byName.fill('list_issues, get_issue')
  // The choice of all tools takes the field away only for a while.
  await dialog.getByLabel('All tools').check()
  await expect(byName).toHaveCount(0)
  await dialog.getByLabel('All tools').uncheck()
  await expect(byName).toHaveValue('list_issues, get_issue')

  await dialog.getByRole('button', { name: /Notion/ }).click()
  await expect(github).toContainText('2 tools')
  await expect(byName).toHaveValue('')
  await dialog.getByLabel('search').check()

  await github.click()
  await expect(dialog.getByLabel('list_issues')).toBeChecked()
  await byName.fill('close_issue')
  await github.click()
  await expect(byName).toHaveCount(0)
  await expect(github).toContainText('3 tools')

  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  expect(grantsOf(state.created[0])).toEqual([
    {
      serverId: 'my.github',
      allTools: false,
      tools: ['list_issues', 'get_issue', 'close_issue'],
    },
    { serverId: 'notion', allTools: false, tools: ['search'] },
  ])
})

test('takes an expiry with a year of four digits', async ({ page }) => {
  const state = await setup(page)
  const dialog = await openNewKey(page)
  const expiry = dialog.getByLabel('Expires (optional)')
  await expiry.fill('202710-12-01T10:00')
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(expiry).toBeFocused()
  await expect(dialog.getByRole('alert')).toHaveCount(0)
  expect(state.created).toHaveLength(0)

  // Without a separator after the year, as on a number pad.
  await expiry.fill('')
  await expiry.focus()
  await page.keyboard.type('120120991010AM')
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  expect(state.created[0].expiresAt).toEqual(
    timestampFromDate(new Date('2099-12-01T10:10'))
  )
})

test('keeps what was entered when the server refuses it', async ({ page }) => {
  const state = await setup(page)
  state.refusal = 'the key would expire in the past'
  const dialog = await openNewKey(page)
  await dialog.getByLabel('Expires (optional)').fill('2099-01-02T03:04')
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(dialog.getByRole('alert')).toContainText(state.refusal)
  await expect(dialog.getByLabel('Name', { exact: true })).toHaveValue('Laptop')
  // Said once: not in a toast behind the dialog too.
  await expect(page.getByText(state.refusal)).toHaveCount(1)

  state.refusal = ''
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  expect(state.created[1].expiresAt).toEqual(
    timestampFromDate(new Date('2099-01-02T03:04'))
  )
})

const keys: Key[] = [
  {
    id: 'k1',
    name: 'Ada laptop',
    prefix: 'mcpgw_ada',
    createdBy: 'ada',
    lastUsedAt: ago(1),
    grants: [
      { serverId: 'notion', tools: ['search', 'fetch'] },
      { serverId: 'legacy', allTools: true },
      { serverId: 'dropped', tools: ['x'] },
    ],
  },
  { id: 'k2', name: 'Old one', prefix: 'mcpgw_old', expiresAt: ago(2) },
  { id: 'k3', name: 'Gone one', prefix: 'mcpgw_gon', revoked: true },
]

test('lists the keys with their state', async ({ page }) => {
  await setup(page, { keys })
  const ada = row(page, 'Ada laptop')
  await expect(ada).toContainText('mcpgw_ada…')
  await expect(ada).toContainText('Notion: 2 tools')
  await expect(ada).toContainText('Legacy: all tools')
  await expect(ada).toContainText('Ada L.')
  await expect(ada).toContainText('Active')
  await ada.getByText('Notion: 2 tools').click()
  await expect(ada.getByText('search, fetch')).toBeVisible()
  await expect(row(page, 'Old one')).toContainText('Root token')
  await expect(row(page, 'Old one')).toContainText('Expired')
  await expect(row(page, 'Gone one')).toContainText('Revoked')

  await row(page, 'Gone one').getByRole('button').click()
  await expect(page.getByRole('menuitem')).toHaveText(['View log'])
})

test('edits what a key may use', async ({ page }) => {
  const state = await setup(page, { keys })
  await choose(page, 'Ada laptop', 'Edit access')
  const dialog = page.getByRole('dialog', { name: 'Edit access: Ada laptop' })
  await dialog.getByRole('button', { name: /Notion/ }).click()
  // The server does not list fetch, but the key may use it.
  await expect(dialog.getByLabel('fetch')).toBeChecked()
  await dialog.getByLabel('fetch').uncheck()
  await dialog.getByLabel('delete').check()
  await expect(
    dialog.getByRole('listitem').filter({ hasText: 'dropped' })
  ).toContainText('no longer exists')
  await dialog.getByRole('button', { name: 'Remove access to dropped' }).click()
  await dialog.getByRole('button', { name: 'Save access' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(
    row(page, 'Ada laptop').getByRole('button', { name: /^Actions/ })
  ).toBeFocused()
  expect(state.updated[0].id).toBe('k1')
  expect(grantsOf(state.updated[0])).toEqual([
    { serverId: 'notion', allTools: false, tools: ['search', 'delete'] },
    { serverId: 'legacy', allTools: true, tools: [] },
  ])
})

test('revokes a key after a confirmation', async ({ page }) => {
  const state = await setup(page, { keys })
  await choose(page, 'Ada laptop', 'Revoke')
  const dialog = page.getByRole('alertdialog', { name: 'Revoke Ada laptop?' })
  await expect(dialog).toContainText('cannot be undone')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  expect(state.revoked).toEqual([])

  await choose(page, 'Ada laptop', 'Revoke')
  await dialog.getByRole('button', { name: 'Revoke key' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(row(page, 'Ada laptop')).toContainText('Revoked')
  expect(state.revoked).toEqual(['k1'])
})

test('a member sees the list but can change nothing', async ({ page }) => {
  const members = page.waitForResponse(/ListWorkspaceMembers/)
  await setup(page, { keys, role: 'member' })
  await members
  await expect(row(page, 'Ada laptop')).toContainText('Notion: 2 tools')
  await expect(createButton(page)).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(
    0
  )
})

test('a workspace admin may change keys', async ({ page }) => {
  await setup(page, { keys, role: 'admin' })
  await expect(createButton(page)).toBeVisible()
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(
    3
  )
})

test('a list that cannot be loaded does not look empty', async ({ page }) => {
  const state = await setup(page)
  await expect(page.getByText('No gateway keys yet')).toBeVisible()
  state.listFails = true
  await page.reload()
  await expect(page.getByRole('alert')).toContainText('could not be loaded')
  await expect(page.getByText('No gateway keys yet')).toHaveCount(0)
  state.listFails = false
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(page.getByText('No gateway keys yet')).toBeVisible()
})

test('the dialogs fit a phone', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 600 })
  const state = await setup(page)
  state.servers[1].name = 'segment'.repeat(12)
  await page.reload()
  const fits = (name: RegExp) =>
    page
      .getByRole('dialog', { name })
      .evaluate(
        (element) =>
          element.scrollWidth <= element.clientWidth &&
          element.getBoundingClientRect().top >= 0 &&
          element.getBoundingClientRect().bottom <= window.innerHeight
      )
  const dialog = await openNewKey(page)
  await dialog.getByRole('button', { name: /segment/ }).click()
  await expect(dialog.getByRole('alert')).toBeVisible()
  await dialog.getByLabel('Add tools by name').fill('t'.repeat(120))
  await dialog.getByLabel('Add tools by name').press('Enter')
  await expect.poll(() => fits(/^New gateway key/)).toBe(true)
  await dialog.getByRole('button', { name: 'Create key' }).click()
  await expect(createdDialog(page)).toBeVisible()
  await expect.poll(() => fits(/^Key created/)).toBe(true)
})
