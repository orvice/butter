import { expect, test, type Page } from '@playwright/test'
import { fromBinary } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import {
  GetSessionResponseSchema,
  ReplySessionRequestSchema,
  ReplySessionResponseSchema,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  AutomationRunStatus,
  AutomationStepType,
  GetAutomationResponseSchema,
  GetAutomationRunResponseSchema,
  ListAutomationRunsResponseSchema,
} from '../src/gen/agents/v1/automation_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

// A run that a workflow paused at a question is answered on its page. The
// fixture keeps the run and its session as the server does: a reply answers
// the oldest open question, and the run ends once none is left.

const ADDRESS = {
  appName: 'automation:release',
  userId: 'automation:default',
  sessionId: 'automation:run-1',
}

const part = (kind: 'functionCall' | 'functionResponse', id: string, rest = {}) =>
  JSON.stringify({
    parts: [{ [kind]: { id, name: 'adk_request_input', ...rest } }],
  })

interface Fixture {
  questions: string[]
  // What a reply is answered with instead of being taken.
  refuse?: { code: 'internal' | 'permission_denied'; message: string }
  // Holds the answer to a reply back until it resolves.
  hold?: Promise<void>
  unreadable?: boolean
  role?: string
}

async function openRun(page: Page, fixture: Fixture) {
  const state = {
    ...fixture,
    answers: [] as string[],
    replies: [] as Array<Record<string, unknown>>,
  }
  const run = () => ({
    id: 'run-1',
    automationName: 'release',
    status:
      state.answers.length < state.questions.length
        ? AutomationRunStatus.WAITING_INPUT
        : AutomationRunStatus.SUCCEEDED,
    startedAt: timestampFromMs(Date.now() - 60_000),
    agentId: 'releaser',
    sessionAppName: ADDRESS.appName,
    sessionUserId: ADDRESS.userId,
    sessionId: ADDRESS.sessionId,
  })
  await setupAuthenticatedConnectRoutes(
    page,
    async (route, url) => {
      if (url.endsWith('/GetAutomation')) {
        return fulfillProto(route, GetAutomationResponseSchema, {
          automation: {
            name: 'release',
            enabled: true,
            steps: [
              {
                name: 'run',
                type: AutomationStepType.INVOKE_AGENT,
                invokeAgent: { agentId: 'releaser' },
              },
            ],
          },
        })
      }
      if (url.endsWith('/ListAutomationRuns')) {
        return fulfillProto(route, ListAutomationRunsResponseSchema, {
          runs: [run()],
        })
      }
      if (url.endsWith('/GetAutomationRun')) {
        return fulfillProto(route, GetAutomationRunResponseSchema, {
          run: run(),
        })
      }
      if (url.endsWith('/GetSession')) {
        if (state.unreadable) {
          return fulfillConnectError(route, 'not_found', 'session not found')
        }
        // A workflow asks its next question once the one before is answered.
        const asked = state.questions.slice(0, state.answers.length + 1)
        return fulfillProto(route, GetSessionResponseSchema, {
          sessionDetail: {
            session: ADDRESS,
            events: asked.flatMap((message, i) => [
              {
                eventId: `ask-${i}`,
                author: 'ask',
                contentJson: part('functionCall', `q${i}`, {
                  args: { message },
                }),
              },
              ...(i < state.answers.length
                ? [
                    {
                      eventId: `answer-${i}`,
                      author: 'user',
                      contentJson: part('functionResponse', `q${i}`),
                    },
                  ]
                : []),
            ]),
          },
        })
      }
      if (url.endsWith('/ReplySession')) {
        const { appName, userId, sessionId, agentId, message } = fromBinary(
          ReplySessionRequestSchema,
          route.request().postDataBuffer()!
        )
        state.replies.push({ appName, userId, sessionId, agentId, message })
        await state.hold
        if (state.refuse) {
          const { code, message } = state.refuse
          return fulfillConnectError(route, code, message)
        }
        state.answers.push(message)
        return fulfillProto(route, ReplySessionResponseSchema, {
          response: 'ok',
        })
      }
      return false
    },
    { role: fixture.role }
  )
  await page.goto('/automations/release?run=run-1')
  return state
}

const field = (page: Page, question: string) =>
  page.getByRole('textbox', { name: question })
const panel = (page: Page) => page.locator('[data-run-id="run-1"]')

test('a member answers the question, and the run goes on', async ({ page }) => {
  let goOn = () => {}
  const hold = new Promise<void>((resolve) => {
    goOn = resolve
  })
  const state = await openRun(page, {
    questions: ['Deploy 2.14 to production?'],
    role: 'user',
    hold,
  })
  const answer = field(page, 'Deploy 2.14 to production?')
  await expect(panel(page).getByRole('button', { name: 'Answer' })).toBeDisabled()
  await answer.fill('  Yes, go ahead ')
  await answer.press('Enter')

  // The turn runs within the request.
  await expect(panel(page).getByRole('status')).toContainText(
    'Keep this page open until it is done.'
  )
  await expect(answer).toHaveCount(0)
  goOn()
  await expect(panel(page).getByText('Success', { exact: true })).toBeVisible()
  await expect(panel(page).getByRole('status')).toHaveCount(0)
  expect(state.replies).toEqual([
    { ...ADDRESS, agentId: 'releaser', message: 'Yes, go ahead' },
  ])
})

test('the next question of the workflow follows', async ({ page }) => {
  const state = await openRun(page, {
    questions: ['Which region?', 'Which version?'],
  })
  await field(page, 'Which region?').fill('eu-west')
  await panel(page).getByRole('button', { name: 'Answer' }).click()
  await expect(field(page, 'Which version?')).toHaveValue('')
  await field(page, 'Which version?').fill('2.14')
  await panel(page).getByRole('button', { name: 'Answer' }).click()
  await expect(panel(page).getByText('Success', { exact: true })).toBeVisible()
  expect(state.answers).toEqual(['eu-west', '2.14'])
})

test('a refused answer stays, and says why', async ({ page }) => {
  const state = await openRun(page, {
    questions: ['Ship it?'],
    refuse: { code: 'permission_denied', message: 'not in this workspace' },
  })
  await field(page, 'Ship it?').fill('Yes')
  await field(page, 'Ship it?').press('Enter')
  await expect(panel(page).getByRole('alert')).toContainText(
    'not in this workspace'
  )
  await expect(field(page, 'Ship it?')).toHaveValue('Yes')
  // Said once, next to the answer.
  await expect(page.getByText('not in this workspace')).toHaveCount(1)

  state.refuse = undefined
  await panel(page).getByRole('button', { name: 'Answer' }).click()
  await expect(panel(page).getByText('Success', { exact: true })).toBeVisible()
})

test('an answer does not go to a question that came meanwhile', async ({
  page,
}) => {
  const state = await openRun(page, {
    questions: ['Which region?', 'Delete the old one?'],
  })
  await field(page, 'Which region?').fill('yes, eu-west')
  // Somebody else is faster.
  state.answers.push('us-east')
  await field(page, 'Which region?').press('Enter')
  await expect(panel(page).getByRole('alert')).toContainText(
    'Somebody else answered this question in the meantime.'
  )
  await expect(field(page, 'Delete the old one?')).toBeVisible()
  expect(state.replies).toEqual([])
})

test('nothing is sent to a session that is gone', async ({ page }) => {
  const state = await openRun(page, { questions: ['Ship it?'] })
  await field(page, 'Ship it?').fill('Yes')
  // A reply would start a new turn there.
  state.unreadable = true
  await field(page, 'Ship it?').press('Enter')
  await expect(panel(page).getByText('session not found').first()).toBeVisible()
  expect(state.replies).toEqual([])

  state.unreadable = false
  await panel(page).getByRole('button', { name: 'Try again' }).click()
  await expect(field(page, 'Ship it?')).toHaveValue('Yes')
})

test('a run that did not go on after its answer says so', async ({ page }) => {
  const state = await openRun(page, {
    questions: ['Ship it?'],
    refuse: { code: 'internal', message: 'the model did not answer' },
  })
  await field(page, 'Ship it?').fill('Yes')
  // The server kept the answer, and the turn failed after it.
  await page.route('**/api/agents.v1.SessionService/GetSession', (route) =>
    state.replies.length === 0
      ? route.fallback()
      : fulfillProto(route, GetSessionResponseSchema, {
          sessionDetail: {
            session: ADDRESS,
            events: [
              { eventId: 'a', contentJson: part('functionCall', 'q0') },
              { eventId: 'b', contentJson: part('functionResponse', 'q0') },
            ],
          },
        })
  )
  await field(page, 'Ship it?').press('Enter')
  await expect(
    panel(page).getByText('the run did not go on.', { exact: false })
  ).toBeVisible()
  await expect(
    panel(page).getByRole('link', { name: 'See what happened' })
  ).toHaveAttribute('href', /\/sessions\/detail\?.*sid=/)
  await expect(panel(page).getByRole('textbox')).toHaveCount(0)
})

test('Enter that confirms composed text does not send', async ({ page }) => {
  const state = await openRun(page, { questions: ['要发布吗？'] })
  const answer = field(page, '要发布吗？')
  await answer.fill('可以')
  await answer.dispatchEvent('keydown', { key: 'Enter', keyCode: 229 })
  await answer.dispatchEvent('keydown', { key: 'Enter', isComposing: true })
  await expect(answer).toHaveValue('可以')
  expect(state.replies).toEqual([])
  await answer.press('Enter')
  await expect(panel(page).getByText('Success', { exact: true })).toBeVisible()
})
