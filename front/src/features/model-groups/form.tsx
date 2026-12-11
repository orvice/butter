import { useEffect, useMemo } from 'react'
import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import type { ModelGroup } from '@/types/api'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useModelProviders } from '@/api/model-providers'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { PageActions } from '@/components/butter/page-parts'
import { CopyField } from '@/features/linear/shared'
import {
  DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS,
  MAX_FIRST_OUTPUT_TIMEOUT_SECONDS,
  blankMemberRow,
  formValuesToModelGroup,
  groupRef,
  groupToFormValues,
  modelGroupFormSchema,
  reorderMembers,
  type ModelGroupFormValues,
} from './members'

type ModelGroupFormProps = {
  mode: 'create' | 'edit'
  initialValue?: ModelGroup
  loading?: boolean
  submitLabel: string
  onCancel: () => void
  onSubmit: (group: ModelGroup) => void
}

export function ModelGroupForm({
  mode,
  initialValue,
  loading,
  submitLabel,
  onCancel,
  onSubmit,
}: ModelGroupFormProps) {
  const { data: providersData } = useModelProviders()
  const providers = useMemo(
    () => providersData?.model_providers ?? [],
    [providersData?.model_providers]
  )

  const form = useForm<ModelGroupFormValues>({
    resolver: zodResolver(modelGroupFormSchema),
    defaultValues: groupToFormValues(),
  })

  const { fields, append, remove, replace } = useFieldArray({
    control: form.control,
    name: 'members',
  })

  const watchedMembers = useWatch({ control: form.control, name: 'members' })

  const providerModels = useMemo(() => {
    const map = new Map<string, string[]>()
    for (const provider of providers) {
      const names = (provider.models ?? [])
        .map((model) => model.name?.trim())
        .filter((name): name is string => Boolean(name))
      map.set(provider.name, names)
    }
    return map
  }, [providers])

  useEffect(() => {
    form.reset(groupToFormValues(initialValue))
  }, [form, initialValue])

  function handleSubmit(values: ModelGroupFormValues) {
    onSubmit(formValuesToModelGroup(values, initialValue))
  }

  const membersError =
    form.formState.errors.members?.root?.message ??
    form.formState.errors.members?.message

  return (
    <Form {...form}>
      <form
        noValidate
        onSubmit={form.handleSubmit(handleSubmit)}
        className='space-y-6'
      >
        {mode === 'edit' && initialValue?.group_id ? (
          <Card>
            <CardHeader>
              <CardTitle>Reference</CardTitle>
            </CardHeader>
            <CardContent>
              <CopyField
                id='model-group-ref'
                label='Group reference'
                value={groupRef(initialValue.group_id)}
                emptyHint='Save the group to get a reference'
              />
              <p className='mt-2 text-xs text-muted-foreground'>
                Use this string wherever a model name is accepted (for example
                an agent&apos;s default model).
              </p>
            </CardContent>
          </Card>
        ) : null}

        <Card>
          <CardHeader>
            <CardTitle>Group</CardTitle>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField
              control={form.control}
              name='name'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Display name</FormLabel>
                  <FormControl>
                    <Input placeholder='Primary failover' {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='firstOutputTimeoutSeconds'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>First-output timeout (seconds)</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      max={MAX_FIRST_OUTPUT_TIMEOUT_SECONDS}
                      step={1}
                      placeholder={`Default (${DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS})`}
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    Per-attempt wait for the first model output. Leave blank to
                    use the default ({DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS}{' '}
                    seconds); maximum {MAX_FIRST_OUTPUT_TIMEOUT_SECONDS}.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
            <CardTitle>Members</CardTitle>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => append(blankMemberRow())}
            >
              <Plus className='mr-1 h-3 w-3' /> Add member
            </Button>
          </CardHeader>
          <CardContent className='space-y-4'>
            <p className='text-xs text-muted-foreground'>
              Ordered failover members. Each row binds a provider to an actual
              model ID (not an alias). The same model ID on two providers is
              allowed.
            </p>
            {fields.length === 0 ? (
              <div className='rounded-md border border-dashed p-4 text-sm text-muted-foreground'>
                No members configured yet. Add at least one member.
              </div>
            ) : (
              <ul aria-label='Members' className='space-y-3'>
                {fields.map((row, index) => {
                  const providerName = watchedMembers?.[index]?.provider ?? ''
                  const modelOptions = providerModels.get(providerName) ?? []
                  return (
                    <li
                      key={row.id}
                      className='grid gap-3 rounded-md border p-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] lg:items-start'
                    >
                      <FormField
                        control={form.control}
                        name={`members.${index}.provider`}
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>Provider</FormLabel>
                            <Select
                              onValueChange={(value) => {
                                if (!value) return
                                field.onChange(value)
                                const models = providerModels.get(value) ?? []
                                const currentModel = form.getValues(
                                  `members.${index}.model`
                                )
                                if (
                                  currentModel &&
                                  !models.includes(currentModel)
                                ) {
                                  form.setValue(`members.${index}.model`, '')
                                }
                              }}
                              value={field.value}
                            >
                              <FormControl>
                                <SelectTrigger>
                                  <SelectValue placeholder='Select provider' />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                {providers.map((provider) => (
                                  <SelectItem
                                    key={provider.name}
                                    value={provider.name}
                                  >
                                    {provider.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                      <FormField
                        control={form.control}
                        name={`members.${index}.model`}
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>Model ID</FormLabel>
                            <Select
                              onValueChange={(value) => {
                                if (value) field.onChange(value)
                              }}
                              value={field.value}
                              disabled={!providerName}
                            >
                              <FormControl>
                                <SelectTrigger>
                                  <SelectValue
                                    placeholder={
                                      providerName
                                        ? 'Select model'
                                        : 'Choose a provider first'
                                    }
                                  />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                {modelOptions.map((modelName) => (
                                  <SelectItem key={modelName} value={modelName}>
                                    {modelName}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                      <div className='flex items-center gap-1 lg:mt-8'>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          disabled={index === 0}
                          aria-label={`Move member ${index + 1} up`}
                          onClick={() => {
                            const next = reorderMembers(
                              form.getValues('members'),
                              index,
                              index - 1
                            )
                            replace(next)
                          }}
                        >
                          <ArrowUp className='h-4 w-4' />
                        </Button>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          disabled={index >= fields.length - 1}
                          aria-label={`Move member ${index + 1} down`}
                          onClick={() => {
                            const next = reorderMembers(
                              form.getValues('members'),
                              index,
                              index + 1
                            )
                            replace(next)
                          }}
                        >
                          <ArrowDown className='h-4 w-4' />
                        </Button>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          onClick={() => remove(index)}
                          aria-label={`Remove member ${index + 1}`}
                        >
                          <Trash2 className='h-4 w-4' />
                        </Button>
                      </div>
                    </li>
                  )
                })}
              </ul>
            )}
            {membersError ? (
              <p role='alert' className='text-sm font-medium text-destructive'>
                {membersError}
              </p>
            ) : null}
          </CardContent>
        </Card>

        <PageActions>
          <Button type='button' variant='outline' onClick={onCancel}>
            Cancel
          </Button>
          <Button type='submit' disabled={loading}>
            {loading ? 'Saving...' : submitLabel}
          </Button>
        </PageActions>
      </form>
    </Form>
  )
}
