import type { ModelGroup, ModelProvider } from '@/types/api'
import { GROUP_REF_PREFIX, groupRef } from './members'

export type ModelRefKind = 'model' | 'group'

export type WorkspaceModelRefOption = {
  value: string
  label: string
  kind: ModelRefKind
  /** Provider display name for single models. */
  provider?: string
  /** Secondary line for agent model select. */
  description?: string
  unavailable?: boolean
}

export const CHAT_AGENT_DEFAULT_VALUE = '__agent_default__'
const MODEL_SELECT_PREFIX = 'model:'

export function isGroupRef(ref: string): boolean {
  return (
    ref.startsWith(GROUP_REF_PREFIX) && ref.length > GROUP_REF_PREFIX.length
  )
}

export function parseGroupRef(ref: string): string | null {
  if (!isGroupRef(ref)) return null
  return ref.slice(GROUP_REF_PREFIX.length)
}

export function modelOptionsFromProviders(
  providers: ModelProvider[] = []
): WorkspaceModelRefOption[] {
  const seen = new Set<string>()
  const options: WorkspaceModelRefOption[] = []

  for (const provider of providers) {
    for (const model of provider.models ?? []) {
      const value = (model.alias || model.name || '').trim()
      if (!value || seen.has(value)) continue
      seen.add(value)
      options.push({
        value,
        label: model.alias || model.name,
        kind: 'model',
        provider: provider.name,
        description: model.alias
          ? `${model.name} · ${provider.name}`
          : provider.name,
      })
    }
  }

  return options.sort((a, b) => a.label.localeCompare(b.label))
}

export function groupOptionsFromCatalog(
  groups: ModelGroup[] = []
): WorkspaceModelRefOption[] {
  return [...groups]
    .filter((group) => Boolean(group.group_id))
    .map((group) => ({
      value: groupRef(group.group_id),
      label: group.name,
      kind: 'group' as const,
      description: 'Model group',
    }))
    .sort((a, b) => a.label.localeCompare(b.label))
}

export function workspaceModelRefOptions(
  providers: ModelProvider[] = [],
  groups: ModelGroup[] = []
): { models: WorkspaceModelRefOption[]; groups: WorkspaceModelRefOption[] } {
  return {
    groups: groupOptionsFromCatalog(groups),
    models: modelOptionsFromProviders(providers),
  }
}

export function refIsKnown(
  ref: string,
  providers: ModelProvider[] = [],
  groups: ModelGroup[] = []
): boolean {
  const trimmed = ref.trim()
  if (!trimmed) return false
  const { models, groups: groupOpts } = workspaceModelRefOptions(
    providers,
    groups
  )
  return (
    models.some((option) => option.value === trimmed) ||
    groupOpts.some((option) => option.value === trimmed)
  )
}

export function labelForModelRef(
  ref: string,
  providers: ModelProvider[] = [],
  groups: ModelGroup[] = []
): string | null {
  const trimmed = ref.trim()
  if (!trimmed) return null
  const { models, groups: groupOpts } = workspaceModelRefOptions(
    providers,
    groups
  )
  return (
    models.find((option) => option.value === trimmed)?.label ??
    groupOpts.find((option) => option.value === trimmed)?.label ??
    null
  )
}

export function unavailableModelRefOption(
  ref: string
): WorkspaceModelRefOption {
  const trimmed = ref.trim()
  return {
    value: trimmed,
    label: trimmed,
    kind: isGroupRef(trimmed) ? 'group' : 'model',
    unavailable: true,
    description: 'Unavailable',
  }
}

/** Options for agent model select, preserving a missing saved ref. */
export function agentModelSelectOptions(
  providers: ModelProvider[] = [],
  groups: ModelGroup[] = [],
  currentValue?: string
): WorkspaceModelRefOption[] {
  const { models, groups: groupOpts } = workspaceModelRefOptions(
    providers,
    groups
  )
  const trimmed = currentValue?.trim()
  if (trimmed && !refIsKnown(trimmed, providers, groups)) {
    return [...groupOpts, ...models, unavailableModelRefOption(trimmed)]
  }
  return [...groupOpts, ...models]
}

export function chatSelectValue(storedRef: string): string {
  const trimmed = storedRef.trim()
  if (!trimmed) return CHAT_AGENT_DEFAULT_VALUE
  if (isGroupRef(trimmed)) return trimmed
  return `${MODEL_SELECT_PREFIX}${trimmed}`
}

export function storedRefFromChatSelect(selectValue: string): string {
  if (selectValue === CHAT_AGENT_DEFAULT_VALUE) return ''
  if (isGroupRef(selectValue)) return selectValue
  if (selectValue.startsWith(MODEL_SELECT_PREFIX)) {
    return selectValue.slice(MODEL_SELECT_PREFIX.length)
  }
  return selectValue
}

export function chatModelRefSelectOptions(
  providers: ModelProvider[] = [],
  groups: ModelGroup[] = [],
  currentValue?: string
): {
  groups: WorkspaceModelRefOption[]
  models: WorkspaceModelRefOption[]
  unavailable?: WorkspaceModelRefOption
} {
  const catalog = workspaceModelRefOptions(providers, groups)
  const trimmed = currentValue?.trim()
  if (trimmed && !refIsKnown(trimmed, providers, groups)) {
    return {
      ...catalog,
      unavailable: unavailableModelRefOption(trimmed),
    }
  }
  return catalog
}
