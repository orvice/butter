import { useWorkspaceMembers } from '@/api/workspaces'
import { canManageWorkspace } from '@/lib/workspace-role'
import { useAuth } from '@/hooks/use-auth'
import { useWorkspace } from '@/hooks/use-workspace'

/** Whether the signed-in user may manage the selected workspace's resources. */
export function useCanManageWorkspace(): {
  canManage: boolean
  canOwn: boolean
  isLoading: boolean
} {
  const { user, isAdmin } = useAuth()
  const { selectedWorkspaceId } = useWorkspace()
  const { data, isLoading } = useWorkspaceMembers(
    isAdmin ? '' : selectedWorkspaceId
  )
  return {
    canManage: canManageWorkspace(isAdmin, user?.id, data?.members),
    canOwn:
      isAdmin ||
      data?.members?.some(
        (member) => member.userId === user?.id && member.role === 'owner'
      ) === true,
    isLoading: !isAdmin && isLoading,
  }
}
