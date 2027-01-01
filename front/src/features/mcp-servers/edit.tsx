import { useNavigate, useParams } from '@tanstack/react-router'
import type { MCPServer } from '@/types/api'
import { toast } from 'sonner'
import {
  useMCPServer,
  useUpdateMCPServer,
  type KeptCredentials,
} from '@/api/mcp-servers'
import { useWorkspace } from '@/hooks/use-workspace'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { MCPServerForm } from './form'

export function MCPServerEdit() {
  const { id } = useParams({ from: '/_authenticated/mcp-servers/$id/edit' })
  const navigate = useNavigate()
  const { selectedWorkspaceId } = useWorkspace()
  const { data, error, isFetching, isFetchedAfterMount } = useMCPServer(
    id ?? '',
    selectedWorkspaceId
  )
  // Right after a save, the server as it was before it can still be here.
  const isOpening = isFetching && !isFetchedAfterMount
  const updateMutation = useUpdateMCPServer()

  function onSubmit(server: MCPServer, kept: KeptCredentials) {
    updateMutation.mutate(
      { server, kept },
      {
        onSuccess: () => {
          toast.success('MCP server updated')
          navigate({ to: '/mcp-servers' })
        },
        onError: (err) => toast.error(err.message),
      }
    )
  }

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title='Edit MCP Server'
        subtitle='Review endpoint and authentication changes before saving because agents may use this server immediately.'
      />
      <PageScroll className='max-w-3xl'>
        {isOpening ? (
          <Skeleton className='h-96 w-full' />
        ) : !data ? (
          <p className='text-sm text-muted-foreground'>
            {error?.message ?? 'The server could not be loaded.'}
          </p>
        ) : (
          <MCPServerForm
            mode='edit'
            submitLabel='Save'
            loading={updateMutation.isPending}
            initialValue={data.mcp_server}
            onCancel={() => navigate({ to: '/mcp-servers' })}
            onSubmit={onSubmit}
          />
        )}
      </PageScroll>
    </Page>
  )
}
