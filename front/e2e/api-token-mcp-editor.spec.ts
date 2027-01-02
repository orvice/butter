import { fromBinary } from '@bufbuild/protobuf'
import { expect, test, type Page } from '@playwright/test'
import * as tokens from '../src/gen/agents/v1/api_token_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

const AUTOMATIONS = 'mcp:automations:write'
const AGENTS = 'mcp:agents:write'

// scopesOf is what the server gives a token for a request.
async function setup(
  page: Page,
  scopesOf: (req: tokens.CreateAPITokenRequest) => string[]
) {
  const state = {
    created: [] as tokens.CreateAPITokenRequest[],
    revoked: [] as string[],
    tokens: [] as Array<{ id: string; name: string; scopes: string[] }>,
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = () => route.request().postDataBuffer()!
    if (url.includes('APITokenService/ListAPITokens')) {
      return fulfillProto(route, tokens.ListAPITokensResponseSchema, {
        tokens: state.tokens,
      })
    }
    if (url.includes('APITokenService/CreateAPIToken')) {
      const req = fromBinary(tokens.CreateAPITokenRequestSchema, body())
      state.created.push(req)
      const token = {
        id: `token-${state.created.length}`,
        name: req.name,
        scopes: scopesOf(req),
      }
      state.tokens.push(token)
      return fulfillProto(route, tokens.CreateAPITokenResponseSchema, {
        token,
        secret: 'bt_the-secret',
      })
    }
    if (url.includes('APITokenService/RevokeAPIToken')) {
      const { id } = fromBinary(tokens.RevokeAPITokenRequestSchema, body())
      state.revoked.push(id)
      return fulfillProto(route, tokens.RevokeAPITokenResponseSchema, {
        token: { id, revoked: true },
      })
    }
    return false
  })
  await page.goto('/api-tokens')
  await page.getByRole('heading', { level: 1 }).waitFor()
  return state
}

async function generate(page: Page, name: string, options: string[]) {
  await page.getByRole('button', { name: 'Generate New Token' }).click()
  const dialog = page.getByRole('dialog', { name: 'New API Token' })
  await dialog.getByLabel('Name', { exact: true }).fill(name)
  const group = dialog.getByRole('group', { name: 'Workspace MCP editing' })
  for (const box of await group.getByRole('checkbox').all()) {
    await expect(box).not.toBeChecked()
  }
  for (const option of options) await group.getByLabel(option).check()
  await dialog.getByRole('button', { name: 'Generate' }).click()
}

const asked = (req: tokens.CreateAPITokenRequest) => [
  ...(req.mcpAutomationEditor ? [AUTOMATIONS] : []),
  ...(req.mcpAgentEditor ? [AGENTS] : []),
]

test('generates a token for what was allowed through MCP', async ({ page }) => {
  const state = await setup(page, (req) =>
    asked(req).length ? asked(req) : ['api:*']
  )
  const cases = [
    { name: 'agents', options: ['Allow editing agents'], scopes: [AGENTS] },
    {
      name: 'both',
      options: ['Allow editing automations', 'Allow editing agents'],
      scopes: [AUTOMATIONS, AGENTS],
    },
    { name: 'general', options: [], scopes: [] },
  ]
  for (const { name, options, scopes } of cases) {
    await generate(page, name, options)
    await expect(page.getByText('bt_the-secret')).toBeVisible()
    expect(asked(state.created.at(-1)!)).toEqual(scopes)
    await page.getByRole('button', { name: 'Done' }).click()
    const row = page.getByRole('row').filter({ hasText: name })
    await expect(row.getByText('MCP agent editor')).toHaveCount(
      scopes.includes(AGENTS) ? 1 : 0
    )
    await expect(row.getByText('MCP automation editor')).toHaveCount(
      scopes.includes(AUTOMATIONS) ? 1 : 0
    )
  }
  expect(state.revoked).toEqual([])
})

// An older server does not know the option: it issues a general token, or one
// for automations only.
for (const { options, scopes } of [
  { options: ['Allow editing agents'], scopes: ['api:*'] },
  {
    options: ['Allow editing automations', 'Allow editing agents'],
    scopes: [AUTOMATIONS],
  },
]) {
  test(`revokes a token with ${scopes[0]} that was to edit agents`, async ({
    page,
  }) => {
    const state = await setup(page, () => scopes)
    await generate(page, 'old server', options)
    await expect(page.getByText(/Upgrade the server/)).toBeVisible()
    await expect(page.getByText('bt_the-secret')).toHaveCount(0)
    expect(state.revoked).toEqual(['token-1'])
  })
}
