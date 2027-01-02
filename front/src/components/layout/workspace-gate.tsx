import { useAuthStore } from '@/stores/auth-store'
import { slugify } from '@/lib/workspace-slug'
import { useWorkspace } from '@/context/workspace-provider'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { WorkspaceCreateForm } from './workspace-create-form'

/**
 * Blocks workspace-scoped content until a workspace is selected. When the
 * user has no workspaces at all, shows the first-workspace creation card.
 */
export function WorkspaceGate({ children }: { children: React.ReactNode }) {
  const { selectedWorkspaceId, workspaces, isLoading } = useWorkspace()

  if (selectedWorkspaceId) return <>{children}</>

  if (isLoading) {
    return (
      <div className='flex h-full items-center justify-center'>
        <p className='text-sm text-muted-foreground'>Loading workspaces…</p>
      </div>
    )
  }

  if (workspaces.length === 0) {
    return <WorkspaceCreateCard />
  }

  return (
    <div className='flex h-full items-center justify-center'>
      <p className='text-sm text-muted-foreground'>Preparing your workspace…</p>
    </div>
  )
}

function WorkspaceCreateCard() {
  const user = useAuthStore((state) => state.auth.user)

  return (
    <div className='flex h-full items-center justify-center overflow-y-auto p-4'>
      <Card className='w-full max-w-xl'>
        <CardHeader>
          <CardTitle>Create your first workspace</CardTitle>
          <p className='text-sm text-muted-foreground'>
            Workspaces scope agents, channels, automations, model providers, and
            API tokens. Create one to enter the dashboard, or ask the owner of a
            workspace to add you
            {user ? (
              <>
                {' '}
                by your username, <strong>{user.username}</strong>
              </>
            ) : null}
            .
          </p>
        </CardHeader>
        <CardContent>
          {/* After a reload the user arrives later than the workspaces. */}
          <WorkspaceCreateForm
            key={user?.id}
            suggestedName={
              user ? `${user.displayName || user.username}'s workspace` : ''
            }
            suggestedSlug={slugify(user?.username ?? '')}
            linksToUsage={false}
          />
        </CardContent>
      </Card>
    </div>
  )
}
