import { expect, test, type Locator, type Page } from '@playwright/test'
import { create, fromBinary } from '@bufbuild/protobuf'
import {
  AuthSettingsSchema,
  DeleteLoginProviderResponseSchema,
  GetAuthSettingsResponseSchema,
  ListLoginProvidersResponseSchema,
  LoginProviderSchema,
  LoginProviderSource,
  PutLoginProviderRequestSchema,
  PutLoginProviderResponseSchema,
  UpdateAuthSettingsRequestSchema,
  UpdateAuthSettingsResponseSchema,
  type AuthSettings,
  type PutLoginProviderRequest,
} from '../src/gen/agents/v1/auth_settings_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
} from './support/connect'

const DEFAULTS = {
  oauthSignup: { emails: ['@file.example'] },
  sessionTtlSeconds: 7 * 86400,
}

const GITHUB_IN_FILE = {
  name: 'github',
  enabled: true,
  clientId: 'file-id',
  clientSecretSet: true,
  redirectUrl: 'https://butter.example.com/auth/oauth/callback/github',
  source: LoginProviderSource.CONFIGURATION,
}

// A server with GitHub in its configuration file. `refuse` is what it answers to
// the next change instead.
async function signInServer(page: Page) {
  const server = {
    settings: create(AuthSettingsSchema),
    providers: [
      create(LoginProviderSchema, GITHUB_IN_FILE),
      create(LoginProviderSchema, { name: 'google' }),
    ],
    updates: [] as AuthSettings[],
    puts: [] as PutLoginProviderRequest[],
    refuse: '',
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = route.request().postDataBuffer() ?? Buffer.alloc(0)
    if (url.endsWith('AuthAdminService/GetAuthSettings'))
      return fulfillProto(route, GetAuthSettingsResponseSchema, {
        settings: server.settings,
        defaults: DEFAULTS,
      })
    if (url.endsWith('AuthAdminService/ListLoginProviders'))
      return fulfillProto(route, ListLoginProvidersResponseSchema, {
        providers: server.providers,
      })
    if (!url.includes('AuthAdminService/')) return false
    if (server.refuse) {
      const message = server.refuse
      server.refuse = ''
      return fulfillConnectError(route, 'invalid_argument', message)
    }
    if (url.endsWith('/UpdateAuthSettings')) {
      const { settings } = fromBinary(UpdateAuthSettingsRequestSchema, body)
      server.settings = settings ?? create(AuthSettingsSchema)
      server.updates.push(server.settings)
      return fulfillProto(route, UpdateAuthSettingsResponseSchema, {
        settings: server.settings,
        defaults: DEFAULTS,
      })
    }
    const set = (provider: (typeof server.providers)[number]) => {
      server.providers = server.providers.map((p) =>
        p.name === provider.name ? provider : p
      )
      return provider
    }
    if (url.endsWith('/PutLoginProvider')) {
      const req = fromBinary(PutLoginProviderRequestSchema, body)
      server.puts.push(req)
      const provider = req.provider ?? create(LoginProviderSchema)
      provider.clientSecretSet = true
      provider.source = LoginProviderSource.ADMIN
      return fulfillProto(route, PutLoginProviderResponseSchema, {
        provider: set(provider),
      })
    }
    return fulfillProto(route, DeleteLoginProviderResponseSchema, {
      provider: set(create(LoginProviderSchema, GITHUB_IN_FILE)),
    })
  })
  await page.goto('/admin/sign-in')
  return server
}

const card = (page: Page, name: string): Locator =>
  page.getByRole('form', { name })

test('the sign-up list and the time go back to the configuration file', async ({
  page,
}) => {
  const server = await signInServer(page)
  const form = card(page, 'Accounts and sessions')
  await expect(form.getByText('That is: @file.example')).toBeVisible()
  await expect(form.getByText('That is: 7 days')).toBeVisible()

  await form.getByLabel('Only these addresses and domains').click()
  await form
    .getByLabel('Addresses and domains', { exact: true })
    .fill('ann@example.com\n@example.org, bob@example.com')
  await form.getByLabel('Another time').click()
  await form.getByLabel('Time', { exact: true }).fill('12')
  await form.getByLabel('Unit').click()
  await page.getByRole('option', { name: 'hours' }).click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Sign-in settings updated')).toBeVisible()
  expect(server.updates[0].oauthSignup?.emails).toEqual([
    'ann@example.com',
    '@example.org',
    'bob@example.com',
  ])
  expect(server.updates[0].sessionTtlSeconds).toBe(12 * 3600)

  // It is there again after a reload.
  await page.reload()
  await expect(
    form.getByLabel('Addresses and domains', { exact: true })
  ).toHaveValue('ann@example.com\n@example.org\nbob@example.com')
  await expect(form.getByLabel('Time', { exact: true })).toHaveValue('12')

  // "Nobody" is a list, too, only an empty one. The file is no list at all.
  await form.getByLabel('Nobody new').click()
  await form.getByLabel('As in the configuration file').last().click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect.poll(() => server.updates.length).toBe(2)
  expect(server.updates[1].oauthSignup?.emails).toEqual([])
  expect(server.updates[1].sessionTtlSeconds).toBeUndefined()

  await form.getByLabel('As in the configuration file').first().click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect.poll(() => server.updates.length).toBe(3)
  expect(server.updates[2].oauthSignup).toBeUndefined()

  await form.getByLabel('Anyone').click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect.poll(() => server.updates.length).toBe(4)
  expect(server.updates[3].oauthSignup?.emails).toEqual(['*'])
})

test('wrong entries are named before they are sent', async ({ page }) => {
  const server = await signInServer(page)
  const form = card(page, 'Accounts and sessions')
  const entries = form.getByLabel('Addresses and domains', { exact: true })
  await form.getByLabel('Only these addresses and domains').click()
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('Enter at least one address')).toBeVisible()
  await expect(entries).toBeFocused()

  await entries.fill('@example.com example.org')
  await expect(form.getByText('not example.org.')).toBeVisible()
  await entries.fill('@example.com')
  await expect(form.getByText('not example.org.')).toBeHidden()

  await form.getByLabel('Another time').click()
  await form.getByLabel('Time', { exact: true }).fill('400')
  await form.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByText('from 5 minutes to 365 days')).toBeVisible()
  expect(server.updates).toHaveLength(0)
})

test('an admin sets up a provider, and its secret is not kept', async ({
  page,
}) => {
  const server = await signInServer(page)
  const form = card(page, 'Google')
  await expect(form.getByText('Stored encrypted')).toBeVisible()
  await expect(form.getByLabel('Redirect URL')).toHaveValue(
    new URL('/auth/oauth/callback/google', page.url()).href
  )

  await form.getByLabel('Sign in with Google').click()
  await form.getByRole('button', { name: 'Save Google' }).click()
  await expect(form.getByText('Enter the client ID.')).toBeVisible()
  await expect(form.getByText('Enter the client secret.')).toBeVisible()

  await form.getByLabel('Client ID').fill('google-id')
  await form.getByLabel('Client secret').fill('google-secret')
  await form
    .getByLabel('Redirect URL')
    .fill('https://b.example/auth/oauth/callback/google')
  await form.getByLabel('Scopes').fill('openid email')
  server.refuse = 'provider.redirect_url is no good'
  await form.getByRole('button', { name: 'Save Google' }).click()
  await expect(page.getByText('redirect_url is no good')).toBeVisible()
  await expect(form.getByLabel('Client secret')).toHaveValue('google-secret')

  await form.getByRole('button', { name: 'Save Google' }).click()
  await expect(page.getByText('Google sign-in updated')).toBeVisible()
  expect(server.puts[0]).toMatchObject({
    clientSecret: 'google-secret',
    provider: {
      name: 'google',
      enabled: true,
      clientId: 'google-id',
      redirectUrl: 'https://b.example/auth/oauth/callback/google',
      scopes: ['openid', 'email'],
    },
  })
  await expect(form.getByLabel('Client secret')).toHaveValue('')
  await expect(form.getByText('There is one.')).toBeVisible()
})

test('a provider of the configuration file is changed and reset', async ({
  page,
}) => {
  const server = await signInServer(page)
  const form = card(page, 'GitHub')
  await expect(page.getByText('From the configuration file')).toBeVisible()
  await expect(form.getByRole('button', { name: 'Reset GitHub' })).toBeHidden()

  // The secret of the old client is no good for a new one.
  await form.getByLabel('Client ID').fill('new-id')
  await form.getByRole('button', { name: 'Save GitHub' }).click()
  await expect(
    form.getByText('Enter the secret of the new client ID.')
  ).toBeVisible()

  await form.getByLabel('Client ID').fill('file-id')
  await form.getByLabel('Sign in with GitHub').click()
  await form.getByRole('button', { name: 'Save GitHub' }).click()
  await expect(page.getByText('Set here')).toBeVisible()
  expect(server.puts[0].provider?.enabled).toBe(false)
  expect(server.puts[0].clientSecret).toBeUndefined()

  await form.getByRole('button', { name: 'Reset GitHub' }).click()
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: 'Reset GitHub' })
    .click()
  await expect(page.getByText('From the configuration file')).toBeVisible()
  await expect(form.getByLabel('Sign in with GitHub')).toBeChecked()
})
