import { useMutation, useQuery, useQueryClient, type QueryMeta } from '@tanstack/react-query'
import {
  MCPGatewayService,
  type MCPGatewayCallResult,
} from '@/gen/agents/v1/mcp_gateway_pb'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { makeClient } from './transport'

const client = makeClient(MCPGatewayService)

const KEYS_KEY = ['mcp-gateway-keys'] as const
const CALLS_KEY = ['mcp-gateway-calls'] as const

/** The tools of one MCP server that a key may use. */
export interface ServerGrant {
  serverId: string
  /** Every tool, those the server gets later included. */
  allTools: boolean
  tools: string[]
}

export interface CreateMCPGatewayKeyInput {
  name: string
  grants: ServerGrant[]
  /** Absent for a key that does not expire. */
  expiresAt?: Date
}

/** Narrows the list of calls. An absent field matches every call. */
export interface MCPGatewayCallFilter {
  keyId?: string
  serverId?: string
  tool?: string
  result?: MCPGatewayCallResult
  /** ISO time from which on the calls started. */
  from?: string
  /** ISO time before which the calls started. */
  to?: string
}

const toTimestamp = (time: string | undefined) =>
  time ? timestampFromDate(new Date(time)) : undefined

export function useMCPGatewayKeys(workspaceId: string, enabled = true, meta?: QueryMeta) {
  return useQuery({
    meta,
    queryKey: [...KEYS_KEY, workspaceId],
    enabled,
    queryFn: async () => (await client.listMCPGatewayKeys({})).keys,
  })
}

export function useCreateMCPGatewayKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ expiresAt, ...input }: CreateMCPGatewayKeyInput) => {
      const { key, secret } = await client.createMCPGatewayKey({
        ...input,
        expiresAt: expiresAt && timestampFromDate(expiresAt),
      })
      if (!key) throw new Error('server returned no key')
      return { key, secret }
    },
    // The answer holds the secret, so it goes with the dialog that shows it.
    gcTime: 0,
    onError: () => undefined, // the dialog reports it
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: KEYS_KEY })
    },
  })
}

/** Replaces everything a key may use. */
export function useUpdateMCPGatewayKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (input: { id: string; grants: ServerGrant[] }) => {
      await client.updateMCPGatewayKey(input)
    },
    onError: () => undefined, // the dialog reports it
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: KEYS_KEY })
    },
  })
}

export function useRevokeMCPGatewayKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) => {
      await client.revokeMCPGatewayKey({ id })
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: KEYS_KEY })
    },
  })
}

/** One page of the calls, newest first. Only owners and admins may read them. */
export function useMCPGatewayCalls(
  workspaceId: string,
  filter: MCPGatewayCallFilter,
  pageToken: string
) {
  return useQuery({
    queryKey: [...CALLS_KEY, workspaceId, filter, pageToken],
    queryFn: async () => {
      const { from, to, ...rest } = filter
      const { calls, nextPageToken } = await client.listMCPGatewayCalls({
        ...rest,
        from: toTimestamp(from),
        to: toTimestamp(to),
        pageToken,
      })
      return { calls, nextPageToken }
    },
  })
}
