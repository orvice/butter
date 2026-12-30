import type { PlaneProcessingRecord } from '@/gen/agents/v1/plane_pb'

/**
 * Whether only a person can have the reply sent again. Butter retries the
 * others by itself, or has no reply to send.
 */
export function canRetryReply(record: PlaneProcessingRecord): boolean {
  return (
    record.replyDeliveryStatus === 'unknown' ||
    record.replyDeliveryStatus === 'permanent_failure'
  )
}

/**
 * The key of the delivery with the reply to a prompt. Prompts answered
 * together have one reply, which is stored under the first of them.
 */
export function replyDeliveryKey(record: PlaneProcessingRecord): string {
  const activityId = record.batchActivityIds[0] ?? record.activityId
  return `${record.installationId}:${record.runId}:${activityId}:reply`
}
