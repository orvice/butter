import { expect, test } from '@playwright/test'
import { fromBinary } from '@bufbuild/protobuf'
import { CreateAgentRequestSchema, CreateAgentResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

for (const reused of [true, false]) {
  test(`${reused ? 'tells' : 'does not tell'} that the new agent ${reused ? 'has' : 'had'} the ID of a deleted one`, async ({ page }) => {
    await setupAuthenticatedConnectRoutes(page, async (route, url) => {
      if (!url.includes('AgentService/CreateAgent')) return false
      const body = route.request().postDataBuffer()
      const { agent } = fromBinary(CreateAgentRequestSchema, new Uint8Array(body!))
      return fulfillProto(route, CreateAgentResponseSchema, { agent, agentIdReused: reused })
    })
    await page.goto('/agents/create')
    await page.getByLabel('Name', { exact: true }).fill('Writer')
    await page.getByRole('button', { name: 'Create Agent' }).click()

    const notice = page.getByText('Agent created with the ID of a deleted agent')
    if (reused) {
      await expect(notice).toBeVisible()
      await expect(page.getByText('It continues the run history and memories of the earlier "writer"')).toBeVisible()
    } else {
      await expect(page.getByText('Agent created', { exact: true })).toBeVisible()
      await expect(notice).toHaveCount(0)
    }
    await expect(page).toHaveURL(/\/agents$/)
  })
}
