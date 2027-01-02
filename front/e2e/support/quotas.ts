import { expect, type Locator, type Page } from '@playwright/test'
import { create, fromBinary, type MessageInitShape } from '@bufbuild/protobuf'
import * as quota from '../../src/gen/agents/v1/quota_pb'
import { DeleteSkillRequestSchema } from '../../src/gen/agents/v1/skill_pb'
import {
  fulfillConnectError,
  fulfillProto,
  setupAuthenticatedConnectRoutes,
  type ConnectFixtureOptions,
} from './connect'

// The server's quotas, kept in memory: a limit that a page sets is what it
// shows next, and a proposed limit finds the workspaces that use more.

export const Resource = quota.QuotaResource
export const MIB = 1024 ** 2
export const GIB = 1024 ** 3

// A limit: a number, or null for none.
type Limits = Partial<Record<quota.QuotaResource, number | null>>

export interface FakeWorkspace {
  id: string
  name: string
  // What is in use; null if nobody knows.
  used: Partial<Record<quota.QuotaResource, number | null>>
  // The limits of its own.
  own?: Limits
}

const PER_WORKSPACE = [
  Resource.AGENTS,
  Resource.AUTOMATIONS,
  Resource.SKILLS,
  Resource.CONCURRENT_RUNS,
  Resource.RUNS_PER_DAY,
  Resource.STORAGE_BYTES,
]

export interface QuotaFixture {
  // The first is the selected one.
  workspaces: FakeWorkspace[]
  // What is missing is unlimited.
  limits: Limits
  storage: quota.GetWorkspaceStorageResponse
  // How many workspaces the user created.
  created: number
  // Methods that fail, such as 'GetWorkspaceUsage'.
  fails: Set<string>
  // What the pages asked to change, and what they proposed.
  updates: unknown[]
  proposals: unknown[]
  deletedSkills: string[]
  pageSize?: number
}

const toLimit = (
  resource: quota.QuotaResource,
  limit: number | null | undefined
): MessageInitShape<typeof quota.QuotaLimitSchema> => ({
  resource,
  limit:
    typeof limit === 'number'
      ? { case: 'max', value: BigInt(limit) }
      : { case: 'unlimited', value: true },
})

const fromLimits = (limits: quota.QuotaLimit[]): Limits =>
  Object.fromEntries(
    limits.map(({ resource, limit }) => [
      resource,
      limit.case === 'max' ? Number(limit.value) : null,
    ])
  )

export async function setupQuotas(
  page: Page,
  {
    storage,
    ...fixture
  }: Partial<Omit<QuotaFixture, 'storage'>> & {
    storage?: MessageInitShape<typeof quota.GetWorkspaceStorageResponseSchema>
  } = {},
  options: ConnectFixtureOptions = {}
): Promise<QuotaFixture> {
  const state: QuotaFixture = {
    workspaces: [{ id: 'default', name: 'Default', used: {} }],
    limits: {},
    storage: create(quota.GetWorkspaceStorageResponseSchema, storage),
    created: 0,
    fails: new Set(),
    updates: [],
    proposals: [],
    deletedSkills: [],
    ...fixture,
  }

  const usageOf = (workspace: FakeWorkspace, limits = state.limits) =>
    PER_WORKSPACE.map((resource) => {
      const own = workspace.own?.[resource]
      const used = workspace.used[resource]
      return {
        limit: toLimit(resource, own === undefined ? limits[resource] : own),
        source:
          own === undefined
            ? quota.QuotaLimitSource.GLOBAL
            : quota.QuotaLimitSource.WORKSPACE,
        used: BigInt(used ?? 0),
        usedUnknown: used === null,
      }
    })
  const toWorkspaceUsage = (workspace: FakeWorkspace, limits?: Limits) => ({
    workspaceId: workspace.id,
    workspaceName: workspace.name,
    workspaceSlug: workspace.name.toLowerCase(),
    usage: usageOf(workspace, limits),
  })
  const globalLimits = () =>
    [Resource.WORKSPACES_PER_USER, ...PER_WORKSPACE].map((resource) =>
      toLimit(resource, state.limits[resource])
    )

  await setupAuthenticatedConnectRoutes(
    page,
    async (route, url) => {
      const method = url.split('/').pop() ?? ''
      // A request without fields has no body.
      const body = route.request().postDataBuffer() ?? new Uint8Array()
      if (state.fails.has(method)) {
        return fulfillConnectError(route, 'unavailable', 'the database is away')
      }
      switch (method) {
        case 'GetWorkspaceUsage':
          return fulfillProto(route, quota.GetWorkspaceUsageResponseSchema, {
            usage: usageOf(state.workspaces[0]),
          })
        case 'GetWorkspaceStorage':
          return fulfillProto(
            route,
            quota.GetWorkspaceStorageResponseSchema,
            state.storage
          )
        case 'GetMyUsage':
          return fulfillProto(route, quota.GetMyUsageResponseSchema, {
            usage: [
              {
                limit: toLimit(
                  Resource.WORKSPACES_PER_USER,
                  state.limits[Resource.WORKSPACES_PER_USER]
                ),
                source: quota.QuotaLimitSource.GLOBAL,
                used: BigInt(state.created),
              },
            ],
          })
        case 'DeleteSkill': {
          const { name } = fromBinary(DeleteSkillRequestSchema, body)
          state.deletedSkills.push(name)
          state.storage.skills = state.storage.skills.filter(
            (skill) => skill.name !== name
          )
          return false
        }
        case 'GetQuotaLimits':
          return fulfillProto(route, quota.GetQuotaLimitsResponseSchema, {
            limits: globalLimits(),
          })
        case 'UpdateQuotaLimits': {
          const req = fromBinary(quota.UpdateQuotaLimitsRequestSchema, body)
          const limits = fromLimits(req.limits)
          state.updates.push(limits)
          Object.assign(state.limits, limits)
          return fulfillProto(route, quota.UpdateQuotaLimitsResponseSchema, {
            limits: globalLimits(),
          })
        }
        case 'UpdateWorkspaceQuotaLimits': {
          const req = fromBinary(
            quota.UpdateWorkspaceQuotaLimitsRequestSchema,
            body
          )
          const limits = fromLimits(req.limits)
          state.updates.push({
            workspace: req.workspaceId,
            limits,
            followGlobal: req.followGlobal,
          })
          const workspace = state.workspaces.find(
            ({ id }) => id === req.workspaceId
          )!
          workspace.own = { ...workspace.own, ...limits }
          for (const resource of req.followGlobal) delete workspace.own[resource]
          return fulfillProto(
            route,
            quota.UpdateWorkspaceQuotaLimitsResponseSchema,
            { workspace: toWorkspaceUsage(workspace) }
          )
        }
        case 'ListWorkspaceUsage': {
          const req = fromBinary(quota.ListWorkspaceUsageRequestSchema, body)
          const proposed = fromLimits(req.proposedLimits)
          if (req.proposedLimits.length > 0) state.proposals.push(proposed)
          const limits = { ...state.limits, ...proposed }
          const found = state.workspaces.filter(
            ({ used, own }) =>
              req.proposedLimits.length === 0 ||
              req.proposedLimits.some(({ resource }) => {
                const max = proposed[resource]
                return (
                  own?.[resource] === undefined &&
                  typeof max === 'number' &&
                  (used[resource] ?? 0) > max
                )
              })
          )
          const start = Number(req.pageToken || 0)
          const end = start + (state.pageSize ?? req.pageSize)
          return fulfillProto(
            route,
            quota.ListWorkspaceUsageResponseSchema,
            create(quota.ListWorkspaceUsageResponseSchema, {
              workspaces: found
                .slice(start, end)
                .map((workspace) => toWorkspaceUsage(workspace, limits)),
              nextPageToken: end < found.length ? String(end) : '',
            })
          )
        }
      }
      return false
    },
    options
  )
  return state
}

// followUsageLink follows the link of a notice, which opens the usage page in a
// tab of its own. That tab is a stub: the routes of page do not reach it.
export async function followUsageLink(
  notice: Locator,
  follow: (link: Locator) => Promise<void> = (link) => link.click()
) {
  const context = notice.page().context()
  await context.route('**/usage', (route) => route.fulfill({ body: 'usage' }))
  const opened = context.waitForEvent('page')
  await follow(
    notice.getByRole('link', { name: 'See usage (opens in a new tab)' })
  )
  await expect(await opened).toHaveURL(/\/usage$/)
}
