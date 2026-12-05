import { expect, test, type Page, type Route } from '@playwright/test'
import { create, fromBinary } from '@bufbuild/protobuf'
import {
  GetAgentResponseSchema,
  GetMCPServerResponseSchema,
  ListModelProvidersResponseSchema,
  UpdateAgentRequestSchema,
  UpdateAgentResponseSchema,
  UpdateMCPServerRequestSchema,
  UpdateMCPServerResponseSchema,
  type UpdateAgentRequest,
  type UpdateMCPServerRequest,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  AgentSchema,
  AgentType,
  MCPServerTransport,
  ModelProviderSchema,
  type Agent,
} from '../src/gen/agents/v1/agent_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

function decodeRequest<T extends Parameters<typeof fromBinary>[0]>(schema: T, route: Route) {
  return fromBinary(schema, route.request().postDataBuffer() ?? Buffer.alloc(0))
}

function llmAgent(config: { mcpCodeMode?: boolean; mcpToolSearch?: boolean }): Agent {
  return create(AgentSchema, {
    name: 'search-agent',
    agentId: 'search-agent',
    description: 'Tool search test agent',
    type: AgentType.LLM,
    config: { model: 'gpt-4o', instruction: 'Be concise.', ...config },
  })
}

async function setupAgentEdit(page: Page, seed: Agent) {
  let submitted: UpdateAgentRequest | undefined
  let resolveSaved!: () => void
  const saved = new Promise<void>((resolve) => {
    resolveSaved = resolve
  })

  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('AgentService/GetAgent')) {
      return fulfillProto(route, GetAgentResponseSchema, { agent: seed })
    }
    if (url.includes('ModelProviderService/ListModelProviders')) {
      return fulfillProto(route, ListModelProvidersResponseSchema, {
        modelProviders: [
          create(ModelProviderSchema, { name: 'openai', type: 'openai', models: [{ name: 'gpt-4o', alias: '4o' }] }),
        ],
      })
    }
    if (url.includes('AgentService/UpdateAgent')) {
      submitted = decodeRequest(UpdateAgentRequestSchema, route)
      await fulfillProto(route, UpdateAgentResponseSchema, { agent: submitted.agent ?? seed })
      resolveSaved()
      return true
    }
    return false
  })

  return { saved, submitted: () => submitted }
}

test('turns Tool Search on from the agent form and saves it', async ({ page }) => {
  const ctx = await setupAgentEdit(page, llmAgent({}))
  await page.goto('/agents/search-agent/edit')

  const toolSearch = page.getByRole('switch', { name: 'Tool Search' })
  await expect(toolSearch).not.toBeChecked()
  await toolSearch.click()
  await expect(toolSearch).toBeChecked()

  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await ctx.saved

  const config = ctx.submitted()?.agent?.config
  expect(config?.mcpToolSearch).toBe(true)
  expect(config?.mcpCodeMode).toBe(false)
})

test('Tool Search and Code Mode switch each other off', async ({ page }) => {
  const ctx = await setupAgentEdit(page, llmAgent({ mcpCodeMode: true }))
  await page.goto('/agents/search-agent/edit')

  const codeMode = page.getByRole('switch', { name: 'Code Mode' })
  const toolSearch = page.getByRole('switch', { name: 'Tool Search' })
  await expect(codeMode).toBeChecked()
  await expect(toolSearch).not.toBeChecked()

  await toolSearch.click()
  await expect(toolSearch).toBeChecked()
  await expect(codeMode).not.toBeChecked()

  await codeMode.click()
  await expect(codeMode).toBeChecked()
  await expect(toolSearch).not.toBeChecked()

  await toolSearch.click()
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await ctx.saved
  const config = ctx.submitted()?.agent?.config
  expect(config?.mcpToolSearch).toBe(true)
  expect(config?.mcpCodeMode).toBe(false)
})

test('shows a saved Tool Search setting and turns it off again', async ({ page }) => {
  const ctx = await setupAgentEdit(page, llmAgent({ mcpToolSearch: true }))
  await page.goto('/agents/search-agent/edit')

  const toolSearch = page.getByRole('switch', { name: 'Tool Search' })
  await expect(toolSearch).toBeChecked()
  await toolSearch.click()
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await ctx.saved

  expect(ctx.submitted()?.agent?.config?.mcpToolSearch).toBe(false)
})

async function setupMCPServerEdit(page: Page, eagerTools: string[]) {
  let submitted: UpdateMCPServerRequest | undefined
  let resolveSaved!: () => void
  const saved = new Promise<void>((resolve) => {
    resolveSaved = resolve
  })
  const server = {
    id: 'docs',
    name: 'Docs',
    transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
    url: 'https://example.com/mcp',
    toolFilter: ['search', 'read_page', 'list_pages'],
    eagerTools,
  }

  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('MCPServerService/GetMCPServer')) {
      return fulfillProto(route, GetMCPServerResponseSchema, { mcpServer: server })
    }
    if (url.includes('MCPServerService/UpdateMCPServer')) {
      submitted = decodeRequest(UpdateMCPServerRequestSchema, route)
      await fulfillProto(route, UpdateMCPServerResponseSchema, { mcpServer: submitted.mcpServer ?? server })
      resolveSaved()
      return true
    }
    return false
  })

  return { saved, submitted: () => submitted }
}

test('edits the eager tools of an MCP server, one name per line', async ({ page }) => {
  const ctx = await setupMCPServerEdit(page, ['search'])
  await page.goto('/mcp-servers/docs/edit')

  const eager = page.getByLabel('Eager tools')
  await expect(eager).toHaveValue('search')

  // Blank lines, padding and repeats are dropped.
  await eager.fill('search\n  read_page \n\nsearch\n')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await ctx.saved

  const server = ctx.submitted()?.mcpServer
  expect(server?.eagerTools).toEqual(['search', 'read_page'])
  // The tool filter has no field in this form and must survive the save.
  expect(server?.toolFilter).toEqual(['search', 'read_page', 'list_pages'])
})

test('clearing the eager tools saves an empty list', async ({ page }) => {
  const ctx = await setupMCPServerEdit(page, ['search', 'read_page'])
  await page.goto('/mcp-servers/docs/edit')

  const eager = page.getByLabel('Eager tools')
  await expect(eager).toHaveValue('search\nread_page')
  await eager.fill('')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await ctx.saved

  expect(ctx.submitted()?.mcpServer?.eagerTools).toEqual([])
})
