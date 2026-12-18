import { useEffect } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Plus, Trash2 } from 'lucide-react'
import { useBarkDestinations } from '@/api/bark-destinations'
import { useTelegramDestinations } from '@/api/telegram'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/components/ui/form'
import { PageActions } from '@/components/butter/page-parts'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import type { NotifyGroup, NotifyTarget, NotifyTargetType } from '@/types/api'

const TARGET_TYPES = [
  'NOTIFY_TARGET_TYPE_TELEGRAM',
  'NOTIFY_TARGET_TYPE_LARK_WEBHOOK',
  'NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK',
  'NOTIFY_TARGET_TYPE_BARK',
] as const

const BARK_LEVELS = ['active', 'timeSensitive', 'passive', 'critical'] as const
const BARK_LEVEL_DEFAULT = '__default__'

function isHttpUrl(value: string): boolean {
  try {
    const u = new URL(value)
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.host
  } catch {
    return false
  }
}

function hasUrlScheme(value: string): boolean {
  try {
    return !!new URL(value).protocol
  } catch {
    return false
  }
}

const TARGET_TYPE_LABELS: Record<(typeof TARGET_TYPES)[number], string> = {
  NOTIFY_TARGET_TYPE_TELEGRAM: 'Telegram',
  NOTIFY_TARGET_TYPE_LARK_WEBHOOK: 'Lark Webhook',
  NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK: 'Discord Webhook',
  NOTIFY_TARGET_TYPE_BARK: 'Bark',
}


const targetSchema = z.object({
  name: z.string().optional(),
  enabled: z.boolean(),
  type: z.enum(TARGET_TYPES),
  telegram_destination_id: z.string().optional(),
  lark_webhook_url: z.string().optional(),
  lark_secret: z.string().optional(),
  discord_webhook_url: z.string().optional(),
  discord_username: z.string().optional(),
  discord_avatar_url: z.string().optional(),
  discord_thread_id: z.string().optional(),
  bark_destination_id: z.string().optional(),
  bark_group: z.string().optional(),
  bark_level: z.string().optional(),
  bark_sound: z.string().optional(),
  bark_icon: z.string().optional(),
  bark_url: z.string().optional(),
  metadata: z.record(z.string(), z.string()).optional(),
}).superRefine((target, ctx) => {
  if (target.type === 'NOTIFY_TARGET_TYPE_TELEGRAM' && !target.telegram_destination_id?.trim()) {
    ctx.addIssue({
      code: 'custom',
      path: ['telegram_destination_id'],
      message: 'Select a Telegram destination',
    })
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_LARK_WEBHOOK' && !target.lark_webhook_url?.trim()) {
    ctx.addIssue({ code: 'custom', path: ['lark_webhook_url'], message: 'Webhook URL is required' })
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK' && !target.discord_webhook_url?.trim()) {
    ctx.addIssue({ code: 'custom', path: ['discord_webhook_url'], message: 'Webhook URL is required' })
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_BARK') {
    if (!target.bark_destination_id?.trim()) {
      ctx.addIssue({
        code: 'custom',
        path: ['bark_destination_id'],
        message: 'Select a Bark Destination',
      })
    }
    const level = target.bark_level?.trim()
    if (level && !(BARK_LEVELS as readonly string[]).includes(level)) {
      ctx.addIssue({ code: 'custom', path: ['bark_level'], message: 'Invalid level' })
    }
    const icon = target.bark_icon?.trim()
    if (icon && !isHttpUrl(icon)) {
      ctx.addIssue({ code: 'custom', path: ['bark_icon'], message: 'Must be an http(s) URL' })
    }
    const clickUrl = target.bark_url?.trim()
    if (clickUrl && !hasUrlScheme(clickUrl)) {
      ctx.addIssue({ code: 'custom', path: ['bark_url'], message: 'Must be a URL with a scheme' })
    }
  }
})

const schema = z.object({
  name: z.string().min(1, 'Name is required'),
  enabled: z.boolean(),
  targets: z.array(targetSchema),
})

type FormValues = z.infer<typeof schema>
type TargetFormValue = FormValues['targets'][number]

type NotifyGroupFormProps = {
  initialValue?: NotifyGroup
  submitting?: boolean
  submitLabel: string
  onSubmit: (group: NotifyGroup) => void
}

export function NotifyGroupForm({ initialValue, submitting, submitLabel, onSubmit }: NotifyGroupFormProps) {
  const navigate = useNavigate()
  // Outbound Telegram addressing is destination-only; the form offers the
  // workspace's destinations instead of raw credentials (issue #264).
  const { data: telegramDestinations = [] } = useTelegramDestinations()
  // Bark addressing is destination-only too: the device key and server live on
  // the Bark Destination, the target only binds to it and may override pushes.
  const { data: barkDestinations = [] } = useBarkDestinations()
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: groupToFormValues(initialValue),
  })
  const { fields, append, remove } = useFieldArray({ control: form.control, name: 'targets' })
  const watchedTargets = useWatch({ control: form.control, name: 'targets' })

  useEffect(() => {
    form.reset(groupToFormValues(initialValue))
  }, [form, initialValue])

  function handleSubmit(values: FormValues) {
    onSubmit({
      name: values.name.trim(),
      enabled: values.enabled,
      targets: values.targets.map(formTargetToNotifyTarget),
      metadata: initialValue?.metadata,
    })
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(handleSubmit)} className='space-y-6'>
        <Card>
          <CardHeader><CardTitle>Notify Group</CardTitle></CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='name' render={({ field }) => (
              <FormItem>
                <FormLabel>Name</FormLabel>
                <FormControl><Input placeholder='ops-alerts' disabled={!!initialValue} {...field} /></FormControl>
                <FormMessage />
              </FormItem>
            )} />
            <FormField control={form.control} name='enabled' render={({ field }) => (
              <FormItem className='flex items-center gap-3'>
                <FormLabel>Enabled</FormLabel>
                <FormControl><Switch checked={field.value} onCheckedChange={field.onChange} /></FormControl>
              </FormItem>
            )} />
          </CardContent>
        </Card>

        <Card>
          <CardHeader className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
            <CardTitle>Targets</CardTitle>
            <Button type='button' variant='outline' size='sm' onClick={() => append(blankTarget())}>
              <Plus className='mr-1 h-3 w-3' /> Add target
            </Button>
          </CardHeader>
          <CardContent className='space-y-4'>
            {fields.length === 0 ? (
              <div className='rounded-md border border-dashed p-4 text-sm text-muted-foreground'>
                No notification targets configured.
              </div>
            ) : (
              fields.map((target, index) => {
                const targetType = watchedTargets?.[index]?.type ?? target.type

                return (
                  <div key={target.id} className='space-y-4 rounded-md border p-4'>
                    <div className='grid gap-4 lg:grid-cols-[1fr_220px_auto] lg:items-end'>
                      <FormField control={form.control} name={`targets.${index}.name`} render={({ field }) => (
                        <FormItem>
                          <FormLabel>Target Name</FormLabel>
                          <FormControl><Input placeholder='ops-telegram' {...field} /></FormControl>
                          <FormMessage />
                        </FormItem>
                      )} />
                      <FormField control={form.control} name={`targets.${index}.type`} render={({ field }) => (
                        <FormItem>
                          <FormLabel>Type</FormLabel>
                          <Select onValueChange={field.onChange} value={field.value}>
                            <FormControl>
                              <SelectTrigger>
                                <span className='truncate'>{TARGET_TYPE_LABELS[field.value]}</span>
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              <SelectItem value='NOTIFY_TARGET_TYPE_TELEGRAM'>Telegram</SelectItem>
                              <SelectItem value='NOTIFY_TARGET_TYPE_LARK_WEBHOOK'>Lark Webhook</SelectItem>
                              <SelectItem value='NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK'>Discord Webhook</SelectItem>
                              <SelectItem value='NOTIFY_TARGET_TYPE_BARK'>Bark</SelectItem>
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )} />
                      <div className='flex items-center justify-between gap-3 lg:justify-end'>
                        <FormField control={form.control} name={`targets.${index}.enabled`} render={({ field }) => (
                          <FormItem className='flex items-center gap-3'>
                            <FormLabel>Enabled</FormLabel>
                            <FormControl><Switch checked={field.value} onCheckedChange={field.onChange} /></FormControl>
                          </FormItem>
                        )} />
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          onClick={() => remove(index)}
                          aria-label='Remove target'
                        >
                          <Trash2 className='h-4 w-4' />
                        </Button>
                      </div>
                    </div>

                    {targetType === 'NOTIFY_TARGET_TYPE_TELEGRAM' && (
                      <FormField control={form.control} name={`targets.${index}.telegram_destination_id`} render={({ field }) => (
                        <FormItem>
                          <FormLabel>Telegram destination</FormLabel>
                          <Select onValueChange={field.onChange} value={field.value || undefined}>
                            <FormControl>
                              <SelectTrigger aria-label='Telegram destination'>
                                <SelectValue placeholder='Select a destination' />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {telegramDestinations.map((destination) => (
                                <SelectItem key={destination.id} value={destination.id}>
                                  {destination.name || destination.key}
                                  {destination.messageThreadId
                                    ? ` \u00b7 topic ${destination.messageThreadId}`
                                    : ''}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <FormDescription>
                            The destination owns the chat, the optional forum topic, and the bot
                            credential. Manage them under Telegram Channels.
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )} />
                    )}

                    {targetType === 'NOTIFY_TARGET_TYPE_LARK_WEBHOOK' && (
                      <div className='grid gap-4 md:grid-cols-2'>
                        <FormField control={form.control} name={`targets.${index}.lark_webhook_url`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Webhook URL</FormLabel>
                            <FormControl><Input placeholder='https://open.larksuite.com/...' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.lark_secret`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Signing Secret</FormLabel>
                            <FormControl><Input type='password' placeholder='Optional secret' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                      </div>
                    )}

                    {targetType === 'NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK' && (
                      <div className='grid gap-4 md:grid-cols-2'>
                        <FormField control={form.control} name={`targets.${index}.discord_webhook_url`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Webhook URL</FormLabel>
                            <FormControl><Input placeholder='https://discord.com/api/webhooks/...' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.discord_username`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Username</FormLabel>
                            <FormControl><Input placeholder='Optional display name' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.discord_avatar_url`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Avatar URL</FormLabel>
                            <FormControl><Input placeholder='Optional avatar URL' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.discord_thread_id`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Thread ID</FormLabel>
                            <FormControl><Input placeholder='Optional thread ID' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                      </div>
                    )}

                    {targetType === 'NOTIFY_TARGET_TYPE_BARK' && (
                      <div className='grid gap-4 md:grid-cols-2'>
                        <FormField control={form.control} name={`targets.${index}.bark_destination_id`} render={({ field }) => {
                          const bound = field.value?.trim() ?? ''
                          const known = barkDestinations.some((d) => d.id === bound)
                          return (
                            <FormItem className='md:col-span-2'>
                              <FormLabel>Bark Destination</FormLabel>
                              <Select onValueChange={field.onChange} value={field.value || undefined}>
                                <FormControl>
                                  <SelectTrigger aria-label='Bark Destination'>
                                    <SelectValue placeholder='Select a Bark Destination' />
                                  </SelectTrigger>
                                </FormControl>
                                <SelectContent>
                                  {barkDestinations.map((d) => (
                                    <SelectItem key={d.id} value={d.id}>
                                      {d.name || d.key}{d.outboundEnabled ? '' : ' (disabled)'}
                                    </SelectItem>
                                  ))}
                                  {bound && !known && (
                                    <SelectItem value={bound}>Unknown ({bound})</SelectItem>
                                  )}
                                </SelectContent>
                              </Select>
                              <FormDescription>
                                The device key and server live on the Bark Destination. Fields below override its defaults when set.
                              </FormDescription>
                              <FormMessage />
                            </FormItem>
                          )
                        }} />
                        <FormField control={form.control} name={`targets.${index}.bark_group`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Group</FormLabel>
                            <FormControl><Input placeholder='Override the Destination group' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.bark_level`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Level</FormLabel>
                            <Select
                              onValueChange={(v) => field.onChange(v === BARK_LEVEL_DEFAULT ? '' : v)}
                              value={field.value || BARK_LEVEL_DEFAULT}
                            >
                              <FormControl>
                                <SelectTrigger aria-label='Bark level'>
                                  <SelectValue />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                <SelectItem value={BARK_LEVEL_DEFAULT}>Default</SelectItem>
                                {BARK_LEVELS.map((level) => (
                                  <SelectItem key={level} value={level}>{level}</SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.bark_sound`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Sound</FormLabel>
                            <FormControl><Input placeholder='Override sound, e.g. minuet' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.bark_icon`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Icon URL</FormLabel>
                            <FormControl><Input placeholder='Override icon URL (iOS 15+)' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                        <FormField control={form.control} name={`targets.${index}.bark_url`} render={({ field }) => (
                          <FormItem>
                            <FormLabel>Click URL</FormLabel>
                            <FormControl><Input placeholder='Override click URL or deep link' {...field} /></FormControl>
                            <FormMessage />
                          </FormItem>
                        )} />
                      </div>
                    )}
                  </div>
                )
              })
            )}
          </CardContent>
        </Card>

        <PageActions>
          <Button type='button' variant='outline' onClick={() => navigate({ to: '/notify-groups' })}>Cancel</Button>
          <Button type='submit' disabled={submitting}>{submitting ? 'Saving...' : submitLabel}</Button>
        </PageActions>
      </form>
    </Form>
  )
}

function blankTarget(): TargetFormValue {
  return {
    name: '',
    enabled: true,
    type: 'NOTIFY_TARGET_TYPE_TELEGRAM',
    telegram_destination_id: '',
    lark_webhook_url: '',
    lark_secret: '',
    discord_webhook_url: '',
    discord_username: '',
    discord_avatar_url: '',
    discord_thread_id: '',
    bark_destination_id: '',
    bark_group: '',
    bark_level: '',
    bark_sound: '',
    bark_icon: '',
    bark_url: '',
    metadata: undefined,
  }
}

function groupToFormValues(group?: NotifyGroup): FormValues {
  return {
    name: group?.name ?? '',
    enabled: group?.enabled ?? true,
    targets: (group?.targets ?? []).map(notifyTargetToFormTarget),
  }
}

function notifyTargetToFormTarget(target: NotifyTarget): TargetFormValue {
  return {
    ...blankTarget(),
    name: target.name ?? '',
    enabled: target.enabled ?? true,
    type: isSupportedTargetType(target.type) ? target.type : 'NOTIFY_TARGET_TYPE_TELEGRAM',
    telegram_destination_id: target.telegram?.destination_id ?? '',
    lark_webhook_url: target.lark?.webhook_url ?? '',
    lark_secret: target.lark?.secret ?? '',
    discord_webhook_url: target.discord?.webhook_url ?? '',
    discord_username: target.discord?.username ?? '',
    discord_avatar_url: target.discord?.avatar_url ?? '',
    discord_thread_id: target.discord?.thread_id ?? '',
    bark_destination_id: target.bark?.destination_id ?? '',
    bark_group: target.bark?.group ?? '',
    bark_level: target.bark?.level ?? '',
    bark_sound: target.bark?.sound ?? '',
    bark_icon: target.bark?.icon ?? '',
    bark_url: target.bark?.url ?? '',
    metadata: target.metadata,
  }
}

function formTargetToNotifyTarget(target: TargetFormValue): NotifyTarget {
  const base = {
    name: target.name?.trim() || undefined,
    enabled: target.enabled,
    type: target.type as NotifyTargetType,
    metadata: target.metadata,
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_TELEGRAM') {
    // Only the destination reference is sent: the raw bot token, chat ID,
    // parse mode, and thread ID are rejected by the API (issue #264).
    return {
      ...base,
      telegram: { destination_id: target.telegram_destination_id?.trim() || undefined },
    }
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_LARK_WEBHOOK') {
    return {
      ...base,
      lark: {
        webhook_url: target.lark_webhook_url?.trim() || undefined,
        secret: target.lark_secret?.trim() || undefined,
      },
    }
  }

  if (target.type === 'NOTIFY_TARGET_TYPE_BARK') {
    return {
      ...base,
      bark: {
        destination_id: target.bark_destination_id?.trim() || undefined,
        group: target.bark_group?.trim() || undefined,
        level: target.bark_level?.trim() || undefined,
        sound: target.bark_sound?.trim() || undefined,
        icon: target.bark_icon?.trim() || undefined,
        url: target.bark_url?.trim() || undefined,
      },
    }
  }

  return {
    ...base,
    discord: {
      webhook_url: target.discord_webhook_url?.trim() || undefined,
      username: target.discord_username?.trim() || undefined,
      avatar_url: target.discord_avatar_url?.trim() || undefined,
      thread_id: target.discord_thread_id?.trim() || undefined,
    },
  }
}

function isSupportedTargetType(type: NotifyTarget['type']): type is TargetFormValue['type'] {
  return TARGET_TYPES.includes(type as TargetFormValue['type'])
}
