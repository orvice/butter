import { useAgentFileSpaces } from '@/api/agent-files'
import { useAPITokens } from '@/api/apitokens'
import { useBarkDestinations } from '@/api/bark-destinations'
import { useButterBoxes } from '@/api/butterboxes'
import { useDaemonRuntimes } from '@/api/daemons'
import { useLinearApps } from '@/api/linear'
import { useMCPGatewayKeys } from '@/api/mcp-gateway'
import { useMCPServers } from '@/api/mcp-servers'
import { useModelGroups } from '@/api/model-groups'
import { useModelProviders } from '@/api/model-providers'
import { useNotifyGroups } from '@/api/notify-groups'
import { usePlaneApps } from '@/api/plane'
import { useWorkspaceUsage } from '@/api/quotas'
import { useRemoteAgents } from '@/api/remote-agents'
import { useTelegramChannels } from '@/api/telegram'
import { useWorkspaceMemoryConfig } from '@/api/workspace-memory'
import { useWorkspaceMembers } from '@/api/workspaces'
import { usageState } from '@/lib/quota'
import { useWorkspace } from '@/context/workspace-provider'
import { useNeedsYou } from '@/features/dashboard/use-needs-you'
import { keyStatus } from '@/features/mcp-gateway/grants'

// Fact is how a setting stands, in a few words.
export interface Fact {
  text?: string
  // attention is what somebody has to do there.
  attention?: string
}

// What cannot be read, or not by this user, has no fact: Manage then only
// leads there.
const QUIET = { quiet: true }

function count(items: readonly unknown[] | undefined, one: string): Fact {
  if (!items) return {}
  if (items.length === 0) return { text: 'Not set up' }
  return { text: `${items.length} ${one}${items.length === 1 ? '' : 's'}` }
}

function names(items: readonly { name: string }[] | undefined): Fact {
  if (!items?.length) return count(items, '')
  const more = items.length - 2
  return {
    text:
      items
        .slice(0, 2)
        .map((item) => item.name)
        .join(', ') + (more > 0 ? ` and ${more} more` : ''),
  }
}

/** How each setting of the workspace stands, by the path of its page. */
export function useFacts(): Record<string, Fact | undefined> {
  const { selectedWorkspaceId } = useWorkspace()
  const servers = useMCPServers({ meta: QUIET }).data?.mcp_servers
  const signIns = useNeedsYou().items.filter(
    (item) => item.kind === 'sign-in'
  ).length
  const keys = useMCPGatewayKeys(
    selectedWorkspaceId,
    !!selectedWorkspaceId,
    QUIET
  ).data?.filter((key) => keyStatus(key) === 'active')
  const memory = useWorkspaceMemoryConfig(QUIET).data
  const usage = useWorkspaceUsage(selectedWorkspaceId, QUIET).data
  const full = usage?.filter((u) => usageState(u) === 'reached').length ?? 0
  const members = useWorkspaceMembers(selectedWorkspaceId, QUIET).data?.members
  const tokens = useAPITokens(QUIET).data?.tokens?.filter((t) => !t.revoked)

  return {
    '/mcp-servers': {
      ...count(servers, 'server'),
      attention: signIns > 0 ? `${signIns} to sign in to again` : undefined,
    },
    '/mcp-gateway-keys': count(keys, 'key'),
    '/remote-agents': count(
      useRemoteAgents(QUIET).data?.remote_agents,
      'agent'
    ),
    '/agent-files': count(useAgentFileSpaces(QUIET).data?.spaces, 'space'),
    '/telegram-channels': count(useTelegramChannels(QUIET).data, 'bot'),
    '/linear-apps': count(useLinearApps(QUIET).data, 'app'),
    '/plane-apps': count(usePlaneApps(QUIET).data, 'app'),
    '/notify-groups': count(
      useNotifyGroups(QUIET).data?.notify_groups,
      'group'
    ),
    '/bark-destinations': count(useBarkDestinations(QUIET).data, 'device'),
    '/model-providers': names(useModelProviders(QUIET).data?.model_providers),
    '/model-groups': count(useModelGroups(QUIET).data?.model_groups, 'group'),
    '/butterboxes': count(useButterBoxes(QUIET).data, 'box'),
    '/daemons': count(useDaemonRuntimes(QUIET).data?.runtimes, 'runtime'),
    '/workspaces': members?.length ? count(members, 'member') : {},
    '/memory':
      memory === undefined
        ? {}
        : { text: memory ? (memory.enabled ? 'On' : 'Off') : 'Not set up' },
    '/usage': {
      attention:
        full > 0 ? `${full} limit${full === 1 ? '' : 's'} reached` : undefined,
    },
    '/api-tokens': count(tokens, 'token'),
  }
}
