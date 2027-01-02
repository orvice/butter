import { useMutation, useQuery, useQueryClient, type QueryMeta } from '@tanstack/react-query'
import {
  QuotaAdminService,
  type QuotaLimitSchema,
  QuotaService,
  type QuotaResource,
  type WorkspaceUsage,
} from '@/gen/agents/v1/quota_pb'
import type { MessageInitShape } from '@bufbuild/protobuf'
import type { Limit } from '@/lib/quota'
import { makeClient } from './transport'

const client = makeClient(QuotaService)
const adminClient = makeClient(QuotaAdminService)

const QUOTAS_KEY = ['quotas'] as const
const LIMITS_KEY = [...QUOTAS_KEY, 'limits'] as const

export interface ResourceLimit {
  resource: QuotaResource
  limit: Limit
}

const toProto = (
  limits: ResourceLimit[]
): MessageInitShape<typeof QuotaLimitSchema>[] =>
  limits.map(({ resource, limit }) => ({
    resource,
    limit:
      limit === null
        ? { case: 'unlimited', value: true }
        : { case: 'max', value: BigInt(limit) },
  }))

/** What the selected workspace uses of each limit. */
export function useWorkspaceUsage(workspaceId: string, meta?: QueryMeta) {
  return useQuery({
    meta,
    queryKey: [...QUOTAS_KEY, 'workspace', workspaceId],
    staleTime: 0, // people come here to see what their last change did
    queryFn: async () => (await client.getWorkspaceUsage({})).usage,
  })
}

/** What takes the storage of the selected workspace, and its Skills. */
export function useWorkspaceStorage(workspaceId: string, enabled: boolean) {
  return useQuery({
    queryKey: [...QUOTAS_KEY, 'storage', workspaceId],
    staleTime: 0,
    enabled,
    queryFn: () => client.getWorkspaceStorage({}),
  })
}

/** What the signed-in user uses of what is limited per user. */
export function useMyUsage() {
  return useQuery({
    queryKey: [...QUOTAS_KEY, 'mine'],
    staleTime: 0,
    queryFn: async () => (await client.getMyUsage({})).usage,
  })
}

/** The global limits. Only global admins may read them. */
export function useQuotaLimits() {
  return useQuery({
    queryKey: LIMITS_KEY,
    queryFn: async () => (await adminClient.getQuotaLimits({})).limits,
  })
}

/** One page of the workspaces with what they use, by slug. */
export function useWorkspaceUsages(pageToken: string) {
  return useQuery({
    queryKey: [...QUOTAS_KEY, 'workspaces', pageToken],
    staleTime: 0,
    queryFn: async () => {
      const { workspaces, nextPageToken } =
        await adminClient.listWorkspaceUsage({ pageSize: 20, pageToken })
      return { workspaces, nextPageToken }
    },
  })
}

/** Finds every workspace that uses more than these global limits would allow. */
export function useFindWorkspacesOver() {
  return useMutation({
    mutationFn: async (limits: ResourceLimit[]) => {
      const workspaces: WorkspaceUsage[] = []
      let pageToken = ''
      do {
        const page = await adminClient.listWorkspaceUsage({
          pageSize: 200,
          pageToken,
          proposedLimits: toProto(limits),
        })
        workspaces.push(...page.workspaces)
        pageToken = page.nextPageToken
      } while (pageToken)
      return workspaces
    },
    onError: () => undefined, // the form reports it
  })
}

/** Changes these global limits and leaves the others. */
export function useUpdateQuotaLimits() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (limits: ResourceLimit[]) =>
      (await adminClient.updateQuotaLimits({ limits: toProto(limits) })).limits,
    onSuccess: (limits) => {
      qc.setQueryData(LIMITS_KEY, limits)
      // The other pages show what follows from the limits.
      void qc.invalidateQueries({ queryKey: QUOTAS_KEY })
    },
    onError: () => undefined, // the form reports it
  })
}

export interface UpdateWorkspaceLimitsInput {
  workspaceId: string
  limits: ResourceLimit[]
  /** Those that follow the global limit again. */
  followGlobal: QuotaResource[]
}

export function useUpdateWorkspaceQuotaLimits() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ limits, ...input }: UpdateWorkspaceLimitsInput) => {
      await adminClient.updateWorkspaceQuotaLimits({
        ...input,
        limits: toProto(limits),
      })
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: QUOTAS_KEY }),
    onError: () => undefined, // the dialog reports it
  })
}
