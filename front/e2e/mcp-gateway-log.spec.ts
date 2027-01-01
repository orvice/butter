import { fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import {
  timestampDate,
  timestampFromDate,
  type Timestamp,
} from '@bufbuild/protobuf/wkt'
import { expect, test, type Page } from '@playwright/test'
import { MCPServerTransport } from '../src/gen/agents/v1/agent_pb'
import { ListMCPServersResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import { MeResponseSchema } from '../src/gen/agents/v1/auth_pb'
import * as gateway from '../src/gen/agents/v1/mcp_gateway_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

const Result = gateway.MCPGatewayCallResult
type Call = MessageInitShape<typeof gateway.MCPGatewayCallSchema>

const iso = (time: Timestamp | undefined) =>
  time && timestampDate(time).toISOString()

function call(id: string, overrides: Call = {}): Call {
  return {
    id,
    startedAt: timestampFromDate(new Date('2026-12-01T10:00:00Z')),
    expiresAt: timestampFromDate(new Date('2026-12-31T10:00:00Z')),
    durationMs: 120n,
    keyId: 'k1',
    keyName: 'Laptop',
    serverId: 'notion',
    method: 'tools/call',
    tool: `tool-${id}`,
    result: Result.MCP_GATEWAY_CALL_RESULT_SUCCESS,
    ...overrides,
  }
}

interface Options {
  // The calls by page; the token of a page is its index.
  pages?: Call[][]
  path?: string
  // The caller's role in the workspace; a global admin if absent.
  role?: string
  // Whether that role cannot be loaded.
  roleFails?: boolean
}

async function setup(page: Page, options: Options = {}) {
  const state = {
    pages: options.pages ?? [[call('a')]],
    requests: [] as Array<Record<string, unknown>>,
    fails: false,
    roleFails: options.roleFails ?? false,
    // Holds the calls back until it resolves.
    hold: Promise.resolve(),
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('MCPServerService/ListMCPServers')) {
      return fulfillProto(route, ListMCPServersResponseSchema, {
        mcpServers: [
          {
            id: 'notion',
            name: 'Notion',
            transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
          },
        ],
      })
    }
    if (url.includes('MCPGatewayService/ListMCPGatewayKeys')) {
      return fulfillProto(route, gateway.ListMCPGatewayKeysResponseSchema, {
        keys: [
          { id: 'k1', name: 'Laptop', prefix: 'mcpgw_lap' },
          { id: 'k2', name: 'Desktop', prefix: 'mcpgw_des' },
        ],
      })
    }
    if (url.includes('MCPGatewayService/ListMCPGatewayCalls')) {
      const req = fromBinary(
        gateway.ListMCPGatewayCallsRequestSchema,
        // A request without filters has no body.
        route.request().postDataBuffer() ?? new Uint8Array()
      )
      state.requests.push({
        key: req.keyId,
        server: req.serverId,
        tool: req.tool,
        result: req.result,
        from: iso(req.from),
        to: iso(req.to),
        page: req.pageToken,
      })
      await state.hold
      if (state.fails) {
        return fulfillConnectError(route, 'unavailable', 'the log is away')
      }
      const index = Number(req.pageToken || 0)
      return fulfillProto(route, gateway.ListMCPGatewayCallsResponseSchema, {
        calls: state.pages[index],
        nextPageToken: index + 1 < state.pages.length ? String(index + 1) : '',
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
        state.roleFails
          ? fulfillConnectError(route, 'unavailable', 'no members')
          : fulfillProto(route, ListWorkspaceMembersResponseSchema, {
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
  await page.goto(options.path ?? '/mcp-gateway-log')
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByRole('heading', { level: 1 }).waitFor()
  return state
}

const NONE = {
  key: '',
  server: '',
  tool: '',
  result: 0,
  from: undefined,
  to: undefined,
  page: '',
}
const row = (page: Page, text: string) =>
  page.getByRole('row').filter({ hasText: text })
const filters = (page: Page) => page.getByRole('search')
const apply = (page: Page) =>
  filters(page).getByRole('button', { name: 'Apply' }).click()
const nextPage = (page: Page) => page.getByRole('button', { name: 'Next page' })

async function select(page: Page, filter: string, option: string) {
  await filters(page).getByRole('combobox', { name: filter }).click()
  await page.getByRole('option', { name: option }).click()
}

test('a link opens a filtered log', async ({ page }) => {
  const from = '2026-12-01T00:00:20.000Z'
  const to = '2026-12-02T00:00:00.000Z'
  const state = await setup(page, {
    path: `/mcp-gateway-log?key=k2&server=gone&tool=search&result=denied&from=${from}&to=${to}`,
  })
  await expect(row(page, 'tool-a')).toBeVisible()
  const sent = {
    key: 'k2',
    server: 'gone',
    tool: 'search',
    result: Result.MCP_GATEWAY_CALL_RESULT_DENIED,
    from,
    to,
    page: '',
  }
  expect(state.requests.at(-1)).toEqual(sent)

  const form = filters(page)
  await expect(form.getByRole('combobox', { name: 'Key' })).toContainText(
    'Desktop'
  )
  // The records outlive the server.
  await expect(form.getByRole('combobox', { name: 'Server' })).toHaveText(
    'gone'
  )
  await expect(form.getByLabel('Tool')).toHaveValue('search')
  await expect(form.getByRole('combobox', { name: 'Result' })).toHaveText(
    'Denied'
  )
  await expect(form.getByLabel('From')).not.toHaveValue('')

  // Applying something else keeps the times to the second.
  await form.getByLabel('Tool').fill('fetch')
  await apply(page)
  await expect(page).toHaveURL(/tool=fetch/)
  await expect
    .poll(() => state.requests.at(-1))
    .toEqual({
      ...sent,
      tool: 'fetch',
    })

  await form.getByRole('button', { name: 'Clear' }).click()
  await expect(page).toHaveURL(/\/mcp-gateway-log$/)
  await expect.poll(() => state.requests.at(-1)).toEqual(NONE)
  await expect(form.getByLabel('Tool')).toHaveValue('')
})

test('keeps the filter by a server that is gone', async ({ page }) => {
  const state = await setup(page, {
    pages: [[call('a', { serverId: 'gone-server' })]],
  })
  await row(page, 'tool-a').getByRole('button').click()
  await page.getByRole('link', { name: 'Filter by server' }).click()
  await expect(page).toHaveURL(/server=gone-server/)
  const server = filters(page).getByRole('combobox', { name: 'Server' })
  await expect(server).toHaveText('gone-server')
  await filters(page).getByLabel('Tool').fill('abc')
  await apply(page)
  await expect
    .poll(() => state.requests.at(-1))
    .toEqual({ ...NONE, server: 'gone-server', tool: 'abc' })

  // The back button brings it back too.
  await filters(page).getByRole('button', { name: 'Clear' }).click()
  await expect(server).toHaveText('All servers')
  await page.goBack()
  await expect(filters(page).getByLabel('Tool')).toHaveValue('abc')
  await expect(server).toHaveText('gone-server')
})

test('takes a year of four digits', async ({ page }) => {
  const state = await setup(page)
  // Without a separator after the year, as on a number pad.
  await filters(page).getByLabel('From').focus()
  await page.keyboard.type('120120261010AM')
  await expect(filters(page).getByLabel('From')).toHaveValue('2026-12-01T10:10')
  await filters(page).getByLabel('Before').focus()
  await page.keyboard.type('120220261010AM')
  await apply(page)
  await expect
    .poll(() => state.requests.at(-1))
    .toEqual({
      ...NONE,
      from: new Date('2026-12-01T10:10').toISOString(),
      to: new Date('2026-12-02T10:10').toISOString(),
    })
})

test('ignores filters that make no sense', async ({ page }) => {
  const state = await setup(page, {
    path: '/mcp-gateway-log?result=constructor&from=yesterday&tool=42',
  })
  await expect(row(page, 'tool-a')).toBeVisible()
  expect(state.requests.at(-1)).toEqual({ ...NONE, tool: '42' })
})

test('filters by each field', async ({ page }) => {
  const state = await setup(page)
  await expect(row(page, 'tool-a')).toBeVisible()
  await select(page, 'Key', 'Desktop (mcpgw_des…)')
  await select(page, 'Server', 'Notion')
  await select(page, 'Result', 'Upstream failure')
  await filters(page).getByLabel('Tool').fill(' search ')
  await filters(page).getByLabel('From').fill('2026-12-01T08:00')
  await filters(page).getByLabel('Before').fill('2026-12-01T09:30')
  // Nothing is asked for before the filters are applied.
  expect(state.requests).toHaveLength(1)
  await apply(page)
  await expect
    .poll(() => state.requests.at(-1))
    .toEqual({
      key: 'k2',
      server: 'notion',
      tool: 'search',
      result: Result.MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE,
      from: new Date('2026-12-01T08:00').toISOString(),
      to: new Date('2026-12-01T09:30').toISOString(),
      page: '',
    })
  // The address alone brings the same calls back.
  await page.reload()
  await expect(row(page, 'tool-a')).toBeVisible()
  expect(state.requests.at(-1)).toEqual(state.requests.at(-2))
})

test('pages through the log, and starts over with other filters', async ({
  page,
}) => {
  const state = await setup(page, {
    pages: [[call('a')], [call('b')], [call('c')]],
  })
  const previous = page.getByRole('button', { name: 'Previous page' })
  await expect(row(page, 'tool-a')).toBeVisible()
  await expect(previous).toBeDisabled()
  await nextPage(page).click()
  await expect(row(page, 'tool-b')).toBeVisible()
  await nextPage(page).click()
  await expect(row(page, 'tool-c')).toBeVisible()
  await expect(page.getByText('Page 3')).toBeVisible()
  await expect(nextPage(page)).toBeDisabled()
  expect(state.requests.map((request) => request.page)).toEqual(['', '1', '2'])
  await previous.click()
  await expect(row(page, 'tool-b')).toBeVisible()

  await select(page, 'Result', 'Success')
  await apply(page)
  await expect(page.getByText('Page 1')).toBeVisible()
  await expect(row(page, 'tool-a')).toBeVisible()
  expect(state.requests.at(-1)).toEqual({
    ...NONE,
    result: Result.MCP_GATEWAY_CALL_RESULT_SUCCESS,
  })

  // So does the back button, which brings the earlier filters back too.
  await nextPage(page).click()
  await expect(row(page, 'tool-b')).toBeVisible()
  await page.goBack()
  await expect(page.getByText('Page 1')).toBeVisible()
  await expect(
    filters(page).getByRole('combobox', { name: 'Result' })
  ).toHaveText('All results')
})

test('loading, no calls and a failure look different', async ({ page }) => {
  const state = await setup(page, { pages: [[]] })
  const loading = page.getByText('Loading the log…')
  const none = page.getByText('No calls on record')
  const failure = page.getByText('The log could not be loaded')
  await expect(none).toBeVisible()
  await expect(loading).toHaveCount(0)
  await expect(failure).toHaveCount(0)

  let release = () => {}
  state.hold = new Promise((resolve) => (release = resolve))
  await filters(page).getByLabel('Tool').fill('search')
  await apply(page)
  await expect(loading).toBeAttached()
  await expect(none).toHaveCount(0)
  await expect(failure).toHaveCount(0)
  release()
  await expect(page.getByText('No calls match these filters')).toBeVisible()
  await expect(loading).toHaveCount(0)

  state.fails = true
  await filters(page).getByLabel('Tool').fill('fetch')
  await apply(page)
  await expect(failure).toBeVisible()
  await expect(page.getByRole('alert')).toContainText('the log is away')
  await expect(loading).toHaveCount(0)
  await expect(page.getByText(/^No calls/)).toHaveCount(0)

  state.fails = false
  state.pages = [[call('a')]]
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(row(page, 'tool-a')).toBeVisible()
  await expect(failure).toHaveCount(0)
})

test('a row opens to its redacted arguments', async ({ page }) => {
  await setup(page, {
    pages: [
      [
        call('a', {
          arguments: '{"id":12345678901234567890,"token":"***"',
          argumentsSize: 12345n,
          argumentsTruncated: true,
          result: Result.MCP_GATEWAY_CALL_RESULT_TOOL_ERROR,
          errorCode: 'tool_error',
          durationMs: 2500n,
        }),
        call('b', { arguments: '{"q":1}', argumentsSize: 7n }),
        call('c', { method: 'tools/list', tool: '' }),
      ],
    ],
  })
  const first = row(page, 'tool-a').first()
  await expect(first).toContainText('Tool error')
  await expect(first).toContainText('2.5 s')
  const toggle = first.getByRole('button')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  const details = page.getByRole('row').filter({ hasText: 'Error code' })
  await expect(details).toContainText(
    '{"id":12345678901234567890,"token":"***"'
  )
  await expect(details).toContainText('Originally 12,345 bytes')
  await expect(details).toContainText('only the beginning is kept')
  await toggle.click()
  await expect(details).toHaveCount(0)

  await row(page, 'tool-b').getByRole('button').click()
  await expect(details).toContainText('Originally 7 bytes')
  await expect(details).not.toContainText('only the beginning is kept')
  await row(page, 'tool-b').first().getByRole('button').click()

  await row(page, 'tools/list').getByRole('button').click()
  await expect(details).toContainText('None on record')
  await details.getByRole('link', { name: 'Filter by server' }).click()
  await expect(page).toHaveURL(/server=notion/)
})

test('a key links to its own calls', async ({ page }) => {
  const state = await setup(page, { path: '/mcp-gateway-keys' })
  await page.getByRole('button', { name: 'Actions for Desktop' }).click()
  await page.getByRole('menuitem', { name: 'View log' }).click()
  await expect(page).toHaveURL(/\/mcp-gateway-log\?key=k2$/)
  await expect(row(page, 'tool-a')).toBeVisible()
  expect(state.requests).toEqual([{ ...NONE, key: 'k2' }])
})

test('Manage leads to the keys and to the log', async ({ page }) => {
  await setup(page, { path: '/manage' })
  await expect(
    page.getByRole('link', { name: /^MCP Gateway keys/ })
  ).toHaveAttribute('href', '/mcp-gateway-keys')
  await page.getByRole('link', { name: /^MCP Gateway log/ }).click()
  await expect(row(page, 'tool-a')).toBeVisible()
})

test('a member is told why the log stays closed', async ({ page }) => {
  const state = await setup(page, { role: 'member' })
  await expect(
    page.getByText('Only owners and admins can read this log')
  ).toBeVisible()
  await expect(filters(page)).toHaveCount(0)
  expect(state.requests).toEqual([])
})

test('a role that cannot be loaded does not look like a refusal', async ({
  page,
}) => {
  const state = await setup(page, { role: 'owner', roleFails: true })
  await expect(page.getByRole('alert')).toContainText('no members')
  await expect(page.getByText('Only owners and admins')).toHaveCount(0)
  expect(state.requests).toEqual([])

  state.roleFails = false
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(row(page, 'tool-a')).toBeVisible()
})

for (const role of ['owner', 'admin']) {
  test(`a workspace ${role} reads the log`, async ({ page }) => {
    await setup(page, { role })
    await expect(row(page, 'tool-a')).toBeVisible()
  })
}

test('fits a phone, whatever a client called', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 })
  await setup(page, {
    pages: [
      [
        call('a', {
          tool: 'segment'.repeat(40),
          arguments: 'x'.repeat(4096),
          argumentsSize: 4096n,
          result: Result.MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE,
        }),
      ],
    ],
  })
  await row(page, 'segment').getByRole('button').click()
  await expect(page.getByText('Originally 4,096 bytes')).toBeVisible()
  const overflow = await page.evaluate(() => {
    const table = document.querySelector('[data-slot=table-container]')!
    return {
      page: document.documentElement.scrollWidth - window.innerWidth,
      table: table.scrollWidth - table.clientWidth,
    }
  })
  expect(overflow.page).toBeLessThanOrEqual(0)
  expect(overflow.table).toBeLessThanOrEqual(0)
})
