import { expect, test, type Page } from '@playwright/test'
import { MeResponseSchema } from '../src/gen/agents/v1/auth_pb'
import {
  GitHostKind,
  ListGitHostsResponseSchema,
} from '../src/gen/agents/v1/githost_pb'
import {
  ConfigureWebhookSecretResponseSchema,
  GetWorkspaceRepoBindingResponseSchema,
} from '../src/gen/agents/v1/repobinding_pb'
import { ListWorkspaceMembersResponseSchema } from '../src/gen/agents/v1/workspace_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

const PATH = '/api/webhooks/repository/default'

interface Options {
  kind?: GitHostKind
  secretSet?: boolean
  callbackUrl?: string
  // The caller's role in the workspace; a global admin if absent.
  role?: string
}

async function setup(page: Page, options: Options = {}) {
  const kind = options.kind ?? GitHostKind.GITHUB
  const state = {
    secretSet: options.secretSet ?? false,
    generated: 0,
    fail: false,
  }
  const binding = () => ({
    gitHostId: 'host',
    repository: 'acme/agents',
    branch: 'main',
    credentialSet: true,
    webhookSecretSet: state.secretSet,
  })
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('GitHostService/ListGitHosts')) {
      return fulfillProto(route, ListGitHostsResponseSchema, {
        hosts: [
          {
            id: 'host',
            name: kind === GitHostKind.GITLAB ? 'Our GitLab' : 'GitHub',
            kind,
          },
        ],
      })
    }
    if (url.includes('RepoBindingService/GetWorkspaceRepoBinding')) {
      return fulfillProto(route, GetWorkspaceRepoBindingResponseSchema, {
        binding: binding(),
      })
    }
    if (url.includes('RepoBindingService/ConfigureWebhookSecret')) {
      if (state.fail) return fulfillConnectError(route, 'internal', 'no luck')
      state.generated++
      state.secretSet = true
      return fulfillProto(route, ConfigureWebhookSecretResponseSchema, {
        binding: binding(),
        webhookSecret: `secret-${state.generated}`,
        callbackUrl: options.callbackUrl ?? `https://butter.example${PATH}`,
      })
    }
    return false
  })
  if (options.role) {
    await page.route('**/api/agents.v1.AuthService/Me', (route) =>
      fulfillProto(route, MeResponseSchema, {
        user: { id: 'test-user-1', username: 'someone', role: 'user' },
      })
    )
    await page.route(
      '**/api/agents.v1.WorkspaceService/ListWorkspaceMembers',
      (route) =>
        fulfillProto(route, ListWorkspaceMembersResponseSchema, {
          members: [
            {
              workspaceId: 'default',
              userId: 'test-user-1',
              role: options.role,
            },
          ],
        })
    )
  }
  await page.goto('/repo-binding')
  return state
}

test('generates the secret and shows it once', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const state = await setup(page)

  const generate = page.getByRole('button', { name: 'Generate secret' })
  await generate.click()
  const dialog = page.getByRole('dialog', { name: 'Webhook secret' })
  await expect(dialog.getByLabel('Payload URL', { exact: true })).toHaveValue(
    `https://butter.example${PATH}`
  )
  await expect(dialog.getByLabel('Secret', { exact: true })).toHaveValue(
    'secret-1'
  )
  await expect(dialog).toContainText('acme/agents')
  await expect(dialog).toContainText('Just the push event')
  await expect(dialog.getByRole('alert')).toHaveCount(0)

  await dialog.getByRole('button', { name: 'Copy Secret' }).click()
  await expect(dialog.getByRole('status')).toHaveText(['', 'Secret copied'])
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    'secret-1'
  )

  // A click beside the dialog must not lose the secret.
  await page.mouse.click(5, 5)
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'Done' }).click()
  await expect(dialog).toHaveCount(0)

  const replace = page.getByRole('button', { name: 'Replace secret' })
  await expect(replace).toBeFocused()
  await expect(page.getByText('Secret set', { exact: true })).toBeVisible()
  await expect(page.locator('body')).not.toContainText('secret-1')
  expect(state.generated).toBe(1)
})

test('replacing the secret asks first', async ({ page }) => {
  const state = await setup(page, { secretSet: true })

  const replace = page.getByRole('button', { name: 'Replace secret' })
  await replace.click()
  const confirm = page.getByRole('alertdialog')
  await expect(confirm).toContainText('The current secret stops working')
  await expect(confirm.getByRole('button', { name: 'Cancel' })).toBeFocused()
  await confirm.getByRole('button', { name: 'Cancel' }).click()
  await expect(confirm).toHaveCount(0)
  expect(state.generated).toBe(0)

  for (const secret of ['secret-1', 'secret-2']) {
    await replace.click()
    await confirm.getByRole('button', { name: 'Replace secret' }).click()
    const dialog = page.getByRole('dialog', { name: 'Webhook secret' })
    await expect(dialog.getByLabel('Secret', { exact: true })).toHaveValue(
      secret
    )
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(replace).toBeFocused()
  }
})

test('names the fields as GitLab does', async ({ page }) => {
  await setup(page, { kind: GitHostKind.GITLAB })
  await page.getByRole('button', { name: 'Generate secret' }).click()
  const dialog = page.getByRole('dialog', { name: 'Webhook secret' })
  await expect(dialog.getByLabel('URL', { exact: true })).toHaveValue(
    `https://butter.example${PATH}`
  )
  await expect(dialog.getByLabel('Secret token', { exact: true })).toHaveValue(
    'secret-1'
  )
  await expect(dialog).toContainText('Our GitLab')
  await expect(dialog).toContainText('Push events')
})

test('without a public address, says that it is the one of this page', async ({
  page,
}) => {
  await setup(page, { callbackUrl: PATH })
  await page.getByRole('button', { name: 'Generate secret' }).click()
  const dialog = page.getByRole('dialog', { name: 'Webhook secret' })
  await expect(dialog.getByLabel('Payload URL', { exact: true })).toHaveValue(
    new URL(PATH, page.url()).href
  )
  await expect(dialog.getByRole('alert')).toContainText('set the public base URL')
})

test('a failure is reported and can be tried again', async ({ page }) => {
  const state = await setup(page, { secretSet: true })
  state.fail = true
  await page.getByRole('button', { name: 'Replace secret' }).click()
  const confirm = page.getByRole('alertdialog')
  await confirm.getByRole('button', { name: 'Replace secret' }).click()
  await expect(page.getByText('no luck')).toBeVisible()
  await expect(page.getByRole('dialog', { name: 'Webhook secret' })).toHaveCount(
    0
  )
  state.fail = false
  await confirm.getByRole('button', { name: 'Replace secret' }).click()
  await expect(
    page
      .getByRole('dialog', { name: 'Webhook secret' })
      .getByLabel('Secret', { exact: true })
  ).toHaveValue('secret-1')
})

for (const [role, allowed] of [
  ['owner', true],
  ['admin', true],
  ['member', false],
] as const) {
  test(`a workspace ${role} ${allowed ? 'can' : 'cannot'} generate it`, async ({
    page,
  }) => {
    await setup(page, { role })
    await expect(page.getByText('No secret', { exact: true })).toBeVisible()
    await expect(
      page.getByRole('button', { name: 'Generate secret' })
    ).toHaveCount(allowed ? 1 : 0)
    await expect(
      page.getByText('Only owners and admins of the workspace')
    ).toHaveCount(allowed ? 0 : 1)
  })
}
