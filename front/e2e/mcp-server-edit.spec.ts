import { fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import { expect, test, type Page } from '@playwright/test'
import {
  MCPServerAuthType,
  MCPServerTransport,
  type MCPServerSchema,
} from '../src/gen/agents/v1/agent_pb'
import {
  GetMCPServerResponseSchema,
  UpdateMCPServerKeepingCredentialsRequestSchema,
  UpdateMCPServerKeepingCredentialsResponseSchema,
  UpdateMCPServerRequestSchema,
  UpdateMCPServerResponseSchema,
  type UpdateMCPServerKeepingCredentialsRequest,
  type UpdateMCPServerRequest,
} from '../src/gen/agents/v1/agent_service_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

const finance = {
  id: 'finance',
  name: 'Finance',
  transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
  url: 'https://example.com/mcp',
  auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS },
}

// openServer opens the page that edits mcpServer, and returns what it saves.
async function openServer(
  page: Page,
  mcpServer: MessageInitShape<typeof MCPServerSchema>
) {
  const saved: {
    update?: UpdateMCPServerRequest
    keep?: UpdateMCPServerKeepingCredentialsRequest
  } = {}
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = route.request().postDataBuffer() ?? Buffer.alloc(0)
    if (url.includes('MCPServerService/GetMCPServer')) {
      return fulfillProto(route, GetMCPServerResponseSchema, { mcpServer })
    }
    if (url.endsWith('/UpdateMCPServer')) {
      saved.update = fromBinary(UpdateMCPServerRequestSchema, body)
      return fulfillProto(route, UpdateMCPServerResponseSchema, { mcpServer })
    }
    if (url.endsWith('/UpdateMCPServerKeepingCredentials')) {
      saved.keep = fromBinary(UpdateMCPServerKeepingCredentialsRequestSchema, body)
      return fulfillProto(route, UpdateMCPServerKeepingCredentialsResponseSchema, { mcpServer })
    }
    return false
  })
  await page.goto('/mcp-servers/finance/edit')
  return saved
}

async function save(page: Page) {
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('MCP server updated')).toBeVisible()
}

test('selects the authentication type returned by the MCP server API', async ({ page }) => {
  await openServer(page, finance)

  await expect(page.getByRole('combobox', { name: 'Authentication' })).toHaveText('Static headers')
})

// What the server returns of an installed preset.
const preset = { metadata: { 'butter.global_mcp_preset_id': 'finance' } }

test('keeps the hidden headers of an installed preset', async ({ page }) => {
  const saved = await openServer(page, {
    ...finance,
    ...preset,
    headers: { Authorization: '***', 'X-Team': '***', 'X-Old': '***' },
  })

  await page.getByLabel('Name', { exact: true }).fill('Renamed')
  const header = (name: string) =>
    page.locator('div.flex').filter({ has: page.locator(`input[value="${name}"]`) }).last()
  await expect(header('Authorization').getByPlaceholder('Leave empty to keep it')).toHaveValue('')
  await header('X-Team').getByPlaceholder('Leave empty to keep it').fill('beta')
  await header('X-Old').getByRole('button', { name: 'Remove header' }).click()
  await save(page)

  expect(saved.update).toBeUndefined()
  expect(saved.keep?.keepHeaderKeys).toEqual(['Authorization'])
  expect(saved.keep?.keepOauthClientSecret).toBe(false)
  expect(saved.keep?.mcpServer?.name).toBe('Renamed')
  expect(saved.keep?.mcpServer?.headers).toEqual({ 'X-Team': 'beta' })
  expect(saved.keep?.mcpServer?.metadata).toEqual(preset.metadata)
})

test('keeps the hidden client secret of an installed preset, and its headers', async ({ page }) => {
  const oauth = {
    ...finance,
    ...preset,
    headers: { 'X-Team': '***' },
    auth: {
      type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2,
      oauth2: { clientId: 'client', clientSecret: '' },
    },
    toolFilter: ['search'],
  }
  const saved = await openServer(page, oauth)
  await expect(page.getByLabel('Client Secret')).toHaveAttribute('placeholder', /Leave empty to keep it/)
  await page.getByLabel('Name', { exact: true }).fill('Renamed')
  await save(page)

  expect(saved.keep?.keepHeaderKeys).toEqual(['X-Team'])
  expect(saved.keep?.keepOauthClientSecret).toBe(true)
  expect(saved.keep?.mcpServer?.headers).toEqual({})
  expect(saved.keep?.mcpServer?.toolFilter).toEqual(['search'])
})

test('a client secret that is not kept is not said to be', async ({ page }) => {
  const oauth = {
    ...finance,
    ...preset,
    auth: {
      type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2,
      oauth2: { clientId: 'client', clientSecret: '' },
    },
  }
  const secret = page.getByLabel('Client Secret')

  const removed = await openServer(page, oauth)
  await page.getByText('Remove the stored secret').click()
  await expect(secret).not.toHaveAttribute('placeholder', /keep/)
  await save(page)
  expect(removed.keep).toBeUndefined()
  expect(removed.update?.mcpServer?.auth?.oauth2?.clientSecret).toBe('')

  // A new secret takes its place.
  const replaced = await openServer(page, oauth)
  await secret.fill('new secret')
  await save(page)
  expect(replaced.keep).toBeUndefined()
  expect(replaced.update?.mcpServer?.auth?.oauth2?.clientSecret).toBe('new secret')

  const kept = await openServer(page, oauth)
  await save(page)
  expect(kept.keep?.keepOauthClientSecret).toBe(true)
  expect(kept.keep?.keepHeaderKeys).toEqual([])

  // A new client has a secret of its own, or none.
  const changed = await openServer(page, oauth)
  await page.getByLabel('Client ID').fill('another')
  await expect(secret).not.toHaveAttribute('placeholder', /keep/)
  await expect(page.getByText('Remove the stored secret')).toHaveCount(0)
  await save(page)
  expect(changed.keep).toBeUndefined()
  expect(changed.update?.mcpServer?.auth?.oauth2?.clientId).toBe('another')
})

test('saves the headers of an ordinary server as they are shown', async ({ page }) => {
  const saved = await openServer(page, { ...finance, headers: { Authorization: 'Bearer token' } })

  await page.getByLabel('Name', { exact: true }).fill('Renamed')
  await save(page)

  expect(saved.keep).toBeUndefined()
  expect(saved.update?.mcpServer?.headers).toEqual({ Authorization: 'Bearer token' })

  // Headers go along with every authentication.
  const oauth = await openServer(page, {
    ...finance,
    headers: { 'X-Team': 'alpha' },
    auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2, oauth2: { clientId: 'client' } },
  })
  await expect(page.locator('input[value="X-Team"]')).toBeVisible()
  await page.getByLabel('Name', { exact: true }).fill('Renamed')
  await save(page)
  expect(oauth.update?.mcpServer?.headers).toEqual({ 'X-Team': 'alpha' })
})
