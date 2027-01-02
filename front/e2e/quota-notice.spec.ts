import { expect, test, type Page, type Route } from '@playwright/test'
import type { MessageInitShape } from '@bufbuild/protobuf'
import {
  AgentOperationStatus,
  AgentOperationType,
} from '../src/gen/agents/v1/agent_operation_pb'
import {
  GetAgentFileResponseSchema,
  ListAgentFileSpacesResponseSchema,
  ListAgentFilesResponseSchema,
} from '../src/gen/agents/v1/agent_file_pb'
import { AgentLifecycleStatus } from '../src/gen/agents/v1/agent_pb'
import {
  ListAgentOperationsResponseSchema,
  ListAgentsResponseSchema,
  RestoreAgentResponseSchema,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  AutomationStepType,
  AutomationTriggerType,
  GetAutomationResponseSchema,
  ListAutomationsResponseSchema,
} from '../src/gen/agents/v1/automation_pb'
import {
  QuotaResource as Resource,
  type QuotaExceededSchema,
} from '../src/gen/agents/v1/quota_pb'
import { refusedRun, sendMessage, setupAGUI, sse } from './support/agui'
import {
  fulfillConnectError,
  fulfillProto,
  fulfillQuotaExceeded,
  setupAuthenticatedConnectRoutes,
  type ConnectFixtureOptions,
} from './support/connect'
import { followUsageLink } from './support/quotas'

type Exceeded = MessageInitShape<typeof QuotaExceededSchema>

const MIB = 1024n ** 2n

const automation = {
  name: 'daily',
  enabled: true,
  version: '1',
  trigger: {
    type: AutomationTriggerType.SCHEDULE,
    schedule: { schedule: '0 9 * * *', timezone: 'UTC' },
  },
  steps: [
    {
      name: 'review',
      type: AutomationStepType.INVOKE_AGENT,
      invokeAgent: { agentId: 'writer', input: 'Go' },
    },
  ],
}

// answer fills the pages with one of each, so that every operation can start.
async function answer(route: Route, method: string): Promise<boolean> {
  switch (method) {
    case 'ListAgents':
      return fulfillProto(route, ListAgentsResponseSchema, {
        agents: [
          {
            name: 'Writer',
            agentId: 'writer',
            lifecycleStatus: AgentLifecycleStatus.ACTIVE,
          },
          {
            name: 'Retired',
            agentId: 'retired',
            lifecycleStatus: AgentLifecycleStatus.DELETED,
          },
        ],
        total: 2,
      })
    case 'ListAgentOperations':
      return fulfillProto(route, ListAgentOperationsResponseSchema, {
        operations: [
          {
            id: 'op1',
            agentId: 'retired',
            type: AgentOperationType.RESTORE,
            status: AgentOperationStatus.FAILED,
          },
        ],
      })
    case 'ListAutomations':
      return fulfillProto(route, ListAutomationsResponseSchema, {
        automations: [automation],
      })
    case 'GetAutomation':
      return fulfillProto(route, GetAutomationResponseSchema, { automation })
    case 'ListAgentFileSpaces':
      return fulfillProto(route, ListAgentFileSpacesResponseSchema, {
        spaces: [{ id: 'docs', name: 'Docs' }],
      })
    case 'ListAgentFiles':
      return fulfillProto(route, ListAgentFilesResponseSchema, {
        files: [{ spaceId: 'docs', path: '/a.md' }],
      })
    case 'GetAgentFile':
      return fulfillProto(route, GetAgentFileResponseSchema, {
        file: { spaceId: 'docs', path: '/a.md' },
        content: 'hello',
      })
  }
  return false
}

// Everything in a page that tells of a failure: toasts and inline alerts. The
// page of a new agent has an alert about memory from the start.
const notices = (page: Page) =>
  page
    .locator('[data-sonner-toast], [role="alert"]')
    .filter({ hasNotText: 'mem0' })

interface Operation {
  name: string
  method: string
  exceeded: Exceeded
  // What the notice says.
  title: string
  text: string
  run: (page: Page) => Promise<void>
}

const AGENTS: Exceeded = { resource: Resource.AGENTS, used: 50n, max: 50n }
const AGENTS_TEXT = 'This workspace has 50 of 50 agents.'
const RUNS: Exceeded = {
  resource: Resource.CONCURRENT_RUNS,
  used: 5n,
  max: 5n,
}

// The one limit that refuses RunAutomationNow: an automation waits for a place
// among the runs at the same time.
const RUNS_TODAY: Exceeded = {
  resource: Resource.RUNS_PER_DAY,
  used: 500n,
  max: 500n,
}
const RUNS_TODAY_TEXT =
  '500 of 500 runs started in this workspace within 24 hours.'

const OPERATIONS: Operation[] = [
  {
    name: 'creating a workspace',
    method: 'CreateWorkspace',
    exceeded: { resource: Resource.WORKSPACES_PER_USER, used: 3n, max: 3n },
    title: 'Workspace limit reached',
    text: 'You have created 3 of 3 workspaces.',
    run: async (page) => {
      await page.goto('/agents')
      await page.getByRole('button', { name: 'Default Workspace' }).click()
      await page.getByRole('menuitem', { name: 'New workspace' }).click()
      await page.getByRole('textbox', { name: 'Name' }).fill('Beta')
      await page.getByRole('button', { name: 'Create workspace' }).click()
    },
  },
  {
    name: 'creating an agent',
    method: 'CreateAgent',
    exceeded: AGENTS,
    title: 'Agent limit reached',
    text: AGENTS_TEXT,
    run: async (page) => {
      await page.goto('/agents/create')
      await page.getByLabel('Name', { exact: true }).fill('Writer')
      await page.getByRole('button', { name: 'Create Agent' }).click()
    },
  },
  {
    name: 'restoring an agent',
    method: 'RestoreAgent',
    exceeded: AGENTS,
    title: 'Agent limit reached',
    text: AGENTS_TEXT,
    run: async (page) => {
      await page.goto('/agents')
      await page.getByRole('button', { name: 'Restore agent' }).click()
    },
  },
  {
    name: 'retrying an operation',
    method: 'RetryAgentOperation',
    exceeded: AGENTS,
    title: 'Agent limit reached',
    text: AGENTS_TEXT,
    run: async (page) => {
      await page.goto('/operations')
      await page.getByRole('button', { name: 'Retry' }).click()
    },
  },
  {
    name: 'invoking an agent',
    method: 'InvokeAgent',
    exceeded: RUNS,
    title: 'Too many runs at the same time',
    text: '5 of 5 runs are going on in this workspace.',
    run: async (page) => {
      await page.goto('/agents')
      await page
        .getByRole('button', { name: 'Open actions for Writer' })
        .click()
      await page.getByRole('menuitem', { name: 'Run once' }).click()
      await page.getByRole('textbox', { name: 'Input' }).fill('Go')
      await page.getByRole('button', { name: 'Run', exact: true }).click()
    },
  },
  {
    name: 'creating an automation',
    method: 'CreateAutomation',
    exceeded: { resource: Resource.AUTOMATIONS, used: 20n, max: 20n },
    title: 'Automation limit reached',
    text: 'This workspace has 20 of 20 automations.',
    run: async (page) => {
      await page.goto('/automations/create')
      await page.getByRole('textbox', { name: 'Name' }).fill('nightly')
      await page.getByRole('combobox', { name: 'Agent' }).click()
      await page.getByRole('option', { name: 'Writer' }).click()
      await page.getByRole('button', { name: 'Create Automation' }).click()
    },
  },
  {
    name: 'running an automation from the list',
    method: 'RunAutomationNow',
    exceeded: RUNS_TODAY,
    title: 'Run limit reached',
    text: RUNS_TODAY_TEXT,
    run: async (page) => {
      await page.goto('/automations')
      await page.getByRole('button', { name: 'Run now', exact: true }).click()
    },
  },
  {
    name: 'running an automation from its page',
    method: 'RunAutomationNow',
    exceeded: RUNS_TODAY,
    title: 'Run limit reached',
    text: RUNS_TODAY_TEXT,
    run: async (page) => {
      await page.goto('/automations/daily')
      await page.getByRole('button', { name: 'Run now' }).first().click()
    },
  },
  {
    name: 'saving a file',
    method: 'WriteAgentFile',
    exceeded: {
      resource: Resource.STORAGE_BYTES,
      used: 1020n * MIB,
      max: 1024n * MIB,
      requested: 6n * MIB,
    },
    title: 'Not enough storage',
    text: 'This workspace stores 1020 MiB of 1 GiB, and this needs 6 MiB more.',
    run: async (page) => {
      await page.goto('/agent-files')
      await page.getByRole('button', { name: 'Edit file' }).click()
      await page.getByRole('textbox', { name: 'Content' }).fill('longer')
      await page.getByRole('button', { name: 'Save File' }).click()
    },
  },
]

// setup answers method with refuse, as often as it is called.
async function setup(
  page: Page,
  method: string,
  refuse: (route: Route) => Promise<boolean>,
  options?: ConnectFixtureOptions
) {
  await setupAuthenticatedConnectRoutes(
    page,
    async (route, url) => {
      const called = url.split('/').pop() ?? ''
      return called === method ? refuse(route) : answer(route, called)
    },
    options
  )
  // The workspace fixture answers every WorkspaceService method itself.
  await page.route('**/api/agents.v1.WorkspaceService/CreateWorkspace', (route) =>
    method === 'CreateWorkspace' ? refuse(route) : route.fallback()
  )
}

for (const { name, method, exceeded, title, text, run } of OPERATIONS) {
  test(`${name} shows one notice that opens the usage page`, async ({
    page,
  }) => {
    await setup(page, method, (route) => fulfillQuotaExceeded(route, exceeded))
    await run(page)

    const notice = notices(page).filter({ hasText: title })
    await expect(notice).toContainText(text)
    await expect(notices(page)).toHaveCount(1)

    // What was entered stays where it is.
    const url = page.url()
    const fields = page.locator('input, textarea')
    const entered = await fields.evaluateAll(valuesOf)
    await followUsageLink(notice)
    expect(page.url()).toBe(url)
    expect(await fields.evaluateAll(valuesOf)).toEqual(entered)
  })

  test(`${name} does not call another refusal a limit`, async ({ page }) => {
    const message = 'the ButterBox is full: at most 4 sessions'
    await setup(page, method, (route) =>
      fulfillConnectError(route, 'resource_exhausted', message)
    )
    await run(page)

    await expect(notices(page).filter({ hasText: message })).toBeVisible()
    await expect(notices(page)).toHaveCount(1)
    await expect(page.getByRole('link', { name: 'See usage' })).toHaveCount(0)
  })
}

test('trying again does not pile up notices, and success takes the notice away', async ({
  page,
}) => {
  let isFull = true
  await setup(page, 'RestoreAgent', (route) =>
    isFull
      ? fulfillQuotaExceeded(route, AGENTS)
      : fulfillProto(route, RestoreAgentResponseSchema, {
          agent: { name: 'Retired', agentId: 'retired' },
        })
  )
  await page.goto('/agents')
  const restore = page.getByRole('button', { name: 'Restore agent' })
  await restore.click()
  const notice = notices(page).filter({ hasText: 'Agent limit reached' })
  await expect(notice).toBeVisible()
  await restore.click()
  await expect(restore).toBeEnabled()
  await expect(notices(page)).toHaveCount(1)

  isFull = false
  await restore.click()
  await expect(page.getByText('Agent restored')).toBeVisible()
  await expect(notice).toHaveCount(0)
})

test('the notice goes away by itself', async ({ page }) => {
  await page.clock.install()
  await setup(page, 'RestoreAgent', (route) =>
    fulfillQuotaExceeded(route, AGENTS)
  )
  await page.goto('/agents')
  await page.getByRole('button', { name: 'Restore agent' }).click()
  await expect(notices(page)).toBeVisible()
  await page.clock.runFor(10_000)
  // Another refusal is another notice, with all of its time.
  await page.getByRole('button', { name: 'Restore agent' }).click()
  await page.clock.runFor(10_000)
  await expect(notices(page)).toHaveCount(1)
  await page.clock.runFor(10_000)
  await expect(notices(page)).toHaveCount(0)
})

test('the notice does not follow into another workspace', async ({ page }) => {
  await setup(
    page,
    'RestoreAgent',
    (route) => fulfillQuotaExceeded(route, AGENTS),
    {
      workspaces: [
        { id: 'default', name: 'Default', slug: 'default' },
        { id: 'beta', name: 'Beta', slug: 'beta' },
      ],
    }
  )
  await page.goto('/agents')
  await page.getByRole('button', { name: 'Restore agent' }).click()
  await expect(notices(page)).toBeVisible()
  await page.getByRole('button', { name: 'Default Workspace' }).click()
  await page.getByRole('menuitem', { name: 'Beta' }).click()
  await expect(
    page.getByRole('button', { name: 'Beta Workspace' })
  ).toBeVisible()
  await expect(notices(page)).toHaveCount(0)
})

test('the notice about a long file is in sight, and so is the button', async ({
  page,
}) => {
  await setup(page, 'WriteAgentFile', (route) =>
    fulfillQuotaExceeded(route, {
      resource: Resource.STORAGE_BYTES,
      used: 1020n * MIB,
      max: 1024n * MIB,
      requested: 6n * MIB,
    })
  )
  await page.goto('/agent-files')
  await page.getByRole('button', { name: 'Edit file' }).click()
  await page
    .getByRole('textbox', { name: 'Content' })
    .fill('A line of a long file\n'.repeat(60))
  const save = page.getByRole('button', { name: 'Save File' })
  await expect(save).toBeInViewport({ ratio: 1 })
  await save.click()
  await expect(notices(page)).toBeInViewport({ ratio: 1 })
  await expect(save).toBeInViewport({ ratio: 1 })
})

test('the notice can be followed with the keyboard', async ({ page }) => {
  await setup(page, 'RestoreAgent', (route) =>
    fulfillQuotaExceeded(route, AGENTS)
  )
  await page.goto('/agents')
  await page.getByRole('button', { name: 'Restore agent' }).press('Enter')
  const link = notices(page).getByRole('link', { name: 'See usage' })
  await expect(link).toBeVisible()
  // The shortcut that the region of notifications is labelled with.
  await page.keyboard.press('Alt+KeyT')
  await page.keyboard.press('Tab')
  for (let i = 0; i < 3 && !(await link.evaluate(isFocused)); i++) {
    await page.keyboard.press('Tab')
  }
  await expect(link).toBeFocused()
  await followUsageLink(notices(page), () => page.keyboard.press('Enter'))
})

const isFocused = (element: Element) => element === document.activeElement
const valuesOf = (fields: Element[]) =>
  fields.map((field) => (field as HTMLInputElement).value)

test('the first workspace is refused without a link that leads nowhere', async ({
  page,
}) => {
  await setupAuthenticatedConnectRoutes(page, async () => false, {
    workspaces: [],
  })
  await page.route('**/api/agents.v1.WorkspaceService/CreateWorkspace', (route) =>
    fulfillQuotaExceeded(route, {
      resource: Resource.WORKSPACES_PER_USER,
      used: 3n,
      max: 3n,
    })
  )
  await page.goto('/agents')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await expect(notices(page)).toContainText(
    'You have created 3 of 3 workspaces.'
  )
  await expect(page.getByRole('link', { name: 'See usage' })).toHaveCount(0)
})

test('Chat shows one notice for a run that a limit refused', async ({
  page,
}) => {
  const message = 'limit reached: at most 5 agent runs at the same time'
  const fixture = await setupAGUI(page, { runs: [refusedRun(message)] })
  await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
  await sendMessage(page, 'Plan a trip')

  await expect(notices(page)).toContainText('This run did not start')
  await expect(notices(page)).toContainText(message)
  // Nothing ran, so there is nothing that sending again could repeat.
  await expect(notices(page)).not.toContainText('may repeat')
  await expect(notices(page)).toHaveCount(1)

  await page.getByRole('button', { name: 'Restore input' }).click()
  await expect(page.getByRole('textbox', { name: /^Message/ })).toHaveValue(
    'Plan a trip'
  )
  await expect(notices(page)).toHaveCount(1)
  expect(fixture.requests).toHaveLength(1)
})

test('Chat does not call another failure a limit', async ({ page }) => {
  await setupAGUI(page, {
    runs: [
      sse([
        { type: 'RUN_STARTED', threadId: 't', runId: 'r' },
        { type: 'RUN_ERROR', message: 'the ButterBox is full' },
      ]),
    ],
  })
  await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
  await sendMessage(page, 'Plan a trip')
  await expect(page.getByText('This run failed')).toBeVisible()
  await expect(page.getByRole('link', { name: 'See usage' })).toHaveCount(0)
})
