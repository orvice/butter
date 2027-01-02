import { useAuthStore } from '@/stores/auth-store'
import { useLayout } from '@/context/layout-provider'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from '@/components/ui/sidebar'
import { NavThreads } from '@/features/agui-chat/thread-list'
import { useNeedsYou } from '@/features/dashboard/use-needs-you'
import { sidebarData } from './data/sidebar-data'
import { NavGroup } from './nav-group'
import { NavManage } from './nav-manage'
import { NavUser } from './nav-user'
import { WorkspaceSwitcher } from './workspace-switcher'

export function AppSidebar() {
  const { collapsible, variant } = useLayout()
  const user = useAuthStore((state) => state.auth.user)

  const navUser = {
    name: user?.display_name || user?.displayName || user?.username || 'User',
    email: user?.username ? `@${user.username}` : '',
    avatar: user?.avatar_url || user?.avatarUrl || '',
  }

  // Home says on every page how much there waits for the user.
  const needsYou = useNeedsYou().items.length
  const items = sidebarData.navGroups[0].items.map((item) =>
    item.url === '/' && needsYou > 0
      ? { ...item, badge: String(needsYou) }
      : item
  )

  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader>
        <WorkspaceSwitcher />
      </SidebarHeader>
      <SidebarContent>
        <NavGroup items={items} />
        {/* Chat's history: the caller's threads in this workspace. */}
        <NavThreads />
      </SidebarContent>
      <SidebarFooter>
        <NavManage />
        <NavUser user={navUser} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
