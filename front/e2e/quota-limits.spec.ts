import { expect, test, type Page } from '@playwright/test'
import type { QuotaResource } from '../src/gen/agents/v1/quota_pb'
import {
  GIB,
  MIB,
  Resource,
  setupQuotas,
  type FakeWorkspace,
} from './support/quotas'

const LABELS: Array<[QuotaResource, string, string]> = [
  [Resource.WORKSPACES_PER_USER, 'Workspaces per user', '3'],
  [Resource.AGENTS, 'Agents', '50'],
  [Resource.AUTOMATIONS, 'Automations', '20'],
  [Resource.SKILLS, 'Skills', '50'],
  [Resource.CONCURRENT_RUNS, 'Runs at the same time', '5'],
  [Resource.RUNS_PER_DAY, 'Runs in 24 hours', '500'],
  [Resource.STORAGE_BYTES, 'Storage', '1 GiB'],
]

async function open(
  page: Page,
  fixture: Parameters<typeof setupQuotas>[1] = {}
) {
  const state = await setupQuotas(page, fixture)
  await page.goto('/admin/quotas')
  // The dev server can take longer for a page's first load than an expect waits.
  await page.getByRole('heading', { level: 1 }).waitFor()
  return state
}

const globalForm = (page: Page) =>
  page.getByRole('form', { name: 'Global limits' })

type Scope = ReturnType<typeof globalForm>

const choice = (scope: Scope, label: string) =>
  scope.getByRole('combobox', { name: label, exact: true })
const amount = (scope: Scope, label: string) =>
  scope.getByRole('textbox', { name: `${label}, at most` })
const saveIn = (scope: Scope) =>
  scope.getByRole('button', { name: 'Save limits' })

async function choose(scope: Scope, label: string, option: string | RegExp) {
  await choice(scope, label).click()
  await scope.page().getByRole('option', { name: option, exact: true }).click()
}

const row = (page: Page, workspace: string) =>
  page.getByRole('row').filter({ hasText: workspace })

// The dialog that asks before a limit goes below what is in use.
const warning = (page: Page) =>
  page.getByRole('alertdialog', { name: 'Lower these limits?' })

const workspace = (
  name: string,
  used: FakeWorkspace['used'],
  own?: FakeWorkspace['own']
): FakeWorkspace => ({ id: name.toLowerCase(), name, used, own })

test('shows every limit with its recommended value, and saves only what changed', async ({
  page,
}) => {
  const state = await open(page, {
    limits: { [Resource.AGENTS]: 30, [Resource.STORAGE_BYTES]: 1.5 * GIB },
  })
  const form = globalForm(page)
  for (const [resource, label, recommended] of LABELS) {
    await expect(
      form.getByRole('group', { name: label, exact: true })
    ).toContainText(`Recommended: ${recommended}`)
    await expect(choice(form, label)).toHaveText(
      resource in state.limits ? 'At most' : 'Unlimited'
    )
  }
  await expect(amount(form, 'Agents')).toHaveValue('30')
  await expect(amount(form, 'Storage')).toHaveValue('1.5')
  await expect(saveIn(form)).toBeDisabled()

  await choose(form, 'Agents', 'Unlimited')
  // The recommended value is filled in, and nothing is saved by that.
  await choose(form, 'Skills', 'At most')
  await expect(amount(form, 'Skills')).toHaveValue('50')
  await amount(form, 'Storage').fill('2000')
  await choose(form, 'Storage, unit', 'MiB')
  // Back to what it was: no change.
  await choose(form, 'Automations', 'At most')
  await choose(form, 'Automations', 'Unlimited')
  expect(state.updates).toEqual([])

  await saveIn(form).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  expect(state.updates).toEqual([
    {
      [Resource.AGENTS]: null,
      [Resource.SKILLS]: 50,
      [Resource.STORAGE_BYTES]: 2000 * MIB,
    },
  ])
  await expect(amount(form, 'Skills')).toHaveValue('50')
  await expect(saveIn(form)).toBeDisabled()
})

test('a new global limit holds at once for workspaces without their own', async ({
  page,
}) => {
  await open(page, {
    limits: { [Resource.AGENTS]: 50 },
    workspaces: [
      workspace('Acme', { [Resource.AGENTS]: 12 }),
      workspace('Beta', { [Resource.AGENTS]: 12 }, { [Resource.AGENTS]: 100 }),
    ],
  })
  await expect(row(page, 'Acme')).toContainText('12 of 50')
  await expect(row(page, 'Acme')).not.toContainText('Own limit')
  await expect(row(page, 'Beta')).toContainText('12 of 100')
  await expect(row(page, 'Beta')).toContainText('Own limit')

  await amount(globalForm(page), 'Agents').fill('15')
  await amount(globalForm(page), 'Agents').press('Enter')
  await expect(row(page, 'Acme')).toContainText('12 of 15')
  await expect(row(page, 'Beta')).toContainText('12 of 100')
  // Nobody uses more, so nobody is asked.
  await expect(warning(page)).toHaveCount(0)
})

test('asks before a limit goes below what workspaces use, and names all of them', async ({
  page,
}) => {
  // More than one page of the server's answer.
  const many = Array.from({ length: 5 }, (_, i) =>
    workspace(`Team${i}`, {
      [Resource.AGENTS]: 30 + i,
      [Resource.STORAGE_BYTES]: 100 * MIB,
    })
  )
  const state = await open(page, {
    pageSize: 2,
    limits: { [Resource.AGENTS]: 50, [Resource.SKILLS]: 5 },
    workspaces: [
      workspace('Acme', {
        [Resource.AGENTS]: 20,
        [Resource.STORAGE_BYTES]: 700 * MIB,
      }),
      ...many,
      // Uses more storage, and more agents, but those by its own limit.
      workspace(
        'Own',
        { [Resource.AGENTS]: 90, [Resource.STORAGE_BYTES]: GIB },
        { [Resource.AGENTS]: 100 }
      ),
    ],
  })
  const form = globalForm(page)
  await amount(form, 'Agents').fill('20')
  await choose(form, 'Storage', 'At most')
  await amount(form, 'Storage').fill('512')
  await choose(form, 'Storage, unit', 'MiB')
  await amount(form, 'Skills').fill('8') // raised
  await saveIn(form).click()

  // Only those that are lowered are asked for.
  expect(state.proposals.at(-1)).toEqual({
    [Resource.AGENTS]: 20,
    [Resource.STORAGE_BYTES]: 512 * MIB,
  })
  const agents = warning(page).getByRole('list', {
    name: 'Workspaces over the limit: Agents',
  })
  await expect(agents.getByRole('listitem')).toHaveText([
    'Team0 team030',
    'Team1 team131',
    'Team2 team232',
    'Team3 team333',
    'Team4 team434',
  ])
  await expect(warning(page)).toContainText('5 workspaces use more')
  await expect(warning(page)).toContainText('Agents: 20 (was 50)')
  await expect(warning(page)).toContainText(
    'Nothing is deleted there, but nothing new can be added'
  )
  const storage = warning(page).getByRole('list', {
    name: 'Workspaces over the limit: Storage',
  })
  await expect(storage.getByRole('listitem')).toHaveText([
    'Acme acme700 MiB',
    'Own own1 GiB',
  ])
  await expect(warning(page)).toContainText('Storage: 512 MiB (was Unlimited)')
  await expect(warning(page)).toContainText(
    'no more files and images can be saved. Files that exist may not be changeable either'
  )

  // Nothing is saved until it is confirmed, and the changes stay.
  await warning(page).getByRole('button', { name: 'Cancel' }).click()
  await expect(warning(page)).toHaveCount(0)
  expect(state.updates).toEqual([])
  await expect(amount(form, 'Agents')).toHaveValue('20')

  await saveIn(form).click()
  await warning(page).getByRole('button', { name: 'Save anyway' }).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  await expect(warning(page)).toHaveCount(0)
  expect(state.updates).toEqual([
    {
      [Resource.AGENTS]: 20,
      [Resource.SKILLS]: 8,
      [Resource.STORAGE_BYTES]: 512 * MIB,
    },
  ])
})

test('says what a lower limit means for runs, and for users without naming them', async ({
  page,
}) => {
  const state = await open(page, {
    limits: { [Resource.WORKSPACES_PER_USER]: 5 },
    workspaces: [workspace('Acme', { [Resource.RUNS_PER_DAY]: 700 })],
  })
  const form = globalForm(page)
  await amount(form, 'Workspaces per user').fill('3')
  await saveIn(form).click()
  await expect(warning(page)).toContainText(
    'Users who created more than that keep their workspaces, but cannot create another one. Who they are is not shown here.'
  )
  // The server knows nothing of users, so it is not asked.
  expect(state.proposals).toEqual([])
  await page.keyboard.press('Escape')

  await choose(form, 'Runs in 24 hours', 'At most')
  await saveIn(form).click()
  await expect(warning(page)).toContainText('Acme acme700')
  await expect(warning(page)).toContainText(
    'Runs that are going on are not stopped'
  )
  expect(state.updates).toEqual([])
})

test('without an answer about who uses more, nothing is saved', async ({
  page,
}) => {
  const state = await open(page, { limits: { [Resource.AGENTS]: 50 } })
  const form = globalForm(page)
  await amount(form, 'Agents').fill('20')
  state.fails.add('ListWorkspaceUsage')
  await saveIn(form).click()
  await expect(form.getByRole('alert')).toContainText('Nothing was saved')
  await expect(form.getByRole('alert')).toContainText('the database is away')
  expect(state.updates).toEqual([])

  state.fails.clear()
  await saveIn(form).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  await expect(form.getByRole('alert')).toHaveCount(0)
})

test('a failure to save keeps the changes, and is told once', async ({
  page,
}) => {
  const state = await open(page, { fails: new Set(['UpdateQuotaLimits']) })
  const form = globalForm(page)
  await choose(form, 'Agents', 'At most')
  await saveIn(form).click()
  await expect(form.getByRole('alert')).toContainText(
    'The limits were not saved'
  )
  await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)
  await expect(amount(form, 'Agents')).toHaveValue('50')

  state.fails.clear()
  await saveIn(form).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  expect(state.updates).toEqual([{ [Resource.AGENTS]: 50 }])
})

test('takes only numbers, and can discard the changes', async ({ page }) => {
  const state = await open(page, {
    limits: { [Resource.AGENTS]: 50, [Resource.STORAGE_BYTES]: GIB },
  })
  const form = globalForm(page)
  for (const [label, value] of [
    ['Agents', '1.5'],
    ['Agents', '-1'],
    ['Agents', ''],
    ['Storage', 'a lot'],
  ]) {
    await amount(form, label).fill(value)
    await saveIn(form).click()
    await expect(amount(form, label)).toBeFocused()
    await expect(amount(form, label)).toHaveJSProperty('validity.valid', false)
    await form.getByRole('button', { name: 'Discard changes' }).click()
  }
  await expect(amount(form, 'Agents')).toHaveValue('50')
  await expect(amount(form, 'Storage')).toHaveValue('1')
  await expect(saveIn(form)).toBeDisabled()

  // Zero is a limit.
  await amount(form, 'Agents').fill('0')
  await saveIn(form).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  expect(state.updates).toEqual([{ [Resource.AGENTS]: 0 }])
})

test('a workspace gets limits of its own, and follows the global ones again', async ({
  page,
}) => {
  const state = await open(page, {
    limits: { [Resource.AGENTS]: 50 },
    workspaces: [
      workspace(
        'Acme',
        { [Resource.AGENTS]: 34, [Resource.SKILLS]: 4 },
        { [Resource.SKILLS]: 10 }
      ),
      workspace('Beta', {}),
    ],
  })
  const edit = page.getByRole('button', { name: 'Edit limits of Acme' })
  await edit.click()
  const dialog = page.getByRole('dialog', { name: 'Limits of Acme' })
  const fields = dialog.locator('form')
  await expect(choice(fields, 'Agents')).toHaveText('Global limit (50)')
  await expect(choice(fields, 'Storage')).toHaveText('Global limit (Unlimited)')
  await expect(amount(fields, 'Skills')).toHaveValue('10')
  await expect(
    fields.getByRole('group', { name: 'Agents', exact: true })
  ).toContainText('34 in use')
  // Workspaces per user have only a global limit.
  await expect(choice(fields, 'Workspaces per user')).toHaveCount(0)

  await choose(fields, 'Skills', /^Global limit/)
  await choose(fields, 'Automations', 'Unlimited')
  await choose(fields, 'Agents', 'At most')
  await amount(fields, 'Agents').fill('20')
  await saveIn(fields).click()

  await expect(warning(page)).toContainText('Agents: 20 (was 50)')
  await expect(warning(page).getByRole('listitem')).toHaveText(['Acme acme34'])
  await warning(page).getByRole('button', { name: 'Cancel' }).click()
  expect(state.updates).toEqual([])

  await saveIn(fields).click()
  await warning(page).getByRole('button', { name: 'Save anyway' }).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await expect(edit).toBeFocused()
  expect(state.updates).toEqual([
    {
      workspace: 'acme',
      limits: { [Resource.AGENTS]: 20, [Resource.AUTOMATIONS]: null },
      followGlobal: [Resource.SKILLS],
    },
  ])
  await expect(row(page, 'Acme')).toContainText('34 of 20')
  await expect(row(page, 'Acme').getByText('Own limit')).toHaveCount(2)
  await expect(row(page, 'Beta').getByText('Own limit')).toHaveCount(0)
})

test('going back to a lower global limit is asked about, too', async ({
  page,
}) => {
  await open(page, {
    limits: { [Resource.AGENTS]: 50 },
    workspaces: [
      workspace('Acme', { [Resource.AGENTS]: 80 }, { [Resource.AGENTS]: 100 }),
    ],
  })
  await page.getByRole('button', { name: 'Edit limits of Acme' }).click()
  const fields = page.getByRole('dialog').locator('form')
  await choose(fields, 'Agents', 'Global limit (50)')
  await saveIn(fields).click()
  await expect(warning(page)).toContainText('Agents: 50 (was 100)')
})

test('a failure to save the limits of a workspace stays in the dialog', async ({
  page,
}) => {
  const state = await open(page, {
    workspaces: [workspace('Acme', { [Resource.AGENTS]: 8 })],
    fails: new Set(['UpdateWorkspaceQuotaLimits']),
  })
  await page.getByRole('button', { name: 'Edit limits of Acme' }).click()
  const fields = page.getByRole('dialog').locator('form')
  await choose(fields, 'Agents', 'At most')
  await amount(fields, 'Agents').fill('5')
  await saveIn(fields).click()
  await warning(page).getByRole('button', { name: 'Save anyway' }).click()
  await expect(warning(page)).toHaveCount(0)
  await expect(fields.getByRole('alert')).toContainText(
    'The limits were not saved'
  )
  await expect(amount(fields, 'Agents')).toHaveValue('5')
  await expect(page.locator('[data-sonner-toast]')).toHaveCount(0)
  expect(state.updates).toEqual([])
})

test('pages through the workspaces', async ({ page }) => {
  await open(page, {
    pageSize: 2,
    workspaces: ['Acme', 'Beta', 'Gamma'].map((name) => workspace(name, {})),
  })
  await expect(row(page, 'Beta')).toBeVisible()
  await expect(row(page, 'Gamma')).toHaveCount(0)
  const pages = page.getByRole('navigation', { name: 'Pages of workspaces' })
  await pages.getByRole('button', { name: 'Next page' }).click()
  await expect(row(page, 'Gamma')).toBeVisible()
  await expect(row(page, 'Acme')).toHaveCount(0)
  await expect(pages.getByRole('button', { name: 'Next page' })).toBeDisabled()
  await pages.getByRole('button', { name: 'Previous page' }).click()
  await expect(row(page, 'Acme')).toBeVisible()
})

test('limits and workspaces that cannot be loaded can be tried again', async ({
  page,
}) => {
  const state = await open(page, { fails: new Set(['GetQuotaLimits']) })
  const error = page.getByRole('alert')
  await expect(error).toContainText('The limits could not be loaded')
  state.fails = new Set(['ListWorkspaceUsage'])
  await error.getByRole('button', { name: 'Try again' }).click()

  await expect(globalForm(page)).toBeVisible()
  await expect(error).toContainText('The workspaces could not be loaded')
  state.fails.clear()
  await error.getByRole('button', { name: 'Try again' }).click()
  await expect(row(page, 'Default')).toBeVisible()
  await expect(error).toHaveCount(0)
})

test('the limits can be changed with the keyboard alone', async ({ page }) => {
  const state = await open(page, {
    workspaces: [workspace('Acme', { [Resource.AGENTS]: 60 })],
  })
  const form = globalForm(page)
  await choice(form, 'Agents').focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('option', { name: 'Unlimited' })).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('option', { name: 'At most' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(choice(form, 'Agents')).toHaveText('At most')
  await page.keyboard.press('Tab')
  await expect(amount(form, 'Agents')).toBeFocused()
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.type('40')
  await page.keyboard.press('Enter')

  await expect(warning(page)).toBeVisible()
  // The safe choice has the focus.
  await expect(
    warning(page).getByRole('button', { name: 'Cancel' })
  ).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(form).toBeFocused()
  expect(state.updates).toEqual([])

  await amount(form, 'Agents').press('Enter')
  await expect(warning(page)).toBeVisible()
  await page.keyboard.press('Tab')
  await page.keyboard.press('Enter')
  await expect(page.getByText('Limits saved')).toBeVisible()
  await expect(form).toBeFocused()
  expect(state.updates).toEqual([{ [Resource.AGENTS]: 40 }])
})

test('a long name does not push the other columns out of sight', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page, {
    workspaces: [
      workspace('Everything about the sea '.repeat(4).trim(), {}),
      workspace('Word'.repeat(24), {}),
      workspace('Small', {}),
    ],
  })
  await expect(row(page, 'Small')).toBeVisible()
  const cutOff = await page
    .getByRole('table')
    .evaluate(
      ({ scrollWidth, parentElement }) =>
        scrollWidth - parentElement!.clientWidth
    )
  expect(cutOff).toBeLessThanOrEqual(0)
})

test('the administration fits a phone', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  const state = await open(page, {
    limits: { [Resource.STORAGE_BYTES]: GIB },
    workspaces: [
      workspace('Word'.repeat(20), {
        [Resource.CONCURRENT_RUNS]: null,
        [Resource.STORAGE_BYTES]: 1000 * MIB,
      }),
    ],
  })
  const overflow = () =>
    page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth
    )
  await expect(page.getByText('1000 MiB of 1 GiB').last()).toBeVisible()
  expect(await overflow()).toBeLessThanOrEqual(0)

  await page.getByRole('button', { name: /^Edit limits/ }).click()
  const fields = page.getByRole('dialog').locator('form')
  await choose(fields, 'Storage', 'At most')
  await amount(fields, 'Storage').fill('900')
  await choose(fields, 'Storage, unit', 'MiB')
  await saveIn(fields).click()
  await warning(page).getByRole('button', { name: 'Save anyway' }).click()
  await expect(page.getByText('Limits saved')).toBeVisible()
  expect(state.updates).toHaveLength(1)
  expect(await overflow()).toBeLessThanOrEqual(0)
})
