import { clone, create } from '@bufbuild/protobuf'
import { durationFromMs, type Duration } from '@bufbuild/protobuf/wkt'
import {
  type Automation,
  AutomationConcurrencyPolicy,
  AutomationDeliverySchema,
  AutomationDeliveryType,
  AutomationInvokeAgentStepSchema,
  AutomationNotifyOn,
  AutomationPolicySchema,
  AutomationRetryPolicySchema,
  AutomationScheduleTriggerSchema,
  AutomationSchema,
  AutomationStepSchema,
  AutomationStepType,
  AutomationTriggerSchema,
  AutomationTriggerType,
} from '@/gen/agents/v1/automation_pb'

// The simple form edits one shape: a SCHEDULE trigger, no conditions, and a
// single INVOKE_AGENT step. Everything else (manual and multi-step
// automations) is shown and toggled but not edited here.

export type SimpleJobValues = {
  name: string
  schedule: string
  timezone: string
  agentId: string
  input: string
  enabled: boolean
  deliveryType: AutomationDeliveryType
  webhookUrl: string
  notifyGroupName: string
  telegramDestinationId: string
  timeoutSeconds: number
  retryAttempts: number
  retryBackoffSeconds: number
  concurrency: AutomationConcurrencyPolicy
  notifyOn: AutomationNotifyOn
  maxOutputBytes: number
}

/** Fields the simple form owns. An update names exactly these in its mask. */
export const SIMPLE_JOB_UPDATE_PATHS = [
  'enabled',
  'trigger',
  'steps',
  'policy',
  'delivery',
  'notify_on',
] as const

export function isSimpleJob(a: Automation): boolean {
  return (
    a.trigger?.type === AutomationTriggerType.SCHEDULE &&
    a.conditions.length === 0 &&
    a.steps.length === 1 &&
    a.steps[0].type === AutomationStepType.INVOKE_AGENT
  )
}

function durationSeconds(d?: Duration): number {
  if (!d) return 0
  return Number(d.seconds) + d.nanos / 1_000_000_000
}

function secondsToDuration(seconds: number): Duration | undefined {
  return seconds > 0 ? durationFromMs(seconds * 1000) : undefined
}

export function valuesFromAutomation(a?: Automation): SimpleJobValues {
  const step = a?.steps[0]
  const delivery = a?.delivery
  const policy = a?.policy
  return {
    name: a?.name ?? '',
    schedule: a?.trigger?.schedule?.schedule ?? '',
    timezone: a?.trigger?.schedule?.timezone || 'UTC',
    agentId: step?.invokeAgent?.agentId ?? '',
    input: step?.invokeAgent?.input ?? '',
    enabled: a?.enabled ?? true,
    deliveryType:
      delivery && delivery.type !== AutomationDeliveryType.UNSPECIFIED
        ? delivery.type
        : AutomationDeliveryType.LOG,
    webhookUrl: delivery?.webhookUrl ?? '',
    notifyGroupName: delivery?.notifyGroupName ?? '',
    telegramDestinationId: delivery?.telegramDestinationId ?? '',
    timeoutSeconds: durationSeconds(policy?.timeout),
    retryAttempts: policy?.retry?.maxAttempts ?? 0,
    retryBackoffSeconds: durationSeconds(policy?.retry?.backoff),
    concurrency:
      policy && policy.concurrency !== AutomationConcurrencyPolicy.UNSPECIFIED
        ? policy.concurrency
        : AutomationConcurrencyPolicy.SKIP,
    notifyOn:
      a && a.notifyOn !== AutomationNotifyOn.UNSPECIFIED
        ? a.notifyOn
        : AutomationNotifyOn.ALWAYS,
    maxOutputBytes: policy?.maxOutputBytes ?? 4096,
  }
}

/**
 * Builds the automation the form describes. With a base, everything the form
 * does not show (conditions, metadata, the step's name, model override and
 * policy, extra trigger or policy fields) is carried over from it.
 */
export function buildAutomation(values: SimpleJobValues, base?: Automation): Automation {
  const next = base ? clone(AutomationSchema, base) : create(AutomationSchema)
  next.name = values.name
  next.enabled = values.enabled

  const trigger = next.trigger ?? create(AutomationTriggerSchema)
  trigger.type = AutomationTriggerType.SCHEDULE
  const schedule = trigger.schedule ?? create(AutomationScheduleTriggerSchema)
  schedule.schedule = values.schedule
  schedule.timezone = values.timezone
  trigger.schedule = schedule
  next.trigger = trigger

  const step = next.steps[0] ?? create(AutomationStepSchema, { name: 'run' })
  step.type = AutomationStepType.INVOKE_AGENT
  const invoke = step.invokeAgent ?? create(AutomationInvokeAgentStepSchema)
  if (invoke.agentId !== values.agentId) invoke.agentName = ''
  invoke.agentId = values.agentId
  invoke.input = values.input
  step.invokeAgent = invoke
  next.steps = [step]

  const policy = next.policy ?? create(AutomationPolicySchema)
  policy.timeout = secondsToDuration(values.timeoutSeconds)
  if (values.retryAttempts > 0) {
    const retry = policy.retry ?? create(AutomationRetryPolicySchema)
    retry.maxAttempts = values.retryAttempts
    retry.backoff = secondsToDuration(values.retryBackoffSeconds)
    policy.retry = retry
  } else {
    policy.retry = undefined
  }
  policy.concurrency = values.concurrency
  policy.maxOutputBytes = values.maxOutputBytes
  next.policy = policy

  const delivery = create(AutomationDeliverySchema, { type: values.deliveryType })
  switch (values.deliveryType) {
    case AutomationDeliveryType.WEBHOOK:
      delivery.webhookUrl = values.webhookUrl
      break
    case AutomationDeliveryType.NOTIFY_GROUP:
      delivery.notifyGroupName = values.notifyGroupName
      break
    case AutomationDeliveryType.TELEGRAM_DESTINATION:
      delivery.telegramDestinationId = values.telegramDestinationId
      break
  }
  next.delivery = delivery
  next.notifyOn = values.notifyOn
  return next
}

/** Compact description of what an automation does, for lists and headers. */
export function describeTrigger(a: Automation): string {
  switch (a.trigger?.type) {
    case AutomationTriggerType.SCHEDULE:
      return a.trigger.schedule?.schedule || 'Schedule'
    case AutomationTriggerType.MANUAL:
      return 'Manual'
    case AutomationTriggerType.WEBHOOK:
      return 'Webhook'
    case AutomationTriggerType.CHANNEL_EVENT:
      return 'Channel event'
    case AutomationTriggerType.DAEMON_EVENT:
      return 'Daemon event'
    default:
      return 'Unknown trigger'
  }
}
