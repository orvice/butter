import { expect, test } from '@playwright/test'
import {
  ListModelGroupsResponseSchema,
  ListModelProvidersResponseSchema,
} from '../src/gen/agents/v1/agent_service_pb'
import { ModelGroupSchema } from '../src/gen/agents/v1/agent_pb'
import { create } from '@bufbuild/protobuf'
import { fulfillProto } from './support/connect'
import { setupAGUI, sendMessage, sse, threadInURL } from './support/agui'

function finished(runId: string, text: string) {
  return sse([
    { type: 'RUN_STARTED', threadId: 't', runId },
    { type: 'TEXT_MESSAGE_START', messageId: runId, role: 'assistant' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: runId, delta: text },
    { type: 'TEXT_MESSAGE_END', messageId: runId },
    { type: 'RUN_FINISHED', threadId: 't', runId },
  ])
}

test('selects a model group before the first turn and sends the group ref', async ({
  page,
}) => {
  const requests: Array<Record<string, unknown>> = []
  await setupAGUI(page, {
    runs: [finished('r1', 'Group reply')],
    requests,
  })
  await page.route('**/api/agents.v1.ModelProviderService/ListModelProviders', (route) =>
    fulfillProto(route, ListModelProvidersResponseSchema, {
      modelProviders: [
        {
          name: 'Provider',
          type: 'openai',
          models: [{ name: 'model-fast', alias: 'fast' }],
        },
      ],
    })
  )
  await page.route('**/api/agents.v1.ModelGroupService/ListModelGroups', (route) =>
    fulfillProto(route, ListModelGroupsResponseSchema, {
      modelGroups: [
        create(ModelGroupSchema, {
          groupId: 'group-uuid-1',
          name: 'Primary failover',
          members: [{ provider: 'Provider', model: 'model-fast' }],
        }),
      ],
    })
  )

  await page.goto('/chat?agent=streamer-id')
  await page.getByRole('combobox', { name: 'Chat model' }).click()
  await page
    .getByRole('option', { name: 'Primary failover Group', exact: true })
    .click()
  await sendMessage(page, 'Use the group')
  await expect(page.getByText('Group reply', { exact: true })).toBeVisible()
  expect(requests[0].forwardedProps).toMatchObject({
    butterModel: { override: 'group:group-uuid-1' },
    butterRun: { detach: true },
  })
  expect(threadInURL(page)).toBeTruthy()
})