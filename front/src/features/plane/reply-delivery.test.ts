import { PlaneProcessingRecordSchema } from '@/gen/agents/v1/plane_pb'
import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import { canRetryReply, replyDeliveryKey } from './reply-delivery'

const record = (overrides = {}) =>
  create(PlaneProcessingRecordSchema, {
    installationId: 'inst',
    runId: 'run',
    activityId: 'second',
    botUserId: 'bot',
    ...overrides,
  })

describe('replyDeliveryKey', () => {
  it('names the reply of a prompt answered alone', () => {
    expect(replyDeliveryKey(record())).toBe('inst:run:second:reply')
    expect(replyDeliveryKey(record({ batchActivityIds: ['second'] }))).toBe(
      'inst:run:second:reply'
    )
  })

  it('names the one reply of a batch from any of its prompts', () => {
    const batchActivityIds = ['first', 'second', 'third']
    expect(replyDeliveryKey(record({ batchActivityIds }))).toBe(
      'inst:run:first:reply'
    )
  })
})

describe('canRetryReply', () => {
  it.each(['unknown', 'permanent_failure'])('offers %s', (status) => {
    expect(canRetryReply(record({ replyDeliveryStatus: status }))).toBe(true)
  })

  it.each([
    '',
    'pending',
    'retryable',
    'delivered',
    'unconfirmed',
    'not_recorded',
  ])('does not offer "%s"', (status) => {
    expect(canRetryReply(record({ replyDeliveryStatus: status }))).toBe(false)
  })
})
