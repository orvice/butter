import { create } from '@bufbuild/protobuf'
import { durationFromMs } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import {
  AutomationConcurrencyPolicy,
  AutomationDeliveryType,
  AutomationNotifyOn,
  AutomationSchema,
  AutomationStepType,
  AutomationTriggerType,
} from '@/gen/agents/v1/automation_pb'
import {
  SIMPLE_JOB_UPDATE_PATHS,
  buildAutomation,
  describeTrigger,
  isSimpleJob,
  valuesFromAutomation,
} from './simple-job'

function scheduled() {
  return create(AutomationSchema, {
    name: 'daily',
    enabled: true,
    version: 'v1',
    trigger: {
      type: AutomationTriggerType.SCHEDULE,
      schedule: { schedule: '0 9 * * *', timezone: 'Asia/Shanghai' },
    },
    conditions: [],
    steps: [
      {
        name: 'summarize',
        type: AutomationStepType.INVOKE_AGENT,
        invokeAgent: { agentId: 'agent-1', agentName: 'Helper', input: 'go', modelOverride: 'fast' },
        policy: { maxOutputBytes: 99 },
      },
    ],
    policy: { timeout: durationFromMs(30_000), concurrency: AutomationConcurrencyPolicy.QUEUE, maxOutputBytes: 2048 },
    delivery: { type: AutomationDeliveryType.NOTIFY_GROUP, notifyGroupName: 'ops' },
    notifyOn: AutomationNotifyOn.FAILURE,
    metadata: { owner: 'ops' },
  })
}

describe('isSimpleJob', () => {
  it('accepts a scheduled single-agent automation', () => {
    expect(isSimpleJob(scheduled())).toBe(true)
  })

  it('rejects manual, multi-step and conditional automations', () => {
    const manual = scheduled()
    manual.trigger!.type = AutomationTriggerType.MANUAL
    expect(isSimpleJob(manual)).toBe(false)

    const multi = scheduled()
    multi.steps.push(create(AutomationSchema).steps[0] ?? multi.steps[0])
    expect(isSimpleJob(multi)).toBe(false)

    const conditional = scheduled()
    conditional.conditions = [{ selector: 'payload.kind' } as never]
    expect(isSimpleJob(conditional)).toBe(false)
  })
})

describe('valuesFromAutomation', () => {
  it('reads the form values back from the definition', () => {
    const values = valuesFromAutomation(scheduled())
    expect(values).toMatchObject({
      name: 'daily',
      schedule: '0 9 * * *',
      timezone: 'Asia/Shanghai',
      agentId: 'agent-1',
      input: 'go',
      enabled: true,
      deliveryType: AutomationDeliveryType.NOTIFY_GROUP,
      notifyGroupName: 'ops',
      timeoutSeconds: 30,
      concurrency: AutomationConcurrencyPolicy.QUEUE,
      notifyOn: AutomationNotifyOn.FAILURE,
      maxOutputBytes: 2048,
    })
  })

  it('defaults a new job to log delivery, skip concurrency and notify always', () => {
    const values = valuesFromAutomation(undefined)
    expect(values.deliveryType).toBe(AutomationDeliveryType.LOG)
    expect(values.concurrency).toBe(AutomationConcurrencyPolicy.SKIP)
    expect(values.notifyOn).toBe(AutomationNotifyOn.ALWAYS)
    expect(values.enabled).toBe(true)
  })
})

describe('buildAutomation', () => {
  it('round-trips an untouched form without changing the definition', () => {
    const base = scheduled()
    const next = buildAutomation(valuesFromAutomation(base), base)
    expect(next.trigger?.schedule?.schedule).toBe('0 9 * * *')
    expect(next.steps[0].invokeAgent?.agentId).toBe('agent-1')
    expect(next.delivery?.notifyGroupName).toBe('ops')
    expect(next.notifyOn).toBe(AutomationNotifyOn.FAILURE)
  })

  it('keeps what the simple form does not show', () => {
    const base = scheduled()
    const values = { ...valuesFromAutomation(base), schedule: '0 12 * * *', input: 'new prompt' }
    const next = buildAutomation(values, base)
    expect(next.trigger?.schedule?.schedule).toBe('0 12 * * *')
    expect(next.steps[0].invokeAgent?.input).toBe('new prompt')
    // Not on the form: step name, model override, step policy, metadata.
    expect(next.steps[0].name).toBe('summarize')
    expect(next.steps[0].invokeAgent?.modelOverride).toBe('fast')
    expect(next.steps[0].policy?.maxOutputBytes).toBe(99)
    expect(next.metadata).toEqual({ owner: 'ops' })
    // The input base is not mutated.
    expect(base.trigger?.schedule?.schedule).toBe('0 9 * * *')
  })

  it('creates a scheduled single-agent automation from an empty base', () => {
    const next = buildAutomation({
      ...valuesFromAutomation(undefined),
      name: 'new-job',
      schedule: '@daily',
      agentId: 'agent-2',
      input: 'hello',
      deliveryType: AutomationDeliveryType.TELEGRAM_DESTINATION,
      telegramDestinationId: 'dest-1',
      retryAttempts: 2,
      retryBackoffSeconds: 5,
    })
    expect(isSimpleJob(next)).toBe(true)
    expect(next.delivery?.telegramDestinationId).toBe('dest-1')
    expect(next.policy?.retry?.maxAttempts).toBe(2)
    expect(next.steps[0].invokeAgent?.agentId).toBe('agent-2')
  })

  it('clears the retry policy and unused delivery fields', () => {
    const base = scheduled()
    base.policy!.retry = { $typeName: 'agents.v1.AutomationRetryPolicy', maxAttempts: 3 } as never
    const next = buildAutomation(
      { ...valuesFromAutomation(base), retryAttempts: 0, deliveryType: AutomationDeliveryType.LOG },
      base,
    )
    expect(next.policy?.retry).toBeUndefined()
    expect(next.delivery?.notifyGroupName).toBe('')
  })

  it('a toggle mask never names the fields the list hides', () => {
    expect(SIMPLE_JOB_UPDATE_PATHS).not.toContain('conditions')
    expect(SIMPLE_JOB_UPDATE_PATHS).not.toContain('metadata')
  })
})

describe('describeTrigger', () => {
  it('shows the cron expression or the trigger kind', () => {
    expect(describeTrigger(scheduled())).toBe('0 9 * * *')
    const manual = create(AutomationSchema, { trigger: { type: AutomationTriggerType.MANUAL } })
    expect(describeTrigger(manual)).toBe('Manual')
  })
})
