import { useEffect } from 'react'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import type { BarkDestination } from '@/gen/agents/v1/bark_pb'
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
import { Switch } from '@/components/ui/switch'
import { PageActions } from '@/components/butter/page-parts'

const BARK_LEVELS = ['active', 'timeSensitive', 'passive', 'critical'] as const
const LEVEL_DEFAULT = '__default__'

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

const schema = z
  .object({
    key: z.string().trim().min(1, 'Key is required'),
    name: z.string().optional(),
    serverUrl: z.string().optional(),
    outboundEnabled: z.boolean(),
    // Create only: the write-only secret. Edit rotates it on its own card.
    deviceKey: z.string().optional(),
    group: z.string().optional(),
    level: z.string().optional(),
    sound: z.string().optional(),
    icon: z.string().optional(),
    url: z.string().optional(),
  })
  .superRefine((v, ctx) => {
    const server = v.serverUrl?.trim()
    if (server && !isHttpUrl(server)) {
      ctx.addIssue({
        code: 'custom',
        path: ['serverUrl'],
        message: 'Must be an http(s) URL',
      })
    }
    const level = v.level?.trim()
    if (level && !(BARK_LEVELS as readonly string[]).includes(level)) {
      ctx.addIssue({
        code: 'custom',
        path: ['level'],
        message: 'Invalid level',
      })
    }
    const icon = v.icon?.trim()
    if (icon && !isHttpUrl(icon)) {
      ctx.addIssue({
        code: 'custom',
        path: ['icon'],
        message: 'Must be an http(s) URL',
      })
    }
    const url = v.url?.trim()
    if (url && !hasUrlScheme(url)) {
      ctx.addIssue({
        code: 'custom',
        path: ['url'],
        message: 'Must be a URL with a scheme',
      })
    }
  })

export type BarkDestinationFormValues = z.infer<typeof schema>

type Props = {
  mode: 'create' | 'edit'
  initialValue?: BarkDestination
  loading?: boolean
  submitLabel: string
  onCancel: () => void
  onSubmit: (values: BarkDestinationFormValues) => void
}

export function BarkDestinationForm({
  mode,
  initialValue,
  loading,
  submitLabel,
  onCancel,
  onSubmit,
}: Props) {
  const form = useForm<BarkDestinationFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      key: '',
      name: '',
      serverUrl: '',
      outboundEnabled: true,
      deviceKey: '',
      group: '',
      level: '',
      sound: '',
      icon: '',
      url: '',
    },
  })

  useEffect(() => {
    if (!initialValue) return
    form.reset({
      key: initialValue.key,
      name: initialValue.name,
      serverUrl: initialValue.serverUrl,
      outboundEnabled: initialValue.outboundEnabled,
      deviceKey: '',
      group: initialValue.group,
      level: initialValue.level,
      sound: initialValue.sound,
      icon: initialValue.icon,
      url: initialValue.url,
    })
  }, [form, initialValue])

  function submit(values: BarkDestinationFormValues) {
    if (mode === 'create' && !values.deviceKey?.trim()) {
      form.setError('deviceKey', { message: 'Device key is required' })
      return
    }
    onSubmit(values)
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(submit)} className='space-y-6'>
        <Card>
          <CardHeader>
            <CardTitle>Bark Destination</CardTitle>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='grid gap-4 md:grid-cols-2'>
              <FormField
                control={form.control}
                name='key'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Key</FormLabel>
                    <FormControl>
                      <Input
                        placeholder='my-phone'
                        disabled={mode === 'edit'}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      Unique within the workspace; cannot change later.
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='name'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Name</FormLabel>
                    <FormControl>
                      <Input placeholder='My phone' {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>
            {mode === 'create' && (
              <FormField
                control={form.control}
                name='deviceKey'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Device key</FormLabel>
                    <FormControl>
                      <Input
                        type='password'
                        autoComplete='new-password'
                        placeholder='Bark device key'
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      Write-only: encrypted at rest and never displayed again.
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}
            <FormField
              control={form.control}
              name='serverUrl'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Server URL</FormLabel>
                  <FormControl>
                    <Input placeholder='https://api.day.app' {...field} />
                  </FormControl>
                  <FormDescription>
                    Leave empty for the official server; self-hosted URLs may
                    include a path prefix.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='outboundEnabled'
              render={({ field }) => (
                <FormItem className='flex flex-row items-center justify-between rounded-md border p-3'>
                  <div className='space-y-0.5'>
                    <FormLabel>Outbound enabled</FormLabel>
                    <FormDescription>
                      Disabled Destinations cannot be bound to Notify Groups and
                      do not deliver.
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Push defaults</CardTitle>
          </CardHeader>
          <CardContent className='grid gap-4 md:grid-cols-2'>
            <FormField
              control={form.control}
              name='group'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Group</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='Optional notification group'
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='level'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Level</FormLabel>
                  <Select
                    onValueChange={(v) =>
                      field.onChange(v === LEVEL_DEFAULT ? '' : v)
                    }
                    value={field.value || LEVEL_DEFAULT}
                  >
                    <FormControl>
                      <SelectTrigger aria-label='Bark level'>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value={LEVEL_DEFAULT}>Default</SelectItem>
                      {BARK_LEVELS.map((level) => (
                        <SelectItem key={level} value={level}>
                          {level}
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
              name='sound'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Sound</FormLabel>
                  <FormControl>
                    <Input placeholder='Optional, e.g. minuet' {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='icon'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Icon URL</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='Optional icon URL (iOS 15+)'
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='url'
              render={({ field }) => (
                <FormItem className='md:col-span-2'>
                  <FormLabel>Click URL</FormLabel>
                  <FormControl>
                    <Input placeholder='Optional URL or deep link' {...field} />
                  </FormControl>
                  <FormDescription>
                    Notify Group targets can override any of these defaults.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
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
