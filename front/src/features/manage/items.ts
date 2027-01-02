import type { LinkProps } from '@tanstack/react-router'
import {
  Bell,
  BellRing,
  Blocks,
  Box,
  Brain,
  Building2,
  Cpu,
  FileBox,
  Gauge,
  GitBranch,
  Globe,
  KeyRound,
  Layers,
  ListTodo,
  ListTree,
  LogIn,
  PanelsTopLeft,
  Plane,
  Satellite,
  ScrollText,
  Send,
  Server,
  ShieldCheck,
  SquareKanban,
  Users,
  Workflow,
  type LucideIcon,
} from 'lucide-react'

// What Manage leads to. The command menu lists the same pages.

export type ManageItem = {
  title: string
  description: string
  to: LinkProps['to']
  icon: LucideIcon
}

export type ManageSection = {
  title: string
  description: string
  items: ManageItem[]
}

export const CONNECTION_SECTIONS: ManageSection[] = [
  {
    title: 'Tools and data',
    description:
      'Connect external capabilities and control how agents access them.',
    items: [
      {
        title: 'Integrations',
        description: 'Monitor MCP tools and remote agent connections.',
        to: '/integrations',
        icon: Blocks,
      },
      {
        title: 'MCP Servers',
        description:
          'Configure workspace-scoped MCP endpoints and credentials.',
        to: '/mcp-servers',
        icon: Server,
      },
      {
        title: 'MCP Gateway keys',
        description:
          'Let MCP clients use these servers with a key of their own.',
        to: '/mcp-gateway-keys',
        icon: KeyRound,
      },
      {
        title: 'MCP Gateway log',
        description: 'Review the tool calls that came through the gateway.',
        to: '/mcp-gateway-log',
        icon: ScrollText,
      },
      {
        title: 'Work Station connections',
        description:
          'Choose the GitHub, GitLab, Linear and Plane work this workspace can read.',
        to: '/work-station/connections',
        icon: PanelsTopLeft,
      },
      {
        title: 'Agent Files',
        description: 'Manage file spaces mounted into agents.',
        to: '/agent-files',
        icon: FileBox,
      },
    ],
  },
  {
    title: 'Messaging',
    description:
      'Configure inbound channels and outbound notification targets.',
    items: [
      {
        title: 'Telegram',
        description:
          'Register bots, bind chats and forum topics, and review processed updates.',
        to: '/telegram-channels',
        icon: Send,
      },
      {
        title: 'Linear',
        description:
          'Route Linear apps to Agents so issues can be delegated, and review deliveries.',
        to: '/linear-apps',
        icon: SquareKanban,
      },
      {
        title: 'Plane',
        description:
          'Register Plane apps and bind them to Agents. Inbound is off until the execution path ships.',
        to: '/plane-apps',
        icon: Plane,
      },
      {
        title: 'Notify Groups',
        description: 'Choose where automated results and alerts are delivered.',
        to: '/notify-groups',
        icon: Bell,
      },
      {
        title: 'Bark Destinations',
        description:
          'Register Bark devices that Notify Groups deliver push notifications to.',
        to: '/bark-destinations',
        icon: BellRing,
      },
    ],
  },
]

export const MODEL_SECTIONS: ManageSection[] = [
  {
    title: 'Models and execution',
    description:
      'Configure model access and the runtimes that execute agent work.',
    items: [
      {
        title: 'Model Providers',
        description: 'Manage provider credentials and available model aliases.',
        to: '/model-providers',
        icon: Workflow,
      },
      {
        title: 'Model Groups',
        description:
          'Configure ordered failover rotations across provider models.',
        to: '/model-groups',
        icon: Layers,
      },
      {
        title: 'Remote Agents',
        description: 'Register A2A and daemon-backed remote agents.',
        to: '/remote-agents',
        icon: Satellite,
      },
      {
        title: 'ButterBoxes',
        description: 'Register agent VMs that host pi coding-agent sessions.',
        to: '/butterboxes',
        icon: Box,
      },
      {
        title: 'Daemons',
        description: 'Inspect connected daemon execution environments.',
        to: '/daemons',
        icon: Cpu,
      },
      {
        title: 'Sessions',
        description: 'Browse and inspect agent execution history.',
        to: '/sessions',
        icon: ListTree,
      },
    ],
  },
]

export const WORKSPACE_SECTION: ManageSection = {
  title: 'Workspace and access',
  description:
    'Manage workspace membership, shared infrastructure, and access.',
  items: [
    {
      title: 'Workspaces',
      description: 'Create workspaces and manage their members.',
      to: '/workspaces',
      icon: Building2,
    },
    {
      title: 'Memory',
      description: 'Connect this workspace to a mem0 server for agent memory.',
      to: '/memory',
      icon: Brain,
    },
    {
      title: 'Usage',
      description:
        'See what this workspace uses, and how close its limits are.',
      to: '/usage',
      icon: Gauge,
    },
    {
      title: 'Agent operations',
      description: 'See agents being deleted and restored, and retry them.',
      to: '/operations',
      icon: ListTodo,
    },
    {
      title: 'API Tokens',
      description: 'Issue and revoke programmatic access tokens.',
      to: '/api-tokens',
      icon: KeyRound,
    },
  ],
}

export const ADMIN_ITEMS: ManageItem[] = [
  {
    title: 'Users',
    description: 'Manage dashboard accounts and global access.',
    to: '/admin/users',
    icon: Users,
  },
  {
    title: 'Sign-in',
    description:
      'Choose who may sign up, how long a sign-in lasts, and the OAuth providers.',
    to: '/admin/sign-in',
    icon: LogIn,
  },
  {
    title: 'Global MCP Servers',
    description: 'Manage MCP servers shared across every workspace.',
    to: '/admin/global-mcp-servers',
    icon: ShieldCheck,
  },
  {
    title: 'Git hosts',
    description: 'Manage the Git hosts that Work Station may connect to.',
    to: '/admin/git-hosts',
    icon: GitBranch,
  },
  {
    title: 'Public endpoints',
    description:
      'Set the address where Telegram, Linear, Plane and MCP sign-ins reach Butter.',
    to: '/admin/endpoints',
    icon: Globe,
  },
  {
    title: 'Quotas',
    description:
      'Limit what a user and a workspace may take, and see what each one uses.',
    to: '/admin/quotas',
    icon: Gauge,
  },
]
