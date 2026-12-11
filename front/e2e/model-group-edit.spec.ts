import { expect, test, type Page, type Route } from '@playwright/test'
import { create, fromBinary } from '@bufbuild/protobuf'
import {
  GetModelGroupResponseSchema,
  ListModelGroupsResponseSchema,
  ListModelProvidersResponseSchema,
  type UpdateModelGroupRequest,
  UpdateModelGroupRequestSchema,
  UpdateModelGroupResponseSchema,
} from '../src/gen/agents/v1/agent_service_pb'
import {
  ModelGroupMemberSchema,
  ModelGroupSchema,
  ModelProviderSchema,
  type ModelGroup,
} from '../src/gen/agents/v1/agent_pb'
import { fulfillProto, setupAuthenticatedConnectRoutes } from './support/connect'

const SEED_GROUP: ModelGroup = create(ModelGroupSchema, {
  groupId: 'group-uuid-1',
  name: 'Primary failover',
  members: [
    create(ModelGroupMemberSchema, {
      provider: 'openai',
      model: 'gpt-4o',
    }),
    create(ModelGroupMemberSchema, {
      provider: 'openai',
      model: 'gpt-4.1',
    }),
  ],
  firstOutputTimeoutSeconds: 120,
})

const PROVIDERS = [
  create(ModelProviderSchema, {
    name: 'openai',
    type: 'openai',
    models: [
      { name: 'gpt-4o', alias: '4o' },
      { name: 'gpt-4.1', alias: '' },
      { name: 'gemini-2.5-pro', alias: '' },
    ],
  }),
]

function decodeRequest<T extends Parameters<typeof fromBinary>[0]>(
  schema: T,
  route: Route
) {
  const body = route.request().postDataBuffer() ?? Buffer.alloc(0)
  return fromBinary(schema, body)
}

async function setupGroupEdit(page: Page, group = SEED_GROUP) {
  const state = { group }
  let submitted: UpdateModelGroupRequest | undefined

  let resolveSaved!: () => void
  const saved = new Promise<void>((resolve) => {
    resolveSaved = resolve
  })

  await setupAuthenticatedConnectRoutes(page, async (route, url) => {
    if (url.includes('ModelProviderService/ListModelProviders')) {
      return fulfillProto(route, ListModelProvidersResponseSchema, {
        modelProviders: PROVIDERS,
      })
    }
    if (url.includes('ModelGroupService/ListModelGroups')) {
      return fulfillProto(route, ListModelGroupsResponseSchema, {
        modelGroups: [state.group],
      })
    }
    if (url.includes('ModelGroupService/GetModelGroup')) {
      return fulfillProto(route, GetModelGroupResponseSchema, {
        modelGroup: state.group,
      })
    }
    if (url.includes('ModelGroupService/UpdateModelGroup')) {
      submitted = decodeRequest(UpdateModelGroupRequestSchema, route)
      if (submitted.modelGroup) state.group = submitted.modelGroup
      await fulfillProto(route, UpdateModelGroupResponseSchema, {
        modelGroup: state.group,
      })
      resolveSaved()
      return true
    }
    return false
  })

  return {
    saved,
    submittedRequest: () => submitted,
  }
}

test('edits members, timeout, and order then persists through UpdateModelGroup', async ({
  page,
}) => {
  const ctx = await setupGroupEdit(page)

  await page.goto('/model-groups/group-uuid-1/edit')
  await expect(
    page.getByRole('textbox', { name: 'Group reference' })
  ).toHaveValue('group:group-uuid-1')

  const rows = page.getByRole('list', { name: 'Members' }).getByRole('listitem')
  await expect(rows).toHaveCount(2)

  await page.getByRole('spinbutton', { name: 'First-output timeout (seconds)' }).fill('')
  await page.getByRole('button', { name: 'Move member 1 down' }).click()
  await page.getByRole('button', { name: 'Remove member 2' }).click()
  await expect(rows).toHaveCount(1)

  await page.getByRole('button', { name: 'Add member' }).click()
  await expect(rows).toHaveCount(2)
  const newRow = rows.nth(1)
  await newRow.getByRole('combobox', { name: 'Provider' }).click()
  await page.getByRole('option', { name: 'openai', exact: true }).click()
  await newRow.getByRole('combobox', { name: 'Model ID' }).click()
  await page.getByRole('option', { name: 'gemini-2.5-pro', exact: true }).click()

  await page.getByRole('textbox', { name: 'Display name' }).fill('Updated group')
  await page.getByRole('button', { name: 'Save' }).click()
  await ctx.saved
  await expect(page).toHaveURL(/\/model-groups$/)

  const group = ctx.submittedRequest()?.modelGroup
  expect(group?.groupId).toBe('group-uuid-1')
  expect(group?.name).toBe('Updated group')
  expect(group?.firstOutputTimeoutSeconds).toBe(0)
  expect(group?.members.map((m) => ({ provider: m.provider, model: m.model }))).toEqual([
    { provider: 'openai', model: 'gpt-4.1' },
    { provider: 'openai', model: 'gemini-2.5-pro' },
  ])
})

test('blocks duplicate provider/model pairs before submit', async ({ page }) => {
  await setupGroupEdit(page)
  await page.goto('/model-groups/group-uuid-1/edit')

  await page.getByRole('button', { name: 'Add member' }).click()
  const rows = page.getByRole('list', { name: 'Members' }).getByRole('listitem')
  const duplicateRow = rows.nth(2)
  await duplicateRow.getByRole('combobox', { name: 'Provider' }).click()
  await page.getByRole('option', { name: 'openai', exact: true }).click()
  await duplicateRow.getByRole('combobox', { name: 'Model ID' }).click()
  await page.getByRole('option', { name: 'gpt-4o', exact: true }).click()

  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Each provider and model pair can appear only once')).toBeVisible()
})