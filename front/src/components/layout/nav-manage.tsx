import { Link, useLocation } from '@tanstack/react-router'
import { Settings } from 'lucide-react'
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'
import { manageSections } from '@/features/manage/items'

// Manage is where the user is on every page that it leads to.
const PAGES = manageSections(true).flatMap((section) =>
  section.items.map((item) => item.to as string)
)
const isManaged = (pathname: string) =>
  ['/manage', ...PAGES].some(
    (page) => pathname === page || pathname.startsWith(`${page}/`)
  )

export function NavManage() {
  const pathname = useLocation({ select: (location) => location.pathname })
  const { setOpenMobile } = useSidebar()

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <SidebarMenuButton
          asChild
          isActive={isManaged(pathname)}
          tooltip='Manage'
          className='h-10'
        >
          <Link to='/manage' onClick={() => setOpenMobile(false)}>
            <Settings />
            <span>Manage</span>
          </Link>
        </SidebarMenuButton>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
