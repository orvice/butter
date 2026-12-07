import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useAgents } from '@/api/agents'
import { useNotifyGroups } from '@/api/notify-groups'
import { useTelegramDestinations } from '@/api/telegram'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/components/ui/form'
import { ScheduleBuilder } from '@/components/schedule-builder'
import { PageActions } from '@/components/butter/page-parts'
import {
  type Automation,
  AutomationConcurrencyPolicy,
  AutomationDeliveryType,
  AutomationNotifyOn,
} from '@/gen/agents/v1/automation_pb'
import { buildAutomation, valuesFromAutomation, type SimpleJobValues } from './simple-job'

const schema = z.object({
  name: z.string().min(1, 'Name is required'),
  schedule: z.string().min(1, 'Schedule is required'),
  // The immutable agent_id of the target agent.
  agentId: z.string().min(1, 'Agent is required'),
  input: z.string(),
  timezone: z.string(),
  enabled: z.boolean(),
  deliveryType: z.number(),
  webhookUrl: z.string(),
  notifyGroupName: z.string(),
  telegramDestinationId: z.string(),
  timeoutSeconds: z.number(),
  retryAttempts: z.number(),
  retryBackoffSeconds: z.number(),
  concurrency: z.number(),
  notifyOn: z.number(),
  maxOutputBytes: z.number(),
})

type AutomationFormProps = {
  mode: 'create' | 'edit'
  initialValue?: Automation
  loading?: boolean
  submitLabel: string
  onCancel: () => void
  onSubmit: (automation: Automation) => void
}

export function AutomationForm({
  mode,
  initialValue,
  loading,
  submitLabel,
  onCancel,
  onSubmit,
}: AutomationFormProps) {
  const { data: agentsData } = useAgents()
  const { data: notifyGroupsData } = useNotifyGroups()
  const agents = agentsData?.agents ?? []

  const form = useForm<SimpleJobValues>({
    resolver: zodResolver(schema),
    defaultValues: valuesFromAutomation(initialValue),
  })
  const deliveryType = useWatch({ control: form.control, name: 'deliveryType' })
  // Telegram delivery references a destination; the chat, forum topic,
  // and bot credential all live there (issue #264).
  const { data: telegramDestinations = [] } = useTelegramDestinations()
  const isEdit = mode === 'edit'

  function handleSubmit(values: SimpleJobValues) {
    // Editing starts from the stored definition so fields this form does not
    // show (conditions, metadata, step name, ...) are carried over untouched.
    onSubmit(buildAutomation(values, initialValue))
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(handleSubmit)} className='space-y-6'>
        <Card>
          <CardHeader>
            <CardTitle>Basic Info</CardTitle>
            <CardDescription>Pick the schedule, target agent, input, and timezone for automatic runs.</CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='name' render={({ field }) => (
              <FormItem><FormLabel>Name</FormLabel><FormControl><Input placeholder='daily-summary' {...field} disabled={isEdit} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name='schedule' render={({ field }) => (
              <FormItem>
                <FormLabel>Schedule</FormLabel>
                <FormControl>
                  <ScheduleBuilder value={field.value} onChange={field.onChange} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )} />
            <FormField control={form.control} name='agentId' render={({ field }) => (
              <FormItem>
                <FormLabel>Agent</FormLabel>
                <Select
                  onValueChange={(value) => {
                    if (value) field.onChange(value)
                  }}
                  value={field.value || undefined}
                >
                  <FormControl><SelectTrigger><SelectValue placeholder='Select agent' /></SelectTrigger></FormControl>
                  <SelectContent>
                    {agents.map((a) => (
                      <SelectItem key={a.agent_id} value={a.agent_id ?? ''}>{a.name}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            )} />
            <FormField control={form.control} name='input' render={({ field }) => (
              <FormItem><FormLabel>Input Message</FormLabel><FormControl><Textarea placeholder='Generate a daily summary' rows={3} {...field} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='timezone' render={({ field }) => (
              <FormItem><FormLabel>Timezone</FormLabel><FormControl><Input placeholder='UTC' {...field} /></FormControl></FormItem>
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
          <CardHeader>
            <CardTitle>Reliability</CardTitle>
            <CardDescription>Control timeouts, retries, overlap handling, and result notifications.</CardDescription>
          </CardHeader>
          <CardContent className='grid gap-4 md:grid-cols-2'>
            <FormField control={form.control} name='timeoutSeconds' render={({ field }) => (
              <FormItem><FormLabel>Timeout Seconds</FormLabel><FormControl><Input type='number' min={0} value={field.value ?? 0} onChange={(event) => field.onChange(event.currentTarget.valueAsNumber || 0)} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='retryAttempts' render={({ field }) => (
              <FormItem><FormLabel>Retry Attempts</FormLabel><FormControl><Input type='number' min={0} value={field.value ?? 0} onChange={(event) => field.onChange(event.currentTarget.valueAsNumber || 0)} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='retryBackoffSeconds' render={({ field }) => (
              <FormItem><FormLabel>Retry Backoff Seconds</FormLabel><FormControl><Input type='number' min={0} value={field.value ?? 0} onChange={(event) => field.onChange(event.currentTarget.valueAsNumber || 0)} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='maxOutputBytes' render={({ field }) => (
              <FormItem><FormLabel>Max Output Bytes</FormLabel><FormControl><Input type='number' min={0} value={field.value ?? 0} onChange={(event) => field.onChange(event.currentTarget.valueAsNumber || 0)} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='concurrency' render={({ field }) => (
              <FormItem>
                <FormLabel>Concurrency</FormLabel>
                <Select onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value={String(AutomationConcurrencyPolicy.SKIP)}>Skip</SelectItem>
                    <SelectItem value={String(AutomationConcurrencyPolicy.QUEUE)}>Queue</SelectItem>
                    <SelectItem value={String(AutomationConcurrencyPolicy.REPLACE)}>Replace</SelectItem>
                    <SelectItem value={String(AutomationConcurrencyPolicy.ALLOW)}>Allow</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )} />
            <FormField control={form.control} name='notifyOn' render={({ field }) => (
              <FormItem>
                <FormLabel>Notify On</FormLabel>
                <Select onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value={String(AutomationNotifyOn.ALWAYS)}>Always</SelectItem>
                    <SelectItem value={String(AutomationNotifyOn.FAILURE)}>Failure</SelectItem>
                    <SelectItem value={String(AutomationNotifyOn.SUCCESS)}>Success</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )} />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Delivery</CardTitle>
            <CardDescription>Choose whether results stay in logs or are sent to a webhook, Telegram destination, or notify group.</CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='deliveryType' render={({ field }) => (
              <FormItem>
                <FormLabel>Type</FormLabel>
                <Select onValueChange={(v) => field.onChange(Number(v))} value={String(field.value)}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value={String(AutomationDeliveryType.LOG)}>Log</SelectItem>
                    <SelectItem value={String(AutomationDeliveryType.WEBHOOK)}>Webhook</SelectItem>
                    <SelectItem value={String(AutomationDeliveryType.TELEGRAM_DESTINATION)}>Telegram Destination</SelectItem>
                    <SelectItem value={String(AutomationDeliveryType.NOTIFY_GROUP)}>Notify Group</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )} />
            {deliveryType === AutomationDeliveryType.WEBHOOK && (
              <FormField control={form.control} name='webhookUrl' render={({ field }) => (
                <FormItem><FormLabel>Webhook URL</FormLabel><FormControl><Input placeholder='https://...' {...field} /></FormControl></FormItem>
              )} />
            )}
            {deliveryType === AutomationDeliveryType.TELEGRAM_DESTINATION && (
              <FormField control={form.control} name='telegramDestinationId' render={({ field }) => (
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
                          {destination.messageThreadId ? ` \u00b7 topic ${destination.messageThreadId}` : ''}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormItem>
              )} />
            )}
            {deliveryType === AutomationDeliveryType.NOTIFY_GROUP && (
              <FormField control={form.control} name='notifyGroupName' render={({ field }) => (
                <FormItem>
                  <FormLabel>Notify Group</FormLabel>
                  <Select onValueChange={field.onChange} value={field.value}>
                    <FormControl><SelectTrigger><SelectValue placeholder='Select notify group' /></SelectTrigger></FormControl>
                    <SelectContent>
                      {(notifyGroupsData?.notify_groups ?? []).map((group) => (
                        <SelectItem key={group.name} value={group.name}>{group.name}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormItem>
              )} />
            )}
          </CardContent>
        </Card>

        <PageActions>
          <Button type='button' variant='outline' onClick={onCancel}>Cancel</Button>
          <Button type='submit' disabled={loading}>{loading ? 'Saving...' : submitLabel}</Button>
        </PageActions>
      </form>
    </Form>
  )
}
