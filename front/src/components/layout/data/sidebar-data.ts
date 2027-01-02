import {
  Bot,
  CalendarClock,
  House,
  PanelsTopLeft,
  MessageSquare,
  Sparkles,
} from 'lucide-react'
import { type SidebarData } from '../types'

export const sidebarData: SidebarData = {
  user: {
    name: 'Butter',
    email: '',
    avatar: '',
  },
  teams: [
    {
      name: 'Butter',
      logo: Sparkles,
      plan: 'Agent Platform',
    },
  ],
  navGroups: [
    {
      title: 'General',
      items: [
        {
          title: 'Home',
          url: '/',
          icon: House,
        },
        {
          title: 'Chat',
          url: '/chat',
          icon: MessageSquare,
        },
        {
          title: 'Work Station',
          url: '/work-station',
          icon: PanelsTopLeft,
        },
        {
          title: 'Agents',
          url: '/agents',
          icon: Bot,
        },
        {
          title: 'Automations',
          url: '/automations',
          icon: CalendarClock,
        },
      ],
    },
  ],
}
