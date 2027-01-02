import { expect, test, type Page } from '@playwright/test'
import {
  aguiSession,
  refusedRun,
  sendMessage as send,
  setupAGUI,
  sse,
  threadInURL,
  type RunResponse,
  type SnapshotResponse,
} from './support/agui'
import { followUsageLink } from './support/quotas'

// A run that a limit of the workspace refuses leaves nothing on the server
// (ADR-0024), so Chat reads the thread again: the refused turn goes, and the
// question that it answered is open again. The notice still has the input.

// A 1×1 PNG.
const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='

const notice = (page: Page) =>
  page.getByRole('alert').filter({ hasText: 'This run did not start' })
const restoreButton = (page: Page) =>
  page.getByRole('button', { name: 'Restore input' })
const composer = (page: Page) => page.getByRole('textbox', { name: /^Message/ })
const question = (page: Page) =>
  page.getByRole('group', { name: 'Which version?' })
const sentMessages = (page: Page) => page.locator('[data-message-role="user"]')
const toasts = (page: Page) => page.locator('[data-sonner-toast]')

function finished(runId: string, text: string) {
  return sse([
    { type: 'RUN_STARTED', threadId: 't', runId },
    { type: 'TEXT_MESSAGE_START', messageId: `a-${runId}`, role: 'assistant' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: `a-${runId}`, delta: text },
    { type: 'TEXT_MESSAGE_END', messageId: `a-${runId}` },
    { type: 'RUN_FINISHED', threadId: 't', runId },
  ])
}

const interrupt = {
  id: 'int-1',
  reason: 'human_input',
  message: 'Which version?',
}

// paused is a run that streams some text, then asks the question.
const paused = sse([
  { type: 'RUN_STARTED', threadId: 't', runId: 'r1' },
  { type: 'TEXT_MESSAGE_START', messageId: 'a-r1', role: 'assistant' },
  { type: 'TEXT_MESSAGE_CONTENT', messageId: 'a-r1', delta: 'One thing.' },
  { type: 'TEXT_MESSAGE_END', messageId: 'a-r1' },
  {
    type: 'RUN_FINISHED',
    threadId: 't',
    runId: 'r1',
    outcome: { type: 'interrupt', interrupts: [interrupt] },
  },
])

// The thread t-trip as the server has it after that run, under IDs of its own.
const pausedHistory: SnapshotResponse = {
  body: {
    threadId: 't-trip',
    messages: [
      { id: 'h-u1', role: 'user', content: 'deploy' },
      { id: 'h-a1', role: 'assistant', content: 'One thing.' },
    ],
    interrupts: [interrupt],
    surfaces: [],
  },
}

const setup = (page: Page, runs: RunResponse[], history?: SnapshotResponse) =>
  setupAGUI(page, {
    runs,
    sessions: [aguiSession('t-trip', 'Trip plan', { agentId: 'streamer-id' })],
    historyByThread: history && { 't-trip': history },
  })

const open = (page: Page) =>
  page.goto('/chat?thread=t-trip', { waitUntil: 'networkidle' })

async function pickImage(page: Page) {
  const chooser = page.waitForEvent('filechooser')
  await page.getByRole('button', { name: 'Attach images' }).click()
  await (
    await chooser
  ).setFiles({
    name: 'map.png',
    mimeType: 'image/png',
    buffer: Buffer.from(PNG, 'base64'),
  })
}

test.describe('Chat runs that a limit refused', () => {
  test('a refused answer leaves its question open, to be answered again', async ({
    page,
  }) => {
    const fixture = await setup(
      page,
      [refusedRun(), refusedRun(), finished('r2', 'Deployed.')],
      pausedHistory
    )
    await open(page)
    await question(page).getByRole('textbox').fill('2.4.1')
    await question(page).getByRole('button', { name: 'Answer' }).click()

    await expect(notice(page)).toContainText('2.4.1')
    await expect(question(page)).toBeVisible()
    await expect(sentMessages(page)).toHaveText([/deploy/])

    // Restored, it answers the question from the composer.
    await restoreButton(page).click()
    await expect(composer(page)).toHaveValue('2.4.1')
    await composer(page).press('Enter')
    await expect(notice(page)).toContainText('2.4.1')
    await expect(question(page)).toBeVisible()
    await expect(sentMessages(page)).toHaveText([/deploy/])

    await question(page).getByRole('textbox').fill('2.4.2')
    await question(page).getByRole('button', { name: 'Answer' }).click()
    await expect(page.getByText('Deployed.')).toBeVisible()
    await expect(notice(page)).toHaveCount(0)
    await expect(question(page)).toHaveCount(0)
    await expect(sentMessages(page)).toHaveText([/deploy/, /2\.4\.2/])
    await expect(toasts(page)).toHaveCount(0)

    expect(fixture.requests.map(({ resume }) => resume)).toEqual([
      [{ interruptId: 'int-1', status: 'resolved', payload: '2.4.1' }],
      undefined,
      [{ interruptId: 'int-1', status: 'resolved', payload: '2.4.2' }],
    ])
  })

  // A message from the composer answers the oldest question, whichever the
  // text was for.
  test('an answer to another than the oldest question is not put into the composer', async ({
    page,
  }) => {
    const other = { ...interrupt, id: 'int-2', message: 'Which city?' }
    const fixture = await setup(
      page,
      [refusedRun(), refusedRun(), finished('r2', 'Noted.')],
      { body: { ...pausedHistory.body, interrupts: [interrupt, other] } }
    )
    await open(page)
    const city = page.getByRole('group', { name: 'Which city?' })
    for (const ask of [city, question(page)]) {
      await ask.getByRole('textbox').fill('Lisbon')
      await ask.getByRole('button', { name: 'Answer' }).click()
      await expect(notice(page)).toContainText('Lisbon')
      await expect(city).toBeVisible()
      await expect(question(page)).toBeVisible()
      await expect(restoreButton(page)).toBeVisible({ visible: ask !== city })
    }

    await city.getByRole('textbox').fill('Lisbon')
    await city.getByRole('button', { name: 'Answer' }).click()
    await expect(page.getByText('Noted.')).toBeVisible()
    expect(fixture.requests.map(({ resume }) => resume)).toMatchObject([
      [{ interruptId: 'int-2', payload: 'Lisbon' }],
      [{ interruptId: 'int-1', payload: 'Lisbon' }],
      [{ interruptId: 'int-2', payload: 'Lisbon' }],
    ])
  })

  test('the same holds for a question of a run on this page, and an answer with an image', async ({
    page,
  }) => {
    const fixture = await setup(page, [
      paused,
      refusedRun(),
      finished('r2', 'Deployed.'),
    ])
    await open(page)
    await send(page, 'deploy')
    await expect(question(page)).toBeVisible()
    fixture.historyByThread = { 't-trip': pausedHistory }
    await pickImage(page)
    await send(page, 'It is this one')

    await expect(notice(page)).toContainText('It is this one · 1 image')
    await expect(question(page)).toBeVisible()
    await expect(sentMessages(page)).toHaveText([/deploy/])
    await restoreButton(page).click()
    await expect(page.getByRole('img', { name: 'image-1.png' })).toBeVisible()
    await composer(page).press('Enter')
    await expect(page.getByText('Deployed.')).toBeVisible()
    await expect(toasts(page)).toHaveCount(0)
    expect(fixture.requests).toHaveLength(3)
    const contents = fixture.requests.map(({ messages }) =>
      (messages as Array<{ content: unknown }>).map(({ content }) => content)
    )
    expect(contents[2]).toEqual(contents[1])
  })

  test('refused messages do not stay in the conversation', async ({ page }) => {
    await setup(page, [refusedRun(), refusedRun(), finished('r2', 'Calm.')], {
      body: {
        threadId: 't-trip',
        messages: [
          { id: 'h-u1', role: 'user', content: 'How are the hills?' },
          { id: 'h-a1', role: 'assistant', content: 'Green.' },
        ],
        interrupts: [],
        surfaces: [],
      },
    })
    await open(page)
    await send(page, 'And now the sea')
    await expect(notice(page)).toContainText('And now the sea')
    await expect(sentMessages(page)).toHaveText([/hills/])
    await send(page, 'And the sea, please')
    await expect(notice(page)).toContainText('And the sea, please')
    await expect(sentMessages(page)).toHaveText([/hills/])

    await restoreButton(page).click()
    await composer(page).press('Enter')
    await expect(page.getByText('Calm.')).toBeVisible()
    await expect(sentMessages(page)).toHaveText([/hills/, /And the sea/])
    await expect(page.getByText('Green.')).toBeVisible()
  })

  test('a refused new thread keeps its input, and can be tried again', async ({
    page,
  }) => {
    const fixture = await setupAGUI(page, {
      runs: [refusedRun(), finished('r1', 'Gladly.')],
    })
    await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
    await pickImage(page)
    await send(page, 'plan the trip')

    await expect(notice(page)).toContainText('plan the trip · 1 image')
    await expect(sentMessages(page)).toHaveCount(0)
    // The page looked for the session of the thread, which does not exist.
    await expect.poll(() => fixture.sessionCalls.gets.length).toBeGreaterThan(1)
    await expect(page.getByText('Thread not found')).toHaveCount(0)

    await restoreButton(page).click()
    await expect(page.getByRole('img', { name: 'image-1.png' })).toBeVisible()
    await composer(page).press('Enter')
    await expect(page.getByText('Gladly.')).toBeVisible()
    await expect(sentMessages(page)).toHaveCount(1)
    expect(fixture.requests[1].threadId).toBe(fixture.requests[0].threadId)
  })

  test('the usage page opens beside the input', async ({ page }) => {
    await setupAGUI(page, { runs: [refusedRun()] })
    await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
    await send(page, 'plan the trip')

    await followUsageLink(notice(page))
    await restoreButton(page).click()
    await expect(composer(page)).toHaveValue('plan the trip')
  })

  test('a thread that was refused can be deleted', async ({ page }) => {
    await setupAGUI(page, { runs: [refusedRun()] })
    await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
    await send(page, 'plan the trip')
    await expect(notice(page)).toBeVisible()

    await page.getByRole('button', { name: 'Thread options' }).click()
    await page.getByRole('menuitem', { name: 'Delete thread' }).click()
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Delete' })
      .click()
    await expect(toasts(page)).toHaveText(['Thread deleted'])
    expect(threadInURL(page)).toBeNull()
  })

  test('a conversation that cannot be read again stays usable', async ({
    page,
  }) => {
    const fixture = await setup(
      page,
      [refusedRun(), finished('r2', 'Deployed.')],
      pausedHistory
    )
    await open(page)
    fixture.historyByThread = {
      't-trip': { status: 503, body: { error: 'thread unavailable' } },
    }
    const read = page.waitForResponse((r) => r.status() === 503)
    await question(page).getByRole('textbox').fill('2.4.1')
    await question(page).getByRole('button', { name: 'Answer' }).click()
    await expect(notice(page)).toBeVisible()
    await read

    await expect(page.getByText('One thing.')).toBeVisible()
    await restoreButton(page).click()
    await composer(page).press('Enter')
    await expect(page.getByText('Deployed.')).toBeVisible()
    await expect(toasts(page)).toHaveCount(0)
  })

  test('a late read does not replace what came after it', async ({ page }) => {
    const fixture = await setup(
      page,
      [refusedRun(), finished('r2', 'Deployed.')],
      pausedHistory
    )
    await open(page)
    let answer = () => {}
    const held = new Promise<void>((resolve) => (answer = resolve))
    await page.route('**/threads/t-trip/messages', async (route) => {
      await held
      await route.fallback()
    })
    const read = page.waitForRequest('**/threads/t-trip/messages')
    await question(page).getByRole('textbox').fill('2.4.1')
    await question(page).getByRole('button', { name: 'Answer' }).click()
    await read

    await send(page, '2.4.2')
    await expect(page.getByText('Deployed.')).toBeVisible()
    const late = page.waitForResponse('**/threads/t-trip/messages')
    answer()
    await (await late).finished()
    await page.waitForTimeout(200)
    await expect(page.getByText('Deployed.')).toBeVisible()
    await expect(question(page)).toHaveCount(0)
    expect(fixture.requests).toHaveLength(2)
  })

  test('a failed answer does not block the thread', async ({ page }) => {
    const fixture = await setup(page, [
      paused,
      sse([
        { type: 'RUN_STARTED', threadId: 't', runId: 'r2' },
        { type: 'RUN_ERROR', message: 'model exploded' },
      ]),
      finished('r3', 'Deployed.'),
    ])
    await open(page)
    await send(page, 'deploy')
    await question(page).getByRole('textbox').fill('2.4.1')
    await question(page).getByRole('button', { name: 'Answer' }).click()
    await expect(page.getByText('This run failed')).toBeVisible()

    await send(page, 'try again')
    await expect(page.getByText('Deployed.')).toBeVisible()
    expect(fixture.requests).toHaveLength(3)
    expect(fixture.requests[2]).not.toHaveProperty('resume')
  })
})
