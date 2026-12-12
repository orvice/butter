import { useMemo } from 'react'
import { useModelGroups } from '@/api/model-groups'
import { useModelProviders } from '@/api/model-providers'
import { Badge } from '@/components/ui/badge'
import { FormControl } from '@/components/ui/form'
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
  agentModelSelectOptions,
  type WorkspaceModelRefOption,
} from '@/features/model-groups/model-ref-options'

type AgentModelSelectProps = {
  value?: string
  onChange: (value: string) => void
}

function ModelRefSelectItem({ option }: { option: WorkspaceModelRefOption }) {
  const unavailable = option.unavailable
  return (
    <SelectItem key={option.value} value={option.value} disabled={unavailable}>
      <div className='flex flex-col'>
        <span className='flex items-center gap-2'>
          {option.label}
          {option.kind === 'group' && !unavailable && (
            <Badge variant='secondary' className='text-[10px]'>
              Group
            </Badge>
          )}
          {unavailable && (
            <span className='text-xs text-muted-foreground'>(unavailable)</span>
          )}
        </span>
        {option.description && (
          <span className='text-xs text-muted-foreground'>
            {option.description}
          </span>
        )}
      </div>
    </SelectItem>
  )
}

export function AgentModelSelect({ value, onChange }: AgentModelSelectProps) {
  const { data: providersData, isLoading: providersLoading } =
    useModelProviders()
  const { data: groupsData, isLoading: groupsLoading } = useModelGroups()
  const isLoading = providersLoading || groupsLoading

  const { groupOptions, modelOptions, unavailable } = useMemo(() => {
    const options = agentModelSelectOptions(
      providersData?.model_providers,
      groupsData?.model_groups,
      value
    )
    const groups = options.filter((option) => option.kind === 'group')
    const models = options.filter(
      (option) => option.kind === 'model' && !option.unavailable
    )
    const missing = options.find((option) => option.unavailable)
    return {
      groupOptions: groups.filter((option) => !option.unavailable),
      modelOptions: models,
      unavailable: missing,
    }
  }, [providersData?.model_providers, groupsData?.model_groups, value])

  const optionCount =
    groupOptions.length + modelOptions.length + (unavailable ? 1 : 0)

  return (
    <Select
      onValueChange={(nextValue) => nextValue && onChange(nextValue)}
      value={value || undefined}
      disabled={isLoading || optionCount === 0}
    >
      <FormControl>
        <SelectTrigger>
          <SelectValue
            placeholder={isLoading ? 'Loading models...' : 'Select a model'}
          />
        </SelectTrigger>
      </FormControl>
      <SelectContent>
        {groupOptions.length > 0 && (
          <SelectGroup>
            <SelectLabel>Model groups</SelectLabel>
            {groupOptions.map((option) => (
              <ModelRefSelectItem key={option.value} option={option} />
            ))}
          </SelectGroup>
        )}
        {modelOptions.length > 0 && (
          <SelectGroup>
            <SelectLabel>Models</SelectLabel>
            {modelOptions.map((option) => (
              <ModelRefSelectItem key={option.value} option={option} />
            ))}
          </SelectGroup>
        )}
        {unavailable && <ModelRefSelectItem option={unavailable} />}
      </SelectContent>
    </Select>
  )
}
