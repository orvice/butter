import { fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import { expect, test, type Page } from '@playwright/test'
import {
  MCPServerAuthType,
  MCPServerTransport,
  type MCPServerSchema,
} from '../src/gen/agents/v1/agent_pb'
import {
  GetMCPServerResponseSchema,
  ListMCPServersResponseSchema,
  UpdateMCPServerKeepingCredentialsRequestSchema,
  UpdateMCPServerKeepingCredentialsResponseSchema,
  UpdateMCPServerRequestSchema,
  UpdateMCPServerResponseSchema,
  type UpdateMCPServerKeepingCredentialsRequest,
  type UpdateMCPServerRequest,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
  type ConnectFixtureOptions,
} from './support/connect'

const finance = {
  id: 'finance',
  name: 'Finance',
  transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
  url: 'https://example.com/mcp',
  auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS },
}

const oauth2 = {
  clientId: 'client',
  clientSecret: '***',
  tokenUrl: 'https://issuer.example.com/token',
}
const withOAuth = {
  ...finance,
  auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2, oauth2 },
}

// openServer opens the page that edits mcpServer, which is as the API shows it,
// and returns what the page saves.
async function openServer(
  page: Page,
  mcpServer: MessageInitShape<typeof MCPServerSchema>,
  options?: ConnectFixtureOptions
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
    if (url.includes('MCPServerService/ListMCPServers')) {
      return fulfillProto(route, ListMCPServersResponseSchema, { mcpServers: [mcpServer] })
    }
    if (url.includes('/UpdateMCPServer')) {
      expect(body.includes('***'), 'the mask is never sent').toBe(false)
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
  }, options)
  await page.goto('/mcp-servers/finance/edit')
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByLabel('Name', { exact: true }).waitFor()
  return saved
}

const saveButton = (page: Page) => page.getByRole('button', { name: 'Save' })

async function save(page: Page) {
  await saveButton(page).click()
  await expect(page.getByText('MCP server updated')).toBeVisible()
}

const rename = (page: Page) => page.getByLabel('Name', { exact: true }).fill('Renamed')

// credential is what the form shows of a stored header or the client secret.
function credential(page: Page, name: string) {
  const group = page.getByRole('group', { name, exact: true })
  return {
    group,
    choice: (label: string) => group.getByRole('radio', { name: label }),
    value: group.getByLabel('New value'),
  }
}

test('selects the authentication type returned by the MCP server API', async ({ page }) => {
  await openServer(page, finance)

  await expect(page.getByRole('combobox', { name: 'Authentication' })).toHaveText('Static headers')
})

test('renaming a server keeps its headers', async ({ page }) => {
  const saved = await openServer(page, {
    ...finance,
    headers: { Authorization: '***', 'X-Team': '***' },
    toolFilter: ['search'],
    metadata: { team: 'finance' },
  })

  const { choice, value } = credential(page, 'Authorization')
  await expect(choice('Keep')).toBeChecked()
  await expect(value).toHaveCount(0)
  await rename(page)
  await save(page)

  expect(saved.update).toBeUndefined()
  expect(saved.keep?.keepHeaderKeys).toEqual(['Authorization', 'X-Team'])
  expect(saved.keep?.keepOauthClientSecret).toBe(false)
  expect(saved.keep?.mcpServer).toMatchObject({
    name: 'Renamed',
    headers: {},
    toolFilter: ['search'],
    metadata: { team: 'finance' },
  })
})

test('renaming a server with OAuth keeps its client secret and its headers', async ({ page }) => {
  const saved = await openServer(page, { ...withOAuth, headers: { 'X-Team': '***' } })

  await expect(credential(page, 'Client Secret').choice('Keep')).toBeChecked()
  await rename(page)
  await save(page)

  expect(saved.update).toBeUndefined()
  expect(saved.keep?.keepHeaderKeys).toEqual(['X-Team'])
  expect(saved.keep?.keepOauthClientSecret).toBe(true)
  expect(saved.keep?.mcpServer?.headers).toEqual({})
  expect(saved.keep?.mcpServer?.auth?.oauth2).toMatchObject({ ...oauth2, clientSecret: '' })
})

test('renaming a server keeps a client secret that is its only credential', async ({ page }) => {
  const saved = await openServer(page, withOAuth)
  await rename(page)
  await save(page)

  expect(saved.update).toBeUndefined()
  expect(saved.keep?.keepHeaderKeys).toEqual([])
  expect(saved.keep?.keepOauthClientSecret).toBe(true)
  expect(saved.keep?.mcpServer?.name).toBe('Renamed')
})

test('replaces, removes and adds single headers', async ({ page }) => {
  const saved = await openServer(page, {
    ...withOAuth,
    headers: { Authorization: '***', 'X-Team': '***', 'X-Old': '***' },
  })

  const team = credential(page, 'X-Team')
  await team.choice('Replace').check()
  await saveButton(page).click()
  await expect(team.group).toContainText('Enter a value.')
  await expect(team.value).toBeFocused()
  await team.value.fill('***')
  await expect(team.group).toContainText('Enter the value itself.')
  await team.value.fill('beta')

  const old = credential(page, 'X-Old')
  await old.choice('Remove').check()
  await expect(old.group).toContainText('Deleted when you save.')

  const names = page.getByLabel('Header name')
  await page.getByRole('button', { name: 'Add header' }).click()
  await names.fill('x-team')
  await page.getByLabel('Header value').fill('new')
  await saveButton(page).click()
  await expect(page.getByText('This header is listed twice.')).toBeVisible()
  expect(saved).toEqual({})
  await names.fill('X-New')
  await page.getByRole('button', { name: 'Add header' }).click() // left empty
  await save(page)

  expect(saved.update).toBeUndefined()
  expect(saved.keep?.keepHeaderKeys).toEqual(['Authorization'])
  expect(saved.keep?.keepOauthClientSecret).toBe(true)
  expect(saved.keep?.mcpServer?.headers).toEqual({ 'X-Team': 'beta', 'X-New': 'new' })
})

test('removes the only header', async ({ page }) => {
  const saved = await openServer(page, { ...finance, headers: { Authorization: '***' } })

  await credential(page, 'Authorization').choice('Remove').check()
  await save(page)

  expect(saved.keep).toBeUndefined()
  expect(saved.update?.mcpServer?.headers).toEqual({})
})

test('replaces or clears the client secret', async ({ page }) => {
  const secret = credential(page, 'Client Secret')

  const replaced = await openServer(page, withOAuth)
  await secret.choice('Replace').check()
  await secret.value.fill('new secret')
  await save(page)
  expect(replaced.keep).toBeUndefined()
  expect(replaced.update?.mcpServer?.auth?.oauth2?.clientSecret).toBe('new secret')

  const cleared = await openServer(page, withOAuth)
  await secret.choice('Clear').check()
  await save(page)
  expect(cleared.keep).toBeUndefined()
  expect(cleared.update?.mcpServer?.auth?.oauth2).toMatchObject({
    clientId: 'client',
    clientSecret: '',
  })

  // Headers stay, whatever happens to the secret.
  const both = await openServer(page, { ...withOAuth, headers: { 'X-Team': '***' } })
  await secret.choice('Clear').check()
  await save(page)
  expect(both.keep?.keepHeaderKeys).toEqual(['X-Team'])
  expect(both.keep?.keepOauthClientSecret).toBe(false)
})

test('says that other authentication deletes the client secret', async ({ page }) => {
  const saved = await openServer(page, withOAuth)
  const warning = page.getByText('Saving this deletes the stored client secret.')
  await expect(warning).toHaveCount(0)

  await page.getByRole('combobox', { name: 'Authentication' }).click()
  await page.getByRole('option', { name: 'None' }).click()
  await expect(warning).toBeVisible()
  await save(page)
  expect(saved.keep).toBeUndefined()
  expect(saved.update?.mcpServer?.auth?.oauth2).toBeUndefined()
})

test('a new address needs the credentials again', async ({ page }) => {
  const saved = await openServer(page, { ...withOAuth, headers: { Authorization: '***', 'X-Team': '***' } })
  const url = page.getByLabel('URL', { exact: true })
  const secret = credential(page, 'Client Secret')
  const header = credential(page, 'Authorization')

  // The path and the port that https has anyway do not matter.
  await url.fill('https://EXAMPLE.com:443/other')
  await expect(header.choice('Keep')).toBeChecked()

  await url.fill('https://example.com:8443/mcp')
  await expect(header.choice('Keep')).toBeDisabled()
  await expect(header.group).toContainText('only for the previous address. Enter it again')
  await expect(secret.group).toContainText('only for the previous address and OAuth URLs. Enter it again')
  await saveButton(page).click()
  await expect(header.group).toContainText('Enter a value.')
  await expect(secret.group).toContainText('Enter a value.')
  expect(saved).toEqual({})

  // Back at the old address, they can stay.
  await url.fill('https://example.com/mcp')
  await expect(header.choice('Keep')).toBeChecked()
  await expect(secret.choice('Keep')).toBeChecked()

  await url.fill('https://example.com:8443/mcp')
  await header.value.fill('Bearer new')
  await credential(page, 'X-Team').choice('Remove').check()
  await secret.value.fill('new secret')
  await save(page)
  expect(saved.keep).toBeUndefined()
  expect(saved.update?.mcpServer).toMatchObject({
    url: 'https://example.com:8443/mcp',
    headers: { Authorization: 'Bearer new' },
  })
  expect(saved.update?.mcpServer?.auth?.oauth2?.clientSecret).toBe('new secret')
})

test('a new value stays when the address goes back', async ({ page }) => {
  const saved = await openServer(page, { ...withOAuth, headers: { Authorization: '***' } })
  const header = credential(page, 'Authorization')
  const secret = credential(page, 'Client Secret')

  await page.getByLabel('URL', { exact: true }).fill('https://example.org/mcp')
  await header.value.fill('Bearer new')
  await page.getByLabel('URL', { exact: true }).fill(finance.url)
  await expect(header.choice('Replace')).toBeChecked()
  await expect(header.value).toHaveValue('Bearer new')

  await page.getByLabel('Token URL').fill('https://other.example.com/token')
  await secret.value.fill('new secret')
  await page.getByLabel('Token URL').fill(oauth2.tokenUrl)
  await expect(secret.choice('Replace')).toBeChecked()

  await save(page)
  expect(saved.keep).toBeUndefined()
  expect(saved.update?.mcpServer?.headers).toEqual({ Authorization: 'Bearer new' })
  expect(saved.update?.mcpServer?.auth?.oauth2?.clientSecret).toBe('new secret')
})

test('another client or OAuth endpoint needs the client secret again', async ({ page }) => {
  const saved = await openServer(page, { ...withOAuth, headers: { 'X-Team': '***' } })
  const secret = credential(page, 'Client Secret')

  for (const label of ['Authorization Server', 'Resource Metadata', 'Authorization URL', 'Token URL']) {
    const field = page.getByLabel(label, { exact: true })
    const before = await field.inputValue()
    await field.fill('https://other.example.com/x')
    await expect(secret.group, label).toContainText('previous address and OAuth URLs')
    await field.fill(before)
    await expect(secret.choice('Keep'), label).toBeChecked()
  }

  await page.getByLabel('Client ID').fill('another')
  await expect(secret.group).toContainText('belongs to the previous client ID')
  await expect(credential(page, 'X-Team').choice('Keep')).toBeChecked()
  await secret.value.fill('its secret')
  await save(page)
  expect(saved.keep?.keepHeaderKeys).toEqual(['X-Team'])
  expect(saved.keep?.keepOauthClientSecret).toBe(false)
  expect(saved.keep?.mcpServer?.auth?.oauth2).toMatchObject({
    clientId: 'another',
    clientSecret: 'its secret',
  })
})

test('opens the server as it is now, not as it was last time', async ({ page }) => {
  const server = { ...finance, headers: { 'X-Team': '***' } as Record<string, string> }
  const saved = await openServer(page, server)
  await save(page)
  await expect(page).toHaveURL(/\/mcp-servers$/)

  // Meanwhile somebody adds a header.
  server.headers = { ...server.headers, 'X-Later': '***' }
  await page.getByRole('button', { name: 'Actions for Finance' }).click()
  await page.getByRole('menuitem', { name: 'Edit' }).click()
  await expect(credential(page, 'X-Later').choice('Keep')).toBeChecked()
  await saveButton(page).click()
  await expect.poll(() => saved.keep?.keepHeaderKeys).toEqual(['X-Later', 'X-Team'])
})

test('waits for the server as saved when it is opened again at once', async ({ page }) => {
  const server = { ...finance }
  await openServer(page, server)
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route('**/api/agents.v1.MCPServerService/GetMCPServer', async (route) => {
    await held
    await route.fallback()
  })

  await rename(page)
  server.name = 'Renamed'
  await save(page)
  await page.getByRole('button', { name: 'Actions for Renamed' }).click()
  await page.getByRole('menuitem', { name: 'Edit' }).click()
  await expect(page.getByRole('heading', { name: 'Edit MCP Server' })).toBeVisible()
  answer()
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Renamed')
})

test('another workspace has another server of the same ID', async ({ page }) => {
  const server = { ...finance, headers: { 'X-Team': '***' } as Record<string, string> }
  const saved = await openServer(page, server, {
    workspaces: [
      { id: 'default', name: 'Default', slug: 'default' },
      { id: 'other', name: 'Other', slug: 'other' },
    ],
  })
  const address = page.getByLabel('Gateway address', { exact: true })
  await expect(address).toHaveValue(/\/workspaces\/default\/mcp-gateway\/finance$/)
  await rename(page)

  Object.assign(server, { name: 'Their finance', headers: { 'X-Theirs': '***' } })
  await page.getByRole('button', { name: /Default/ }).click()
  await page.getByRole('menuitem', { name: 'Other' }).click()
  await expect(address).toHaveValue(/\/workspaces\/other\/mcp-gateway\/finance$/)
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Their finance')
  await save(page)
  expect(saved.keep?.mcpServer?.name).toBe('Their finance')
  expect(saved.keep?.keepHeaderKeys).toEqual(['X-Theirs'])
})

test('asks for everything again when the stored values cannot be read', async ({ page }) => {
  const saved = await openServer(page, { ...finance, url: '' })

  await expect(page.getByText('The address and credentials cannot be read any more')).toBeVisible()
  await saveButton(page).click()
  await expect(page.getByText('Enter an address that starts with https://')).toBeVisible()
  expect(saved).toEqual({})
  await page.getByLabel('URL', { exact: true }).fill(finance.url)
  await save(page)
  expect(saved.update?.mcpServer?.url).toBe(finance.url)
})

test('shows no form for a server that cannot be loaded', async ({ page }) => {
  await setupAuthenticatedConnectRoutes(page, async (route, url) =>
    url.includes('MCPServerService/GetMCPServer')
      ? fulfillConnectError(route, 'not_found', 'no such server')
      : false
  )
  await page.goto('/mcp-servers/finance/edit')

  await expect(page.getByRole('main').getByText('no such server')).toBeVisible({ timeout: 20_000 })
  await expect(page.getByRole('button', { name: 'Save' })).toHaveCount(0)
})
