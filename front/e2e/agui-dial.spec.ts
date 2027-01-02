import { expect, test, type Page } from '@playwright/test'
import { ListModelProvidersResponseSchema } from '../src/gen/agents/v1/agent_service_pb'
import { aguiSession, sendMessage, setupAGUI, sse } from './support/agui'
import { fulfillProto } from './support/connect'

// The dial picks the agent and the model of a chat (DialPicker): in the place
// above the composer, by the arrow keys, by typing, or by turning the tape.

const reply = (runId: string, text: string) =>
  sse([
    { type: 'RUN_STARTED', threadId: 't', runId },
    { type: 'TEXT_MESSAGE_START', messageId: runId, role: 'assistant' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: runId, delta: text },
    { type: 'TEXT_MESSAGE_END', messageId: runId },
    { type: 'RUN_FINISHED', threadId: 't', runId },
  ])

const trigger = (page: Page) =>
  page.getByRole('combobox', { name: 'Chat model' })
const search = (page: Page) =>
  page.getByRole('combobox', { name: 'Search models' })
const tape = (page: Page) => page.getByRole('listbox', { name: 'Models' })
const current = (page: Page) =>
  tape(page).getByRole('option', { selected: true })
const use = (page: Page) => page.getByRole('button', { name: 'Use', exact: true })
const sendButton = (page: Page) => page.getByRole('button', { name: 'Send' })
const message = (page: Page) => page.getByRole('textbox', { name: /^Message/ })

// The tape reads: Agent default model, alpha, beta (First), gamma (Second).
async function open(page: Page, runs: string[] = []) {
  const fixture = await setupAGUI(page, { runs })
  await page.route(
    '**/api/agents.v1.ModelProviderService/ListModelProviders',
    (route) =>
      fulfillProto(route, ListModelProvidersResponseSchema, {
        modelProviders: [
          { name: 'Second', type: 'openai', models: [{ name: 'gamma' }] },
          {
            name: 'First',
            type: 'openai',
            models: [{ name: 'beta' }, { name: 'alpha' }],
          },
        ],
      })
  )
  await page.goto('/chat?agent=streamer-id', { waitUntil: 'networkidle' })
  return fixture
}

test.describe('Chat dial', () => {
  test('arrow keys turn it, and Enter picks and returns to the message', async ({
    page,
  }) => {
    const fixture = await open(page, [reply('r1', 'Done.')])
    await message(page).fill('Half a thought')
    await trigger(page).click()

    await expect(search(page)).toBeFocused()
    await expect(current(page)).toHaveAccessibleName('Agent default model')
    await expect(use(page)).toBeVisible()
    await expect(sendButton(page)).toBeHidden()

    await page.keyboard.press('ArrowRight')
    await page.keyboard.press('ArrowRight')
    await expect(current(page)).toHaveAccessibleName('beta · First')
    // The line under the message follows the needle.
    await expect(trigger(page)).toContainText('beta')
    await page.keyboard.press('End')
    await page.keyboard.press('ArrowRight')
    await expect(current(page)).toHaveAccessibleName('gamma · Second')
    await page.keyboard.press('ArrowLeft')
    await page.keyboard.press('Enter')

    await expect(tape(page)).toHaveCount(0)
    await expect(trigger(page)).toContainText('beta')
    // Enter picked; it sent nothing, and the message is still there.
    expect(fixture.requests).toEqual([])
    await expect(message(page)).toBeFocused()
    await expect(message(page)).toHaveValue('Half a thought')

    await page.keyboard.press('Enter')
    await expect(page.getByText('Done.')).toBeVisible()
    expect(fixture.requests[0].forwardedProps).toMatchObject({
      butterModel: { override: 'beta' },
    })
  })

  test('typing keeps what matches, by model and by provider', async ({
    page,
  }) => {
    await open(page)
    await trigger(page).click()
    await page.keyboard.type('second')
    await expect(tape(page).getByRole('option')).toHaveCount(1)
    await expect(current(page)).toHaveAccessibleName('gamma · Second')

    await page.keyboard.type('x')
    await expect(page.getByText('No models match “secondx”.')).toBeVisible()
    await expect(use(page)).toBeDisabled()
    await page.keyboard.press('Enter')
    await expect(search(page)).toBeVisible()

    await page.keyboard.press('Backspace')
    await use(page).click()
    await expect(trigger(page)).toContainText('gamma')
  })

  test('leaving it picks nothing', async ({ page }) => {
    await open(page)
    for (const leave of [
      () => page.keyboard.press('Escape'),
      () => page.mouse.click(700, 120),
      () => trigger(page).click(),
    ]) {
      await trigger(page).click()
      await page.keyboard.press('ArrowRight')
      await expect(trigger(page)).toContainText('alpha')
      await leave()
      await expect(tape(page)).toHaveCount(0)
      await expect(trigger(page)).toContainText('Default model')
      await expect(sendButton(page)).toBeVisible()
    }
  })

  test('dragging the tape turns it without picking', async ({ page }) => {
    await open(page)
    await trigger(page).click()
    const box = (await tape(page).boundingBox())!
    const y = box.y + box.height / 2
    const x = box.x + box.width / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    // Two options of 128px, and a bit short of it: it comes to rest on one.
    await page.mouse.move(x - 240, y, { steps: 8 })
    await expect(current(page)).toHaveAccessibleName('beta · First')
    await page.mouse.up()

    await expect
      .poll(() => tape(page).evaluate((el) => Math.round(el.scrollLeft)))
      .toBe(256)
    await expect(current(page)).toHaveAccessibleName('beta · First')
    await use(page).click()
    await expect(trigger(page)).toContainText('beta')
  })

  test('works the same with reduced motion', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await open(page)
    await trigger(page).click()
    await page.keyboard.press('End')
    await expect(current(page)).toHaveAccessibleName('gamma · Second')
    await page.keyboard.press('Enter')
    await expect(tape(page)).toHaveCount(0)
    await expect(trigger(page)).toContainText('gamma')
  })
})

test.describe('Chat dial on a touch screen', () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 390, height: 780 },
  })

  test('leaves the keyboard down, and a tap elsewhere closes it', async ({
    page,
  }) => {
    await open(page)
    await trigger(page).tap()
    await expect(tape(page)).toBeVisible()
    await expect(search(page)).not.toBeFocused()

    await page.touchscreen.tap(195, 90)
    await expect(tape(page)).toHaveCount(0)
    await expect(trigger(page)).toContainText('Default model')

    await trigger(page).tap()
    await tape(page).getByRole('option', { name: 'alpha · First' }).tap()
    await expect(trigger(page)).toContainText('alpha')
    await expect(message(page)).not.toBeFocused()
  })
})

test('a long thread opens at its end, and follows a reply there', async ({
  page,
}) => {
  const lines = (n: number, word: string) =>
    Array.from({ length: n }, (_, i) => `${word} ${i + 1}.`).join('\n\n')
  await setupAGUI(page, {
    runs: [reply('r1', lines(40, 'Later'))],
    sessions: [aguiSession('long', 'Long one', { agentId: 'streamer-id' })],
    historyByThread: {
      long: {
        body: {
          threadId: 'long',
          messages: [
            { id: 'u1', role: 'user', content: 'Count' },
            { id: 'a1', role: 'assistant', content: lines(40, 'Earlier') },
          ],
          interrupts: [],
          surfaces: [],
        },
      },
    },
  })
  await page.goto('/chat?thread=long')
  await expect(page.getByText('Earlier 40.')).toBeInViewport()

  await page.getByText('Earlier 40.').hover()
  await page.mouse.wheel(0, -2000)
  await expect(page.getByText('Earlier 1.', { exact: true })).toBeInViewport()
  await page
    .getByRole('button', { name: 'Scroll to the latest message' })
    .click()
  await expect(page.getByText('Earlier 40.')).toBeInViewport()

  await sendMessage(page, 'Go on')
  await expect(page.getByText('Later 40.')).toBeInViewport()
})
