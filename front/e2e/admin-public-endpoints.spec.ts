import { expect, test, type Page } from '@playwright/test'
import { create, fromBinary } from '@bufbuild/protobuf'
import {
  DeploymentSettingsSchema,
  GetDeploymentSettingsResponseSchema,
  PublicAddressSource as Source,
  PublicAddressUse as Use,
  UpdateDeploymentSettingsRequestSchema,
  UpdateDeploymentSettingsResponseSchema,
  type DeploymentSettings,
} from '../src/gen/agents/v1/deployment_settings_pb'
import {
  GetTelegramSettingsResponseSchema,
  UpdateTelegramSettingsRequestSchema,
  UpdateTelegramSettingsResponseSchema,
} from '../src/gen/agents/v1/telegram_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

// A server whose configuration file has an address for the OAuth flows of MCP
// servers, and nothing else.
async function addressServer(page: Page) {
  const server = {
    settings: create(DeploymentSettingsSchema),
    telegram: '',
    updates: [] as DeploymentSettings[],
  }
  const addresses = () => {
    const { publicBaseUrl: common, dashboardBaseUrl } = server.settings
    const of = (use: Use, url: string, own = '', file = '') => ({
      use,
      baseUrl: own || url || file,
      source: own
        ? Source.PLATFORM
        : url
          ? Source.DEPLOYMENT
          : file
            ? Source.CONFIGURATION
            : Source.UNSPECIFIED,
      configurationBaseUrl: file,
    })
    return [
      of(Use.TELEGRAM, common, server.telegram),
      of(Use.LINEAR, common),
      of(Use.PLANE, common),
      of(Use.MCP_OAUTH, common, '', 'https://file.example'),
      of(Use.GIT_WEBHOOKS, common),
      of(Use.DASHBOARD, dashboardBaseUrl),
    ]
  }
  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    const body = route.request().postDataBuffer() ?? Buffer.alloc(0)
    if (url.endsWith('DeploymentAdminService/GetDeploymentSettings'))
      return fulfillProto(route, GetDeploymentSettingsResponseSchema, {
        settings: server.settings,
        addresses: addresses(),
      })
    if (url.endsWith('DeploymentAdminService/UpdateDeploymentSettings')) {
      const { settings } = fromBinary(
        UpdateDeploymentSettingsRequestSchema,
        body
      )
      server.settings = settings ?? create(DeploymentSettingsSchema)
      server.updates.push(server.settings)
      return fulfillProto(route, UpdateDeploymentSettingsResponseSchema, {
        settings: server.settings,
        addresses: addresses(),
      })
    }
    if (url.endsWith('TelegramAdminService/GetTelegramSettings'))
      return fulfillProto(route, GetTelegramSettingsResponseSchema, {
        settings: { webhookBaseUrl: server.telegram },
      })
    if (url.endsWith('TelegramAdminService/UpdateTelegramSettings')) {
      const { settings } = fromBinary(UpdateTelegramSettingsRequestSchema, body)
      server.telegram = settings?.webhookBaseUrl ?? ''
      return fulfillProto(route, UpdateTelegramSettingsResponseSchema, {
        settings: { webhookBaseUrl: server.telegram },
      })
    }
    return false
  })
  await page.goto('/admin/endpoints')
  return server
}

/** One line of the list of addresses in use. */
const row = (page: Page, name: string) =>
  page.locator('dl > div').filter({ has: page.getByText(name, { exact: true }) })

test('one address serves everything but the exceptions', async ({ page }) => {
  const server = await addressServer(page)
  await expect(row(page, 'Telegram webhooks')).toContainText('Not set')
  await expect(row(page, 'Sign-in to MCP servers')).toContainText(
    'https://file.exampleConfiguration file'
  )

  const common = page.getByLabel('Public base URL', { exact: true })
  await common.fill('https://butter.example.com')
  await page.getByRole('button', { name: 'Save addresses' }).click()
  await expect(page.getByText('Addresses updated')).toBeVisible()
  expect(server.updates[0]).toMatchObject({
    publicBaseUrl: 'https://butter.example.com',
    dashboardBaseUrl: '',
  })
  for (const name of [
    'Telegram webhooks',
    'Linear webhooks and sign-in',
    'Plane webhooks and sign-in',
    'Git host webhooks',
  ])
    await expect(row(page, name)).toContainText(
      'https://butter.example.comThis deployment'
    )
  await expect(row(page, 'Sign-in to MCP servers')).toContainText(
    'Instead of https://file.example in the configuration file.'
  )
  await expect(row(page, 'Links to the dashboard')).toContainText('Not set')

  await page
    .getByLabel('Telegram public base URL')
    .fill('https://bots.example.com')
  await page.getByRole('button', { name: 'Save Telegram settings' }).click()
  await expect(row(page, 'Telegram webhooks')).toContainText(
    'https://bots.example.comIts own'
  )

  await common.fill('')
  await page.getByRole('button', { name: 'Save addresses' }).click()
  await expect(row(page, 'Linear webhooks and sign-in')).toContainText(
    'Not set'
  )
  await expect(row(page, 'Sign-in to MCP servers')).toContainText(
    'Configuration file'
  )
})

test('an address that cannot work is refused before it is sent', async ({
  page,
}) => {
  const server = await addressServer(page)
  const common = page.getByLabel('Public base URL', { exact: true })
  const dashboard = page.getByLabel('Dashboard base URL')
  const error = page.getByText('Enter an https address without a path')
  for (const wrong of [
    'butter.example.com',
    'http://butter.example.com',
    'https://butter.example.com/app',
  ]) {
    await common.fill(wrong)
    await page.getByRole('button', { name: 'Save addresses' }).click()
    await expect(error).toBeVisible()
    await expect(common).toBeFocused()
  }
  await common.fill('http://localhost:8080')
  await expect(error).toBeHidden()
  await dashboard.fill('http://localhost:5173')
  await page.getByRole('button', { name: 'Save addresses' }).click()
  await expect(page.getByText('Addresses updated')).toBeVisible()
  expect(server.updates).toHaveLength(1)
})
