import { useMemo } from 'react'
import type { Agent, ModelProvider } from '@/types/api'
import { useModelGroups } from '@/api/model-groups'
import { useModelProviders } from '@/api/model-providers'
import {
  chatModelRefSelectOptions,
  modelOptionsFromProviders,
  type WorkspaceModelRefOption,
} from '@/features/model-groups/model-ref-options'
import type { DialOption } from './dial-options'
import { DialPicker } from './dial-picker'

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

// modelDialOptions are what the model dial offers: the agent's own model,
// the model groups, then the models, those of a provider next to each other.
function modelDialOptions(
  catalog: ReturnType<typeof chatModelRefSelectOptions>
): DialOption[] {
  const option = (o: WorkspaceModelRefOption): DialOption => {
    const note = o.unavailable ? ' (unavailable)' : ''
    const isGroup = o.kind === 'group'
    return {
      value: o.value,
      label: o.label,
      name: isGroup
        ? `${o.label} Group${note}`
        : `${o.label}${o.provider ? ` · ${o.provider}` : ''}${note}`,
      detail: (isGroup ? 'Model group' : (o.provider ?? 'Model')) + note,
      group: isGroup ? 'Groups' : o.provider,
      disabled: o.unavailable,
    }
  }
  const byProvider = [...catalog.models].sort((a, b) =>
    (a.provider ?? '').localeCompare(b.provider ?? '')
  )
  return [
    {
      value: '',
      label: 'Default model',
      name: 'Agent default model',
      detail: 'The model the agent is set up with',
    },
    ...(catalog.unavailable ? [option(catalog.unavailable)] : []),
    ...catalog.groups.map(option),
    ...byProvider.map(option),
  ]
}

// ChatModelSelector picks the model the next runs use: the agent's own (the
// empty value), or a model or model group of the workspace instead of it.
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

  const options = useMemo(
    () =>
      modelDialOptions(
        chatModelRefSelectOptions(
          providersData?.model_providers,
          groupsData?.model_groups,
          value
        )
      ),
    [providersData?.model_providers, groupsData?.model_groups, value]
  )

  return (
    <DialPicker
      label='Chat model'
      listLabel='Models'
      noun='models'
      triggerRole='combobox'
      options={options}
      value={value.trim()}
      onPick={onChange}
      placeholder='Default model'
      disabled={disabled || isLoading || isError || groupsLoading}
    />
  )
}
