import { useMemo } from 'react'
import { Link } from '@tanstack/react-router'
import type { Agent } from '@/types/api'
import { useAgents } from '@/api/agents'
import { Skeleton } from '@/components/ui/skeleton'
import { AgentAvatar } from '@/components/butter/primitives'
import { agentIconUrl } from '@/features/agents/icon-utils'
import { isSelectableAgent } from './agents'
import type { DialOption } from './dial-options'
import { DialPicker } from './dial-picker'

function SmallAvatar({ agent }: { agent: Agent }) {
  return (
    <AgentAvatar
      name={agent.name}
      iconUrl={agentIconUrl(agent) || undefined}
      size='sm'
      className='size-4 rounded text-[0.6rem]'
    />
  )
}

// AgentSelector picks the agent a new chat starts with, from every runnable
// agent in the workspace, searchable by name and description.
export function AgentSelector({
  selected,
  onPick,
}: {
  selected: Agent | null
  onPick: (agent: Agent) => void
}) {
  const { data, isLoading } = useAgents({ page_size: 200 })
  const agents = useMemo(
    () => (data?.agents ?? []).filter(isSelectableAgent),
    [data]
  )
  const options = useMemo(
    () =>
      agents.map((agent): DialOption => ({
        value: agent.agent_id ?? '',
        label: agent.name,
        detail: agent.description,
        icon: <SmallAvatar agent={agent} />,
        testId: `agent-option-${agent.agent_id}`,
      })),
    [agents]
  )

  if (isLoading) return <Skeleton className='h-6 w-28 rounded-md' />

  if (agents.length === 0) {
    return (
      <p className='min-w-0 truncate px-2 text-[0.8rem] text-muted-foreground'>
        No agents available.{' '}
        <Link
          to='/agents/create'
          className='font-medium text-foreground underline-offset-4 hover:underline'
        >
          Create an agent
        </Link>
      </p>
    )
  }

  return (
    <DialPicker
      label='Agent'
      listLabel='Agents'
      noun='agents'
      options={options}
      value={selected?.agent_id ?? null}
      onPick={(id) => {
        const agent = agents.find((a) => a.agent_id === id)
        if (agent) onPick(agent)
      }}
      placeholder='Choose an agent…'
      triggerIcon={selected && <SmallAvatar agent={selected} />}
      triggerTestId='agent-selector-trigger'
    />
  )
}
