import { useMemo } from 'react'
import type { Agent, ModelProvider } from '@/types/api'
import { useModelGroups } from '@/api/model-groups'
import { useModelProviders } from '@/api/model-providers'
import { Badge } from '@/components/ui/badge'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  CHAT_AGENT_DEFAULT_VALUE,
  chatModelRefSelectOptions,
  chatSelectValue,
  modelOptionsFromProviders,
  storedRefFromChatSelect,
  type WorkspaceModelRefOption,
} from '@/features/model-groups/model-ref-options'

export function supportsChatModelOverride(agent: Agent | null | undefined) {
  return (
    !!agent &&
    (!agent.type ||
      agent.type === 'AGENT_TYPE_UNSPECIFIED' ||
      agent.type === 'AGENT_TYPE_LLM')
  )
}

/** @deprecated use modelOptionsFromProviders from model-ref-options */
export function chatModelOptions(providers: ModelProvider[] = []) {
  return modelOptionsFromProviders(providers).map((option) => ({
    value: option.value,
    label: option.label,
    provider: option.provider ?? '',
  }))
}

function ChatModelOptionItem({ option }: { option: WorkspaceModelRefOption }) {
  if (option.kind === 'group') {
    return (
      <SelectItem
        key={option.value}
        value={option.value}
        disabled={option.unavailable}
      >
        <span className='flex items-center gap-2'>
          {option.label}
          <Badge variant='secondary' className='text-[10px]'>
            Group
          </Badge>
          {option.unavailable && (
            <span className='text-muted-foreground'>(unavailable)</span>
          )}
        </span>
      </SelectItem>
    )
  }
  return (
    <SelectItem
      key={option.value}
      value={chatSelectValue(option.value)}
      disabled={option.unavailable}
    >
      {option.label} · {option.provider}
      {option.unavailable && ' (unavailable)'}
    </SelectItem>
  )
}

export function ChatModelSelector({
  value,
  onChange,
  disabled = false,
}: {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
}) {
  const { data: providersData, isLoading, isError } = useModelProviders()
  const { data: groupsData, isLoading: groupsLoading } = useModelGroups()

  const catalog = useMemo(
    () =>
      chatModelRefSelectOptions(
        providersData?.model_providers,
        groupsData?.model_groups,
        value
      ),
    [providersData?.model_providers, groupsData?.model_groups, value]
  )

  return (
    <Select
      value={chatSelectValue(value)}
      onValueChange={(next) => {
        if (next) onChange(storedRefFromChatSelect(next))
      }}
      disabled={disabled || isLoading || isError || groupsLoading}
    >
      <SelectTrigger aria-label='Chat model' className='w-64'>
        <SelectValue
          placeholder={isLoading ? 'Loading models…' : 'Agent default model'}
        />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={CHAT_AGENT_DEFAULT_VALUE}>
          Agent default model
        </SelectItem>
        {catalog.unavailable && (
          <SelectItem
            value={chatSelectValue(catalog.unavailable.value)}
            disabled
          >
            {catalog.unavailable.label} (unavailable)
          </SelectItem>
        )}
        {catalog.groups.length > 0 && (
          <SelectGroup>
            <SelectLabel>Model groups</SelectLabel>
            {catalog.groups.map((option) => (
              <ChatModelOptionItem key={option.value} option={option} />
            ))}
          </SelectGroup>
        )}
        {catalog.models.length > 0 && (
          <SelectGroup>
            <SelectLabel>Models</SelectLabel>
            {catalog.models.map((option) => (
              <ChatModelOptionItem key={option.value} option={option} />
            ))}
          </SelectGroup>
        )}
      </SelectContent>
    </Select>
  )
}
