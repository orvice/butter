import { useEffect, useMemo, useState } from 'react'
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  WorkStationConnection,
  WorkStationServiceListConnectionsResponse,
} from '@/gen/agents/v1/workstation_pb'
import {
  workStationClient,
  workStationHostClient,
  type WorkStationClient,
  type WorkStationHostClient,
} from '@/api/work-station'
import { useAuthStore } from '@/stores/auth-store'
import { useWorkspace } from '@/hooks/use-workspace'

/** The clients and query keys of one user in one workspace. */
export type Station = {
  client: WorkStationClient
  hostClient: WorkStationHostClient
  prefix: string[]
}

/** Remounting on it clears keys, drafts, details and paging with the identity. */
export function useStationIdentity() {
  const { selectedWorkspaceId } = useWorkspace()
  const userId = useAuthStore((state) => state.auth.user?.id ?? '')
  return `${userId}:${selectedWorkspaceId}`
}

export function useStation(): Station {
  const { selectedWorkspaceId } = useWorkspace()
  const userId = useAuthStore((state) => state.auth.user?.id ?? '')
  const token = useAuthStore((state) => state.auth.token ?? '')
  return useMemo(
    () => ({
      client: workStationClient(selectedWorkspaceId, token),
      hostClient: workStationHostClient(selectedWorkspaceId, token),
      prefix: ['work-station', userId, selectedWorkspaceId],
    }),
    [selectedWorkspaceId, token, userId]
  )
}

/**
 * For every query of Work Station: what a source shares can be taken back, so
 * nothing stays in the cache once no page shows it. Leaving a page also aborts
 * its requests, because the query functions use the signal.
 */
export const UNCACHED = { gcTime: 0 } as const
export const POLL_INTERVAL = 15_000

export function useConnections({ client, prefix }: Station) {
  return useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'connections'],
    queryFn: ({ signal }) => client.listConnections({}, { signal }),
    refetchInterval: POLL_INTERVAL,
  })
}

/** Who the user is at each source. */
export function useAccounts(
  { client, prefix }: Station,
  connections: WorkStationConnection[]
) {
  const shared = connections.filter((c) => c.scopes.length > 0)
  return useQuery({
    ...UNCACHED,
    // Another connection can bring another source.
    queryKey: [...prefix, 'accounts', shared.map((c) => c.id)],
    queryFn: ({ signal }) => client.listMyAccounts({}, { signal }),
    enabled: shared.length > 0,
    placeholderData: keepPreviousData,
  })
}

/** Reads the connections again after a change, and after one that failed. */
export function useReloadConnections({ prefix }: Station) {
  const queryClient = useQueryClient()
  return () =>
    queryClient.invalidateQueries({ queryKey: [...prefix, 'connections'] })
}

/** Takes a deleted connection off the pages before they are read again. */
export function useForgetConnection({ prefix }: Station) {
  const queryClient = useQueryClient()
  return (id: string) => {
    queryClient.setQueryData<WorkStationServiceListConnectionsResponse>(
      [...prefix, 'connections'],
      (old) =>
        old && {
          ...old,
          connections: old.connections.filter((c) => c.id !== id),
        }
    )
  }
}

/** The current time, for "4m ago". */
export function useNow() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(timer)
  }, [])
  return now
}

export function useDebounced<T>(value: T, delay = 250) {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delay)
    return () => clearTimeout(timer)
  }, [value, delay])
  return debounced
}
