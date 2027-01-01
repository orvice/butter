import { fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import { expect, test, type Page } from '@playwright/test'
import { MCPServerTransport, type MCPServerSchema } from '../src/gen/agents/v1/agent_pb'
import {
  CreateGlobalMCPServerRequestSchema,
  CreateGlobalMCPServerResponseSchema,
  CreateMCPServerRequestSchema,
  CreateMCPServerResponseSchema,
  GetMCPServerResponseSchema,
  ListGlobalMCPServersResponseSchema,
  ListMCPServersResponseSchema,
  UpdateGlobalMCPServerRequestSchema,
  UpdateGlobalMCPServerResponseSchema,
  UpdateMCPServerRequestSchema,
  UpdateMCPServerResponseSchema,
  type CreateGlobalMCPServerRequest,
  type CreateMCPServerRequest,
  type UpdateGlobalMCPServerRequest,
  type UpdateMCPServerRequest,
} from '../src/gen/agents/v1/agent_service_pb'
import { MeResponseSchema } from '../src/gen/agents/v1/auth_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

type Server = MessageInitShape<typeof MCPServerSchema>

const notion = {
  id: 'notion',
  name: 'Notion',
  transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
  url: 'https://mcp.notion.com/mcp',
}

// setup answers for a workspace with one server, and for one global preset. The
// user is a global admin unless a role in the workspace is given.
async function setup(page: Page, server: Server, role?: string) {
  const sent: {
    create?: CreateMCPServerRequest
    update?: UpdateMCPServerRequest
    createPreset?: CreateGlobalMCPServerRequest
    updatePreset?: UpdateGlobalMCPServerRequest
  } = {}
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = route.request().postDataBuffer() ?? Buffer.alloc(0)
    switch (url.split('/').pop()) {
      case 'GetMCPServer':
        return fulfillProto(route, GetMCPServerResponseSchema, { mcpServer: server })
      case 'ListMCPServers':
        return fulfillProto(route, ListMCPServersResponseSchema, { mcpServers: [server] })
      case 'CreateMCPServer':
        sent.create = fromBinary(CreateMCPServerRequestSchema, body)
        return fulfillProto(route, CreateMCPServerResponseSchema, { mcpServer: server })
      case 'UpdateMCPServer':
        sent.update = fromBinary(UpdateMCPServerRequestSchema, body)
        return fulfillProto(route, UpdateMCPServerResponseSchema, { mcpServer: server })
      case 'ListGlobalMCPServers':
        return fulfillProto(route, ListGlobalMCPServersResponseSchema, { mcpServers: [server] })
      case 'CreateGlobalMCPServer':
        sent.createPreset = fromBinary(CreateGlobalMCPServerRequestSchema, body)
        return fulfillProto(route, CreateGlobalMCPServerResponseSchema, { mcpServer: server })
      case 'UpdateGlobalMCPServer':
        sent.updatePreset = fromBinary(UpdateGlobalMCPServerRequestSchema, body)
        return fulfillProto(route, UpdateGlobalMCPServerResponseSchema, { mcpServer: server })
    }
    return false
  })
  if (role) {
    await page.route('**/api/agents.v1.AuthService/Me', (route) =>
      fulfillProto(route, MeResponseSchema, {
        user: { id: 'test-user-1', username: 'someone', role: 'user' },
      })
    )
    await page.route('**/api/agents.v1.WorkspaceService/ListWorkspaceMembers', (route) =>
      fulfillProto(route, ListWorkspaceMembersResponseSchema, {
        members: [{ workspaceId: 'default', userId: 'test-user-1', role }],
      })
    )
  }
  return sent
}

async function open(page: Page, path: string) {
  await page.goto(path)
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByLabel('Name', { exact: true }).waitFor()
}

const openEdit = (page: Page, id = 'notion') =>
  open(page, `/mcp-servers/${encodeURIComponent(id)}/edit`)
const retention = (page: Page) => page.getByLabel('Log retention in days')

async function save(page: Page) {
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('MCP server updated')).toBeVisible()
}

test('shows the gateway address with a copy button', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  // Servers from before the rule for IDs keep theirs.
  await setup(page, { ...notion, id: 'My.Notion' })
  await openEdit(page, 'My.Notion')

  const address = `${new URL(page.url()).origin}/api/workspaces/default/mcp-gateway/My.Notion`
  await expect(page.getByLabel('Gateway address', { exact: true })).toHaveValue(address)
  await page.getByRole('button', { name: 'Copy Gateway address' }).click()
  await expect(page.getByText('Gateway address copied')).toBeAttached()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(address)
  await save(page)
})

test('says why a server has no gateway address', async ({ page }) => {
  const address = page.getByLabel('Gateway address', { exact: true })

  await setup(page, { ...notion, transport: MCPServerTransport.MCP_SERVER_TRANSPORT_SSE })
  await openEdit(page)
  await expect(page.getByText(/No gateway address.*HTTP transport/)).toBeVisible()
  await expect(address).toHaveCount(0)

  await setup(page, { ...notion, id: 'a/b' })
  await openEdit(page, 'a/b')
  await expect(page.getByText(/No gateway address.*slash/)).toBeVisible()
  await expect(address).toHaveCount(0)
})

test('sets and clears how long the gateway keeps its log', async ({ page }) => {
  const set = await setup(page, notion)
  await openEdit(page)
  await expect(retention(page)).toHaveValue('')
  await expect(page.getByText('A change applies to later calls only.')).toBeVisible()
  await retention(page).fill('366')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Enter a whole number from 1 to 365')).toBeVisible()
  expect(set.update).toBeUndefined()
  await retention(page).fill('90')
  await save(page)
  expect(set.update?.mcpServer?.gatewayLogRetentionDays).toBe(90)

  const cleared = await setup(page, { ...notion, gatewayLogRetentionDays: 90 }, 'admin')
  await openEdit(page)
  await expect(retention(page)).toHaveValue('90')
  await retention(page).fill('')
  await save(page)
  expect(cleared.update?.mcpServer?.gatewayLogRetentionDays).toBe(0)

  // Without a change, the server is left to keep what it has.
  const untouched = await setup(page, { ...notion, gatewayLogRetentionDays: 90 })
  await openEdit(page)
  await save(page)
  expect(untouched.update?.mcpServer).toBeDefined()
  expect(untouched.update?.mcpServer?.gatewayLogRetentionDays).toBeUndefined()
})

test('a member sees the retention but cannot change it', async ({ page }) => {
  const sent = await setup(page, { ...notion, gatewayLogRetentionDays: 90 }, 'member')
  await openEdit(page)

  await expect(retention(page)).toHaveValue('90')
  await expect(page.getByText('Only owners and admins of the workspace can change it.')).toBeVisible()
  await expect(retention(page)).toBeDisabled()
  await page.getByLabel('Name', { exact: true }).fill('Renamed')
  await save(page)
  expect(sent.update?.mcpServer?.name).toBe('Renamed')
  expect(sent.update?.mcpServer?.gatewayLogRetentionDays).toBeUndefined()
})

test('the menu of a server leads owners and admins to its gateway log', async ({ page }) => {
  const openMenu = async () => {
    await page.goto('/mcp-servers')
    await page.getByRole('button', { name: 'Actions for Notion' }).click({ timeout: 20_000 })
    await expect(page.getByRole('menuitem', { name: 'Edit' })).toBeVisible()
  }
  const log = page.getByRole('menuitem', { name: 'Gateway log' })

  await setup(page, notion, 'member')
  await openMenu()
  await expect(log).toHaveCount(0)

  await setup(page, notion, 'owner')
  await openMenu()
  await log.click()
  await expect(page).toHaveURL(/\/mcp-gateway-log\?server=notion$/)
})

test('gives advice about keys and the timeout, and checks the ID of a new server', async ({ page }) => {
  const sent = await setup(page, notion)
  await open(page, '/mcp-servers/create')
  await expect(page.getByLabel('URL', { exact: true })).toHaveAccessibleDescription(
    /Everybody in the workspace can see it, so do not put a key in it/
  )
  const timeout = page.getByLabel('Timeout Seconds')
  await expect(timeout).toHaveAccessibleDescription(/MCP Gateway.*Empty sets no such limit/)
  await expect(timeout).not.toHaveAttribute('placeholder', '5')

  await page.getByLabel('ID', { exact: true }).fill('My.Server')
  await page.getByLabel('Name', { exact: true }).fill('Mine')
  await page.getByLabel('URL', { exact: true }).fill('https://example.com/mcp')
  await page.getByRole('button', { name: 'Create', exact: true }).click()
  await expect(page.getByText('Use 1 to 64 lower-case letters, digits and hyphens.')).toBeVisible()
  expect(sent.create).toBeUndefined()

  await page.getByLabel('ID', { exact: true }).fill('my-server-2')
  await page.getByRole('button', { name: 'Add header' }).click()
  await page.getByLabel('Header name').fill('X-API-Key')
  await page.getByLabel('Header value').fill('key')
  await page.getByRole('button', { name: 'Create', exact: true }).click()
  await expect(page.getByText('MCP server created')).toBeVisible()
  expect(sent.create?.mcpServer).toMatchObject({
    id: 'my-server-2',
    headers: { 'X-API-Key': 'key' },
  })
  expect(sent.create?.mcpServer?.gatewayLogRetentionDays).toBeUndefined()
})

test('checks the ID of a new global preset, and edits an old one', async ({ page }) => {
  const field = (placeholder: string) => page.getByPlaceholder(placeholder, { exact: true })
  const sent = await setup(page, {
    ...notion,
    id: 'My.Notion',
    headers: { 'X-API-Key': 'key' },
    toolFilter: ['search'],
    gatewayLogRetentionDays: 90,
  })
  await page.goto('/admin/global-mcp-servers')
  await field('linear').fill('My.Linear', { timeout: 20_000 })
  await field('Linear').fill('Mine')
  await field('https://mcp.linear.app/mcp').fill('https://example.com/mcp')
  await page.getByRole('button', { name: 'Create Preset' }).click()
  await expect(page.getByText(/lower-case letters, digits and hyphens/)).toBeVisible()
  expect(sent.createPreset).toBeUndefined()
  await field('linear').fill('my-linear')
  await page.getByRole('button', { name: 'Create Preset' }).click()
  await expect(page.getByText('Global MCP preset created')).toBeVisible()
  expect(sent.createPreset?.mcpServer?.id).toBe('my-linear')

  // What the form does not show is saved with the rest.
  await page.getByRole('button', { name: 'Edit Notion' }).click()
  await field('Linear').fill('Renamed')
  await page.getByRole('button', { name: 'Save Preset' }).click()
  await expect(page.getByText('Global MCP preset updated')).toBeVisible()
  expect(sent.updatePreset?.mcpServer).toMatchObject({
    id: 'My.Notion',
    name: 'Renamed',
    headers: { 'X-API-Key': 'key' },
    toolFilter: ['search'],
    gatewayLogRetentionDays: 90,
  })

  // Headers can hold keys, so they do not go to another address.
  await page.getByRole('button', { name: 'Edit Notion' }).click()
  const note = page.getByText(/deletes the headers of this preset \(X-API-Key\)/)
  await expect(note).toHaveCount(0)
  await field('https://mcp.linear.app/mcp').fill('https://other.example.com/mcp')
  await expect(note).toBeVisible()
  await page.getByRole('button', { name: 'Save Preset' }).click()
  await expect.poll(() => sent.updatePreset?.mcpServer?.url).toBe('https://other.example.com/mcp')
  expect(sent.updatePreset?.mcpServer?.headers).toEqual({})
  expect(sent.updatePreset?.mcpServer?.toolFilter).toEqual(['search'])
})
