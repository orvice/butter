import { expect, test, type Page } from '@playwright/test'
import { fromBinary } from '@bufbuild/protobuf'
import { durationFromMs } from '@bufbuild/protobuf/wkt'
import { ListAgentsResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import {
  AutomationConcurrencyPolicy,
  AutomationDeliveryType,
  AutomationNotifyOn,
  AutomationRunStatus,
  AutomationStepRunStatus,
  AutomationStepType,
  AutomationTriggerType,
  GetAutomationRequestSchema,
  GetAutomationResponseSchema,
  GetAutomationRunResponseSchema,
  ListAutomationRunsResponseSchema,
  ListAutomationStepRunsResponseSchema,
  ListAutomationsResponseSchema,
  RunAutomationNowResponseSchema,
  UpdateAutomationRequestSchema,
  UpdateAutomationResponseSchema,
} from '../src/gen/agents/v1/automation_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

const daily = {
  name: 'daily-ticket',
  enabled: true,
  version: 'v-7',
  workspaceId: 'default',
  trigger: {
    type: AutomationTriggerType.SCHEDULE,
    schedule: { schedule: '0 9 * * *', timezone: 'UTC' },
  },
  steps: [
    {
      name: 'review',
      type: AutomationStepType.INVOKE_AGENT,
      // The form selects by the immutable agent_id (#241); agent_name is
      // display-only.
      invokeAgent: {
        agentName: 'TicketManager',
        agentId: 'ticketmanager',
        input: 'Review open tickets',
      },
    },
  ],
  policy: {
    timeout: durationFromMs(60_000),
    concurrency: AutomationConcurrencyPolicy.UNSPECIFIED,
    maxOutputBytes: 4096,
  },
  delivery: {
    type: AutomationDeliveryType.WEBHOOK,
    webhookUrl: 'https://example.com/automation',
  },
  notifyOn: AutomationNotifyOn.UNSPECIFIED,
  metadata: { owner: 'ops' },
}

const manualFlow = {
  name: 'incident-flow',
  enabled: true,
  version: 'v-1',
  workspaceId: 'default',
  trigger: { type: AutomationTriggerType.MANUAL },
  steps: [
    {
      name: 'triage',
      type: AutomationStepType.INVOKE_AGENT,
      invokeAgent: { agentId: 'ticketmanager', input: 'triage' },
    },
    {
      name: 'announce',
      type: AutomationStepType.SEND_NOTIFY_GROUP,
      sendNotifyGroup: { notifyGroupName: 'ops', title: 'done', message: 'ok' },
    },
  ],
}

const agents = {
  agents: [{ name: 'TicketManager', agentId: 'ticketmanager' }],
  total: 1,
}

async function setup(
  page: Page,
  extra: (route: Parameters<Parameters<typeof setupAuthenticatedConnectRoutes>[1]>[0], url: string) => Promise<boolean> = async () => false
) {
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('AgentService/ListAgents')) {
      return fulfillProto(route, ListAgentsResponseSchema, agents)
    }
    if (url.includes('AutomationService/ListAutomations')) {
      return fulfillProto(route, ListAutomationsResponseSchema, {
        automations: [daily, manualFlow],
      })
    }
    if (url.endsWith('AutomationService/GetAutomation')) {
      const request = fromBinary(
        GetAutomationRequestSchema,
        route.request().postDataBuffer() ?? Buffer.alloc(0)
      )
      return fulfillProto(route, GetAutomationResponseSchema, {
        automation: request.name === manualFlow.name ? manualFlow : daily,
      })
    }
    if (url.includes('AutomationService/ListAutomationRuns')) {
      return fulfillProto(route, ListAutomationRunsResponseSchema, { runs: [] })
    }
    return extra(route, url)
  })
}

test('selects the values returned by the automation API', async ({ page }) => {
  await setup(page)

  await page.goto('/automations/daily-ticket/edit')

  await expect(page.getByRole('combobox', { name: 'Agent' })).toHaveText('TicketManager')
  await expect(page.getByRole('combobox', { name: 'Concurrency' })).toHaveText('Skip')
  await expect(page.getByRole('combobox', { name: 'Notify On' })).toHaveText('Always')
  await expect(page.getByRole('combobox', { name: 'Type' })).toHaveText('Webhook')
})

test('the list shows manual and multi-step automations next to scheduled ones', async ({ page }) => {
  await setup(page)

  await page.goto('/automations')

  await expect(page.getByText('daily-ticket')).toBeVisible()
  await expect(page.getByText('incident-flow')).toBeVisible()
  await expect(page.getByText('Manual')).toBeVisible()
  await expect(page.getByText('2 steps')).toBeVisible()
})

test('toggling updates only `enabled`, at the version the list showed', async ({ page }) => {
  const updates: ReturnType<typeof fromBinary<typeof UpdateAutomationRequestSchema>>[] = []
  await setup(page, async (route, url) => {
    if (url.includes('AutomationService/UpdateAutomation')) {
      const request = fromBinary(UpdateAutomationRequestSchema, route.request().postDataBuffer()!)
      updates.push(request)
      return fulfillProto(route, UpdateAutomationResponseSchema, {
        automation: { ...daily, enabled: false, version: 'v-8' },
      })
    }
    return false
  })

  await page.goto('/automations')
  await page.getByRole('switch', { name: 'Disable daily-ticket' }).click()

  await expect.poll(() => updates.length).toBe(1)
  expect(updates[0].updateMask?.paths).toEqual(['enabled'])
  expect(updates[0].expectedVersion).toBe('v-7')
  expect(updates[0].automation?.name).toBe('daily-ticket')
  expect(updates[0].automation?.enabled).toBe(false)
  // Nothing else travels with the toggle, so it cannot overwrite it.
  expect(updates[0].automation?.steps).toHaveLength(0)
})

test('saving the simple form keeps the fields it does not show', async ({ page }) => {
  const updates: ReturnType<typeof fromBinary<typeof UpdateAutomationRequestSchema>>[] = []
  await setup(page, async (route, url) => {
    if (url.includes('AutomationService/UpdateAutomation')) {
      updates.push(fromBinary(UpdateAutomationRequestSchema, route.request().postDataBuffer()!))
      return fulfillProto(route, UpdateAutomationResponseSchema, {
        automation: { ...daily, version: 'v-8' },
      })
    }
    return false
  })

  await page.goto('/automations/daily-ticket/edit')
  await page.getByPlaceholder('Generate a daily summary').fill('Review and escalate')
  await page.getByRole('button', { name: 'Save Changes' }).click()

  await expect.poll(() => updates.length).toBe(1)
  const sent = updates[0]
  expect(sent.expectedVersion).toBe('v-7')
  expect(sent.updateMask?.paths).not.toContain('metadata')
  expect(sent.updateMask?.paths).not.toContain('conditions')
  expect(sent.automation?.steps[0].name).toBe('review')
  expect(sent.automation?.steps[0].invokeAgent?.input).toBe('Review and escalate')
})

test('a stale version is reported as a conflict', async ({ page }) => {
  await setup(page, async (route, url) => {
    if (url.includes('AutomationService/UpdateAutomation')) {
      return fulfillConnectError(route, 'aborted', 'automation changed; read it again and retry')
    }
    return false
  })

  await page.goto('/automations')
  await page.getByRole('switch', { name: 'Disable daily-ticket' }).click()

  await expect(page.getByText(/changed elsewhere/)).toBeVisible()
})

test('run now follows the same run id and shows its steps', async ({ page }) => {
  const run = {
    id: 'run-123',
    automationName: 'incident-flow',
    workspaceId: 'default',
    triggerType: AutomationTriggerType.MANUAL,
    status: AutomationRunStatus.SUCCEEDED,
    durationMs: 1500n,
  }
  await setup(page, async (route, url) => {
    if (url.includes('AutomationService/RunAutomationNow')) {
      return fulfillProto(route, RunAutomationNowResponseSchema, {
        run: { ...run, status: AutomationRunStatus.RUNNING },
      })
    }
    if (url.includes('AutomationService/GetAutomationRun')) {
      return fulfillProto(route, GetAutomationRunResponseSchema, { run })
    }
    if (url.includes('AutomationService/ListAutomationStepRuns')) {
      return fulfillProto(route, ListAutomationStepRunsResponseSchema, {
        stepRuns: [
          { id: 's1', runId: 'run-123', stepName: 'triage', order: 0, status: AutomationStepRunStatus.SUCCEEDED },
          { id: 's2', runId: 'run-123', stepName: 'announce', order: 1, status: AutomationStepRunStatus.FAILED, error: 'notify group disabled' },
        ],
      })
    }
    return false
  })

  await page.goto('/automations/incident-flow')
  await page.getByRole('button', { name: 'Run now' }).first().click()

  await expect(page).toHaveURL(/run=run-123/)
  await expect(page.getByText('run-123').first()).toBeVisible()
  await expect(page.getByText('triage')).toBeVisible()
  await expect(page.getByText('announce')).toBeVisible()
  // Manual, multi-step automations are not editable with the simple form.
  await expect(page.getByRole('button', { name: 'Edit' })).toHaveCount(0)
})
