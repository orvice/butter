import { fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import { expect, test, type Page } from '@playwright/test'
import {
  MCPServerAuthType,
  MCPServerTransport,
  type MCPServerSchema,
} from '../src/gen/agents/v1/agent_pb'
import {
  DisconnectMCPServerOAuthResponseSchema,
  GetMCPServerOAuthStatusResponseSchema,
  ListMCPServersResponseSchema,
  MCPOAuthConnectionState,
  StartMCPServerOAuthRequestSchema,
  StartMCPServerOAuthResponseSchema,
  type StartMCPServerOAuthRequest,
} from '../src/gen/agents/v1/agent_service_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

const notion: MessageInitShape<typeof MCPServerSchema> = {
  id: 'notion',
  name: 'Notion',
  transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
  url: 'https://mcp.notion.com/mcp',
  auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2 },
}

const authorize = 'https://notion.example.com/authorize?state=abc'

// setup holds the answers of the OAuth calls until the menu has closed: a real
// server registers a client first, and is never faster than the menu.
async function setup(page: Page, fail = false) {
  const sent: { start?: StartMCPServerOAuthRequest } = {}
  const closed = () => page.getByRole('menu').waitFor({ state: 'detached' })
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    switch (url.split('/').pop()) {
      case 'ListMCPServers':
        return fulfillProto(route, ListMCPServersResponseSchema, { mcpServers: [notion] })
      case 'GetMCPServerOAuthStatus':
        return fulfillProto(route, GetMCPServerOAuthStatusResponseSchema, {
          status: {
            serverId: 'notion',
            state: MCPOAuthConnectionState.MCPO_AUTH_CONNECTION_STATE_DISCONNECTED,
          },
        })
      case 'StartMCPServerOAuth':
        sent.start = fromBinary(
          StartMCPServerOAuthRequestSchema,
          route.request().postDataBuffer() ?? Buffer.alloc(0)
        )
        await closed()
        if (fail) {
          await route.fulfill({
            status: 400,
            contentType: 'application/json',
            body: JSON.stringify({ code: 'failed_precondition', message: 'no public address' }),
          })
          return true
        }
        return fulfillProto(route, StartMCPServerOAuthResponseSchema, {
          authorizationUrl: authorize,
          flowId: 'flow',
        })
      case 'DisconnectMCPServerOAuth':
        await closed()
        return fulfillProto(route, DisconnectMCPServerOAuthResponseSchema, {
          status: { serverId: 'notion' },
        })
    }
    return false
  })
  await page.route('https://notion.example.com/**', (route) =>
    route.fulfill({ contentType: 'text/html', body: 'Notion sign-in' })
  )
  await page.goto('/mcp-servers')
  await page.getByRole('button', { name: 'Actions for Notion' }).click()
  return sent
}

test('Connect OAuth opens the sign-in page after the menu has closed', async ({ page }) => {
  const sent = await setup(page)
  const origin = new URL(page.url()).origin
  await page.getByRole('menuitem', { name: 'Connect OAuth', exact: true }).click()
  await page.waitForURL(authorize, { timeout: 5000 })
  expect(sent.start).toMatchObject({ serverId: 'notion', returnUrl: `${origin}/mcp-servers` })
})

test('tells once why the connection could not start', async ({ page }) => {
  await setup(page, true)
  await page.getByRole('menuitem', { name: 'Connect OAuth', exact: true }).click()
  await expect(page.getByText('no public address')).toHaveCount(1)
})

test('Disconnect OAuth says that it is done after the menu has closed', async ({ page }) => {
  await setup(page)
  await page.getByRole('menuitem', { name: 'Disconnect OAuth' }).click()
  await expect(page.getByText('OAuth connection disconnected')).toBeVisible()
})
