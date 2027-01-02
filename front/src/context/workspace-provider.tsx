/* eslint-disable react-refresh/only-export-components */
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { Workspace } from '@/gen/agents/v1/workspace_pb'
import {
  createWorkspaceRequest,
  listWorkspaces,
  type CreateWorkspaceInput,
} from '@/api/workspaces'
import { useAuthStore } from '@/stores/auth-store'
import { WORKSPACE_KEY } from '@/lib/constants'
import { dismissQuotaToast } from '@/lib/quota-toast'

interface WorkspaceContextValue {
  workspaces: Workspace[]
  selectedWorkspaceId: string
  selectedWorkspace: Workspace | null
  isLoading: boolean
  isCreating: boolean
  error: unknown
  setSelectedWorkspaceId: (id: string) => void
  clearSelectedWorkspace: () => void
  createWorkspace: (input: CreateWorkspaceInput) => Promise<Workspace>
}

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null)

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const isAuthenticated = useAuthStore((state) => !!state.auth.token)
  const loginWorkspaces = useAuthStore((state) => state.auth.loginWorkspaces)
  const queryClient = useQueryClient()
  const [selectedWorkspaceId, setSelectedWorkspaceIdState] = useState<string>(
    () => localStorage.getItem(WORKSPACE_KEY) ?? ''
  )

  const { data, isLoading, error } = useQuery({
    queryKey: ['workspaces'],
    queryFn: listWorkspaces,
    enabled: isAuthenticated,
    staleTime: 60_000,
  })

  // Switching workspace must refetch workspace-scoped data, but not the
  // workspace list itself (we already have it) — refetching it would also
  // re-trigger the selection effect that depends on `workspaces`.
  const invalidateWorkspaceScopedQueries = useCallback(() => {
    void queryClient.invalidateQueries({
      predicate: (query) => query.queryKey[0] !== 'workspaces',
    })
  }, [queryClient])

  useEffect(() => {
    if (!isAuthenticated) {
      localStorage.removeItem(WORKSPACE_KEY)
      queueMicrotask(() => setSelectedWorkspaceIdState(''))
      return
    }

    if (loginWorkspaces.length > 0) {
      queryClient.setQueryData(['workspaces'], { workspaces: loginWorkspaces })
    }
  }, [isAuthenticated, loginWorkspaces, queryClient])

  const workspaces = useMemo(() => {
    if (data?.workspaces !== undefined) {
      return data.workspaces
    }
    return loginWorkspaces
  }, [data?.workspaces, loginWorkspaces])
  const isListKnown = data?.workspaces !== undefined || workspaces.length > 0

  useEffect(() => {
    // After a reload the list is still loading: keep the stored selection.
    if (!isAuthenticated || !isListKnown) {
      return
    }

    if (workspaces.length === 0) {
      localStorage.removeItem(WORKSPACE_KEY)
      queueMicrotask(() => setSelectedWorkspaceIdState(''))
      return
    }

    const persisted = localStorage.getItem(WORKSPACE_KEY) ?? ''
    const persistedIsValid =
      persisted && workspaces.some((ws) => ws.id === persisted)
    const selectedIsValid =
      selectedWorkspaceId && workspaces.some((ws) => ws.id === selectedWorkspaceId)

    if (selectedIsValid) return

    const next = persistedIsValid ? persisted : (workspaces[0]?.id ?? '')
    if (!next) return

    localStorage.setItem(WORKSPACE_KEY, next)
    queueMicrotask(() => {
      setSelectedWorkspaceIdState(next)
      invalidateWorkspaceScopedQueries()
    })
  }, [
    isAuthenticated,
    isListKnown,
    invalidateWorkspaceScopedQueries,
    selectedWorkspaceId,
    workspaces,
  ])

  const setSelectedWorkspaceId = useCallback(
    (id: string) => {
      if (!id || id === selectedWorkspaceId) return
      localStorage.setItem(WORKSPACE_KEY, id)
      setSelectedWorkspaceIdState(id)
      invalidateWorkspaceScopedQueries()
    },
    [invalidateWorkspaceScopedQueries, selectedWorkspaceId]
  )

  const clearSelectedWorkspace = useCallback(() => {
    localStorage.removeItem(WORKSPACE_KEY)
    setSelectedWorkspaceIdState('')
    invalidateWorkspaceScopedQueries()
  }, [invalidateWorkspaceScopedQueries])

  const createMutation = useMutation({
    mutationFn: createWorkspaceRequest,
    onSuccess: (res) => {
      const workspace = res.workspace
      if (!workspace?.id) return
      // The list must have the workspace before it is selected: a selection
      // that is not in the list is replaced with one that is.
      queryClient.setQueryData<{ workspaces?: Workspace[] }>(
        ['workspaces'],
        (old) => ({
          workspaces: [...(old?.workspaces ?? workspaces), workspace],
        })
      )
      setSelectedWorkspaceId(workspace.id)
      void queryClient.invalidateQueries({ queryKey: ['workspaces'] })
    },
    onError: () => undefined, // the form reports it
  })

  // The notice is about the limits of the workspace that was left.
  useEffect(() => dismissQuotaToast, [selectedWorkspaceId])

  const { mutateAsync: createWorkspaceAsync } = createMutation
  const createWorkspace = useCallback(
    async (input: CreateWorkspaceInput) => {
      const res = await createWorkspaceAsync(input)
      if (!res.workspace) {
        throw new Error('Workspace was not returned by the server')
      }
      return res.workspace
    },
    [createWorkspaceAsync]
  )

  const selectedWorkspace = useMemo(
    () => workspaces.find((ws) => ws.id === selectedWorkspaceId) ?? null,
    [selectedWorkspaceId, workspaces]
  )

  return (
    <WorkspaceContext.Provider
      value={{
        workspaces,
        selectedWorkspaceId,
        selectedWorkspace,
        isLoading,
        isCreating: createMutation.isPending,
        error,
        setSelectedWorkspaceId,
        clearSelectedWorkspace,
        createWorkspace,
      }}
    >
      {children}
    </WorkspaceContext.Provider>
  )
}

export function useWorkspace(): WorkspaceContextValue {
  const ctx = useContext(WorkspaceContext)
  if (!ctx) throw new Error('useWorkspace must be inside WorkspaceProvider')
  return ctx
}
