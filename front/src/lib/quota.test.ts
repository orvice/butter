import {
  QuotaExceededSchema,
  QuotaResource,
  QuotaUsageSchema,
  type QuotaUsage,
} from '@/gen/agents/v1/quota_pb'
import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, expect, it } from 'vitest'
import { describeExceeded, limitOf, quotaExceeded, usageState } from './quota'

const {
  WORKSPACES_PER_USER,
  AGENTS,
  AUTOMATIONS,
  SKILLS,
  CONCURRENT_RUNS,
  RUNS_PER_DAY,
  STORAGE_BYTES,
} = QuotaResource

function refusal(detail?: MessageInitShape<typeof QuotaExceededSchema>) {
  return new ConnectError(
    'limit reached',
    Code.ResourceExhausted,
    undefined,
    detail && [{ desc: QuotaExceededSchema, value: detail }]
  )
}

describe('quotaExceeded', () => {
  it('reads the detail of a refusal', () => {
    expect(
      quotaExceeded(refusal({ resource: AGENTS, used: 50n, max: 50n }))
    ).toMatchObject({ resource: AGENTS, used: 50n, max: 50n })
  })

  it('leaves every other failure alone', () => {
    // A ButterBox that is full has the same code, but not the detail.
    expect(quotaExceeded(refusal())).toBeUndefined()
    expect(quotaExceeded(new Error('limit reached'))).toBeUndefined()
    expect(quotaExceeded(undefined)).toBeUndefined()
  })
})

describe('describeExceeded', () => {
  const describeRefusal = (
    detail: MessageInitShape<typeof QuotaExceededSchema>
  ) => describeExceeded(create(QuotaExceededSchema, detail))

  it('names what is full and the limit, for every resource', () => {
    for (const resource of [
      WORKSPACES_PER_USER,
      AGENTS,
      AUTOMATIONS,
      SKILLS,
      CONCURRENT_RUNS,
      RUNS_PER_DAY,
    ]) {
      const { title, text } = describeRefusal({ resource, used: 9n, max: 7n })
      expect(title).not.toBe('')
      expect(text).toMatch(/\b9 of 7\b/)
    }
    expect(
      describeRefusal({ resource: AGENTS, used: 9n, max: 7n }).text
    ).toMatch(/^This workspace has 9 of 7 agents\./)
  })

  it('says for storage how much was needed', () => {
    const { text } = describeRefusal({
      resource: STORAGE_BYTES,
      used: 1020n * 1024n ** 2n,
      max: 1024n ** 3n,
      requested: 6n * 1024n ** 2n,
    })
    expect(text).toMatch(/1020 MiB of 1 GiB.* 6 MiB/)
  })

  it('has words for a resource of a newer server', () => {
    const resource = 99 as QuotaResource
    expect(describeRefusal({ resource, used: 3n, max: 3n })).toEqual({
      title: 'Limit reached',
      text: '3 of 3 are in use.',
    })
  })
})

describe('usageState', () => {
  const usage = (used: number, max?: number): QuotaUsage =>
    create(QuotaUsageSchema, {
      used: BigInt(used),
      limit: {
        resource: AGENTS,
        limit:
          max === undefined
            ? { case: 'unlimited', value: true }
            : { case: 'max', value: BigInt(max) },
      },
    })

  it.each([
    [39, 50, 'ok'],
    [40, 50, 'close'],
    [49, 50, 'close'],
    [50, 50, 'reached'],
    [60, 50, 'reached'],
    [0, 0, 'reached'],
  ])('%i of %i is %s', (used, max, state) => {
    expect(usageState(usage(used, max))).toBe(state)
  })

  it('has no state to warn of without a limit', () => {
    expect(usageState(usage(1000))).toBe('ok')
    expect(limitOf(usage(1000).limit)).toBeNull()
  })

  it('does not take an unknown usage for none', () => {
    const unknown = { ...usage(0, 5), usedUnknown: true }
    expect(usageState(unknown)).toBe('unknown')
  })
})
