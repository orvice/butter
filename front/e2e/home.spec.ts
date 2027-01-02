import { expect, test, type Page } from '@playwright/test'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import {
  GetMCPServerOAuthStatusResponseSchema,
  InvocationStatus,
  ListAgentInvocationsResponseSchema,
  ListAgentsResponseSchema,
  ListMCPServersResponseSchema,
  MCPOAuthConnectionState,
  type Invocation,
} from '../src/gen/agents/v1/agent_service_pb'
import { MCPServerAuthType } from '../src/gen/agents/v1/agent_pb'
import {
  AutomationRunStatus,
  ListAutomationRunsResponseSchema,
  ListAutomationsResponseSchema,
  RunAutomationNowResponseSchema,
} from '../src/gen/agents/v1/automation_pb'
import {
  ComponentHealth_Status,
  GetOverviewResponseSchema,
} from '../src/gen/agents/v1/dashboard_pb'
import type { MessageInitShape } from '@bufbuild/protobuf'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

// Home: what needs the user, what happened lately, and what goes on, in the
// selected workspace and as far as the user may see it.

const {
  MCPO_AUTH_CONNECTION_STATE_CONNECTED: CONNECTED,
  MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED: REAUTHORIZATION_REQUIRED,
} = MCPOAuthConnectionState

const ago = (minutes: number) =>
  timestampFromMs(Date.now() - minutes * 60_000)

type Run = Omit<Partial<Invocation>, '$typeName' | 'startedAt' | 'finishedAt'>
let ids = 0
const run = (
  agentName: string,
  status: InvocationStatus,
  minutes: number,
  rest: Run = {}
) => ({
  id: `inv-${++ids}`,
  agentName,
  agentId: agentName.toLowerCase(),
  appName: 'agui',
  userId: 'test-user-1',
  sessionId: `agui-thread-${ids}`,
  status,
  startedAt: ago(minutes),
  finishedAt: status === InvocationStatus.RUNNING ? undefined : ago(minutes),
  ...rest,
})

interface Home {
  runs?: MessageInitShape<
    typeof ListAgentInvocationsResponseSchema
  >['invocations']
  automationRuns?: MessageInitShape<
    typeof ListAutomationRunsResponseSchema
  >['runs']
  role?: string
  database?: ComponentHealth_Status
  runsFail?: boolean
  // The OAuth connection of the one MCP server.
  connection?: MCPOAuthConnectionState
}

async function openHome(page: Page, home: Home = {}) {
  const state = { ...home, started: 0, asked: [] as string[] }
  await setupAuthenticatedConnectRoutes(
    page,
    async (route, url) => {
      state.asked.push(new URL(url).pathname.split('/').at(-1) ?? '')
      if (url.endsWith('/ListAgentInvocations')) {
        return state.runsFail
          ? fulfillConnectError(route, 'internal', 'storage is down')
          : fulfillProto(route, ListAgentInvocationsResponseSchema, {
              invocations: state.runs ?? [],
            })
      }
      if (url.endsWith('/ListAutomationRuns')) {
        return fulfillProto(route, ListAutomationRunsResponseSchema, {
          runs: state.automationRuns ?? [],
        })
      }
      if (url.endsWith('/ListAutomations')) {
        return fulfillProto(route, ListAutomationsResponseSchema, {
          automations: [
            { name: 'nightly', enabled: true },
            { name: 'release', enabled: true },
          ],
        })
      }
      if (url.endsWith('/RunAutomationNow')) {
        state.started += 1
        const started = {
          id: 'again',
          automationName: 'nightly',
          status: AutomationRunStatus.RUNNING,
          startedAt: ago(0),
        }
        state.automationRuns = [started, ...(state.automationRuns ?? [])]
        return fulfillProto(route, RunAutomationNowResponseSchema, {
          run: started,
        })
      }
      if (url.endsWith('/ListAgents')) {
        return fulfillProto(route, ListAgentsResponseSchema, {
          agents: [
            { name: 'Researcher', agentId: 'researcher', lifecycleStatus: 1 },
          ],
        })
      }
      if (url.endsWith('/ListMCPServers')) {
        return fulfillProto(route, ListMCPServersResponseSchema, {
          mcpServers: state.connection
            ? [
                {
                  id: 'grafana',
                  name: 'grafana',
                  auth: { type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2 },
                },
              ]
            : [],
        })
      }
      if (url.endsWith('/GetMCPServerOAuthStatus')) {
        return fulfillProto(route, GetMCPServerOAuthStatusResponseSchema, {
          status: { serverId: 'grafana', state: state.connection },
        })
      }
      if (url.endsWith('/GetOverview')) {
        const healthy = { status: ComponentHealth_Status.HEALTHY }
        return fulfillProto(route, GetOverviewResponseSchema, {
          health: {
            mongodb: { status: state.database ?? healthy.status },
            redis: healthy,
            runner: healthy,
          },
        })
      }
      return false
    },
    { role: home.role }
  )
  await page.goto('/', { waitUntil: 'networkidle' })
  return state
}

const headline = (page: Page, name: string) =>
  page.getByRole('heading', { name, level: 1, exact: true })
const needsYou = (page: Page) =>
  page.getByRole('list', { name: 'Needs you' }).getByRole('listitem')
const section = (page: Page, name: string) =>
  page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name, exact: true }) })
const homeLink = (page: Page) =>
  page.locator('[data-sidebar="sidebar"]').getByRole('link', { name: /^Home/ })

test('says that nothing needs the user, and leads to a chat', async ({
  page,
}) => {
  await openHome(page)
  await expect(headline(page, 'Nothing needs you')).toBeVisible()
  await expect(page.getByText('All systems normal.')).toBeVisible()
  await expect(needsYou(page)).toHaveCount(0)
  await expect(homeLink(page)).toHaveText('Home')
  await expect(
    section(page, 'Start a chat').getByRole('link', { name: 'Researcher' })
  ).toHaveAttribute('href', '/chat?agent=researcher')
})

test('lists what needs the user, and leads to each run', async ({ page }) => {
  await openHome(page, {
    database: ComponentHealth_Status.DOWN,
    runs: [
      run('Writer', InvocationStatus.FAILED, 5, {
        error: 'the model refused',
        sessionId: 'agui-t1',
      }),
      // Settled by a later run.
      run('Tester', InvocationStatus.SUCCEEDED, 2),
      run('Tester', InvocationStatus.FAILED, 9),
    ],
    automationRuns: [
      {
        id: 'run-w',
        automationName: 'release',
        status: AutomationRunStatus.WAITING_INPUT,
        startedAt: ago(6),
      },
    ],
  })
  await expect(headline(page, '3 things need you')).toBeVisible()
  await expect(homeLink(page)).toHaveText('Home3')
  await expect(page.getByText('All systems normal.')).toHaveCount(0)

  await expect(needsYou(page)).toHaveCount(3)
  await expect(needsYou(page).nth(0)).toContainText('Database is down')
  await expect(needsYou(page).nth(1)).toContainText(
    'release waits for an answer'
  )
  await expect(
    needsYou(page).nth(1).getByRole('link', { name: 'Open run of release' })
  ).toHaveAttribute('href', '/automations/release?run=run-w')
  await expect(needsYou(page).nth(2)).toContainText('the model refused')
  await expect(
    needsYou(page).nth(2).getByRole('link', { name: 'Open run of Writer' })
  ).toHaveAttribute('href', '/chat?thread=t1')
})

test('runs a failed automation again, which settles it', async ({ page }) => {
  const state = await openHome(page, {
    automationRuns: [
      {
        id: 'run-f',
        automationName: 'nightly',
        status: AutomationRunStatus.FAILED,
        error: 'github did not answer',
        startedAt: ago(18),
      },
    ],
  })
  await expect(headline(page, '1 thing needs you')).toBeVisible()
  await expect(needsYou(page)).toContainText('github did not answer')
  await page.getByRole('button', { name: 'Run nightly again' }).click()
  await expect(headline(page, 'Nothing needs you')).toBeVisible()
  expect(state.started).toBe(1)
})

test('shows what goes on, and not a run that was stopped', async ({ page }) => {
  await openHome(page, {
    runs: [
      run('Researcher', InvocationStatus.RUNNING, 2, {
        input: 'Compare the vendors',
      }),
      run('Reviewer', InvocationStatus.QUEUED, 1),
      run('Stopped', InvocationStatus.CANCELLED, 3),
      run('Digest', InvocationStatus.SUCCEEDED, 4, {
        appName: 'automation:nightly',
      }),
      run('Colleague', InvocationStatus.SUCCEEDED, 5, {
        userId: 'someone-else',
        sessionId: 'agui-t9',
      }),
    ],
  })
  await expect(page.getByText('2 runs going on.')).toBeVisible()
  const now = section(page, 'Running now')
  await expect(now.getByRole('listitem')).toHaveCount(2)
  await expect(now).toContainText('Compare the vendors')
  // Stopped by hand, it neither goes on nor needs anybody.
  await expect(page.getByText('Stopped')).toHaveCount(0)
  await expect(headline(page, 'Nothing needs you')).toBeVisible()

  const finished = section(page, 'Finished')
  await expect(finished.getByRole('link', { name: /Digest/ })).toHaveAttribute(
    'href',
    '/automations/nightly'
  )
  // Another user's thread does not open in Chat.
  await expect(
    finished.getByRole('link', { name: /Colleague/ })
  ).toHaveAttribute('href', /^\/sessions\/detail\?.*sid=agui-t9/)
})

test('the ruler reads out an hour', async ({ page }) => {
  await openHome(page, {
    runs: [
      run('A', InvocationStatus.SUCCEEDED, 0),
      run('B', InvocationStatus.FAILED, 60 * 5),
    ],
  })
  const ruler = page.getByRole('slider', { name: 'Hour' })
  await expect(ruler).toHaveAttribute(
    'aria-valuetext',
    'This hour, 1 run, 0 failed'
  )
  await ruler.focus()
  for (let i = 0; i < 5; i++) await page.keyboard.press('ArrowLeft')
  await expect(ruler).toHaveAttribute('aria-valuetext', /, 1 run, 1 failed$/)
  await page.keyboard.press('End')
  await expect(ruler).toHaveAttribute('aria-valuetext', /^This hour/)
})

test('fits a narrow phone', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  await openHome(page, {
    runs: [
      run('An agent with quite a long name', InvocationStatus.FAILED, 5, {
        error: 'a'.repeat(200),
      }),
      run('Researcher', InvocationStatus.RUNNING, 2, {
        input: 'b'.repeat(200),
      }),
    ],
  })
  await expect(headline(page, '1 thing needs you')).toBeVisible()
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth
    )
  ).toBeLessThanOrEqual(0)
  await expect(
    page.getByRole('link', { name: 'New chat', exact: true })
  ).toBeVisible()
})

test('a member sees their runs, and nothing of the deployment', async ({
  page,
}) => {
  const state = await openHome(page, {
    role: 'user',
    runs: [run('Writer', InvocationStatus.FAILED, 5)],
  })
  await expect(headline(page, '1 thing needs you')).toBeVisible()
  await expect(page.getByText('All systems normal.')).toHaveCount(0)
  expect(state.asked).not.toContain('GetOverview')
})

test('says what it could not read, and reads it again', async ({ page }) => {
  const state = await openHome(page, { runsFail: true })
  await expect(headline(page, 'Home')).toBeVisible()
  await expect(page.getByRole('alert')).toContainText(
    'Could not read agent runs.'
  )
  state.runsFail = false
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(headline(page, 'Nothing needs you')).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
})

test('asks to sign in again where a connection ran out', async ({ page }) => {
  await openHome(page, { connection: REAUTHORIZATION_REQUIRED })
  await expect(headline(page, '1 thing needs you')).toBeVisible()
  await expect(needsYou(page)).toContainText('grafana needs you to sign in')
  await expect(
    needsYou(page).getByRole('link', { name: 'Reconnect' })
  ).toHaveAttribute('href', '/mcp-servers')
})

test('a connection that stands needs nobody', async ({ page }) => {
  await openHome(page, { connection: CONNECTED })
  await expect(headline(page, 'Nothing needs you')).toBeVisible()
})

test('leads to every page of Manage from the command menu', async ({ page }) => {
  await openHome(page)
  await page.keyboard.press('ControlOrMeta+k')
  await page.keyboard.type('agent operations')
  await expect(page.getByRole('option', { selected: true })).toHaveText(
    'Agent operations'
  )
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/operations$/)
})

test('the theme is set from the user menu', async ({ page }) => {
  await openHome(page)
  await page.getByRole('button', { name: /Test User/ }).click()
  await page.getByRole('menuitem', { name: 'Theme' }).click()
  await page.getByRole('menuitemradio', { name: 'Dark' }).click()
  await expect(page.locator('html')).toHaveClass(/dark/)
  await expect(page.locator("meta[name='theme-color']")).toHaveAttribute(
    'content',
    '#111113'
  )
})
