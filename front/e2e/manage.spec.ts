import { expect, test, type Page } from '@playwright/test'
import {
  GetMCPServerOAuthStatusResponseSchema,
  ListAgentRuntimeStatusesResponseSchema,
  ListAgentsResponseSchema,
  ListMCPServersResponseSchema,
  ListModelProvidersResponseSchema,
  MCPOAuthConnectionState,
  AgentRuntimeState,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  AgentLifecycleStatus,
  AgentType,
  MCPServerAuthType,
} from '../src/gen/agents/v1/agent_pb'
import { ListMCPToolsResponseSchema } from '../src/gen/agents/v1/dashboard_pb'
import { ListNotifyGroupsResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

// Manage, the pages it leads to, and the lists that share one look.

async function setup(page: Page, path: string, role?: string) {
  await setupAuthenticatedConnectRoutes(
    page,
    async (route, url) => {
      const method = url.split('/').at(-1)
      switch (method) {
        case 'ListMCPServers':
          return fulfillProto(route, ListMCPServersResponseSchema, {
            mcpServers: [
              { id: 'github', name: 'GitHub', url: 'https://mcp.example/gh' },
              {
                id: 'grafana',
                name: 'Grafana',
                auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2 },
              },
            ],
          })
        case 'GetMCPServerOAuthStatus':
          return fulfillProto(route, GetMCPServerOAuthStatusResponseSchema, {
            status: {
              serverId: 'grafana',
              state:
                MCPOAuthConnectionState.MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED,
            },
          })
        case 'ListMCPTools':
          return fulfillProto(route, ListMCPToolsResponseSchema, {
            tools: [
              {
                name: 'create_issue',
                description: 'Open an issue',
                serverId: 'github',
                allowed: true,
              },
              { name: 'delete_repo', serverId: 'github', allowed: false },
            ],
            errors: { grafana: 'authorization required' },
          })
        case 'ListModelProviders':
          return fulfillProto(route, ListModelProvidersResponseSchema, {
            modelProviders: ['Anthropic', 'OpenAI', 'Local'].map((name) => ({
              name,
            })),
          })
        case 'ListNotifyGroups':
          return fulfillProto(route, ListNotifyGroupsResponseSchema, {})
        case 'ListAPITokens':
          return fulfillConnectError(route, 'permission_denied', 'owners only')
        case 'ListLinearApps':
          return fulfillConnectError(route, 'internal', 'storage is down')
        case 'ListAgents':
          return fulfillProto(route, ListAgentsResponseSchema, {
            agents: [
              {
                name: 'Researcher',
                agentId: 'researcher',
                description: 'Compares sources',
                type: AgentType.LLM,
                enableAgui: true,
              },
              { name: 'Writer', agentId: 'writer' },
              {
                name: 'Retired',
                agentId: 'retired',
                lifecycleStatus: AgentLifecycleStatus.DELETED,
              },
            ],
          })
        case 'ListAgentRuntimeStatuses':
          return fulfillProto(route, ListAgentRuntimeStatusesResponseSchema, {
            statuses: [
              {
                agentId: 'researcher',
                state: AgentRuntimeState.RUNNING,
                inFlight: 2,
              },
              { agentId: 'writer', state: AgentRuntimeState.FAILED },
            ],
          })
      }
      return false
    },
    { role }
  )
  await page.goto(path, { waitUntil: 'networkidle' })
}

const setting = (page: Page, name: string) =>
  page.getByRole('main').getByRole('link', { name: new RegExp(`^${name}`) })

test('Manage says how each setting stands', async ({ page }) => {
  await setup(page, '/manage')
  await expect(setting(page, 'MCP Servers')).toContainText('2 servers')
  await expect(setting(page, 'MCP Servers')).toContainText(
    '1 to sign in to again'
  )
  await expect(setting(page, 'Model Providers')).toContainText(
    'Anthropic, OpenAI and 1 more'
  )
  await expect(setting(page, 'Notify Groups')).toContainText('Not set up')
  // What could not be read claims nothing, and the page stays.
  await expect(setting(page, 'Linear')).toBeVisible()
  await expect(setting(page, 'Linear')).not.toContainText('Not set up')
  await expect(setting(page, 'API Tokens')).not.toContainText('Not set up')
  await expect(page).toHaveURL(/\/manage$/)
})

test('a search narrows Manage by name and by what a page is for', async ({
  page,
}) => {
  await setup(page, '/manage')
  const search = page.getByRole('textbox', { name: 'Search settings' })
  await search.fill('mem0')
  await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(1)
  await expect(setting(page, 'Memory')).toBeVisible()
  await search.fill('nothing like it')
  await expect(page.getByText('No settings match your search.')).toBeVisible()
})

test('only a global admin gets to the administration', async ({ page }) => {
  await setup(page, '/manage', 'user')
  await expect(setting(page, 'Profile')).toBeVisible()
  await expect(
    page.getByRole('heading', { name: 'Administration' })
  ).toHaveCount(0)
})

test('the pages that went lead to what replaced them', async ({ page }) => {
  await setup(page, '/integrations')
  await expect(page).toHaveURL(/\/mcp-servers$/)
  for (const old of [
    '/settings/appearance',
    '/settings/display',
    '/manage?tab=preferences',
  ]) {
    await page.goto(old)
    await expect(page).toHaveURL(/\/settings$/)
  }
  // Another tab of Manage was a part of what is one page now.
  await page.goto('/manage?tab=workspace')
  await expect(setting(page, 'Usage')).toBeVisible()
})

test('a preference holds at once', async ({ page }) => {
  await setup(page, '/settings')
  const theme = page.getByRole('group', { name: 'Theme' })
  await theme.getByRole('button', { name: 'Dark' }).click()
  await expect(page.locator('html')).toHaveClass(/dark/)
  await expect(theme.getByRole('button', { name: 'Dark' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  // The sidebar says where a page of Manage belongs.
  await expect(
    page.locator('[data-sidebar="footer"]').getByRole('link', { name: 'Manage' })
  ).toHaveAttribute('data-active', 'true')
})

test('MCP servers show what to sign in to, and the tools by server', async ({
  page,
}) => {
  await setup(page, '/mcp-servers')
  const grafana = page.getByRole('row').filter({ hasText: 'Grafana' })
  await expect(grafana).toContainText('Sign in again')
  await expect(
    grafana.getByRole('button', { name: 'Reconnect Grafana' })
  ).toBeEnabled()

  const tools = page.getByRole('list', { name: 'Tools by server' })
  await expect(tools).toContainText('Grafana did not list its tools')
  const github = tools.getByRole('button', { name: /^GitHub/ })
  await expect(github).toContainText('2 tools, 1 filtered out')
  await expect(tools.getByText('create_issue')).toHaveCount(0)
  await github.click()
  await expect(tools.getByText('create_issue')).toBeVisible()

  // A search opens what it found.
  await page.getByRole('textbox', { name: 'Search tools' }).fill('delete')
  await expect(tools.getByText('delete_repo')).toBeVisible()
  await expect(tools.getByText('create_issue')).toHaveCount(0)
})

test('agents say what they do, and can be narrowed by it', async ({ page }) => {
  await setup(page, '/agents')
  const agents = page.getByRole('list', { name: 'Agents' })
  const row = (name: string) =>
    agents
      .getByRole('listitem')
      .filter({ has: page.getByRole('heading', { name, exact: true }) })
  await expect(row('Researcher')).toContainText('Working on 2 runs')
  await expect(row('Writer')).toContainText('Failed')
  await expect(row('Retired')).toContainText('Deleted')
  await expect(
    row('Retired').getByRole('link', { name: 'Start chat' })
  ).toHaveCount(0)

  const states = page.getByRole('group', { name: 'State' })
  await states.getByRole('button', { name: 'Failed' }).click()
  await expect(agents.getByRole('listitem')).toHaveCount(1)
  await expect(row('Writer')).toBeVisible()
})

for (const path of ['/manage', '/agents', '/mcp-servers', '/settings']) {
  test(`${path} fits a phone`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 720 })
    await setup(page, path)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth - window.innerWidth
      )
    ).toBeLessThanOrEqual(0)
  })
}
