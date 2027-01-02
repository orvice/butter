import {
  TelegramCredentialState,
  type TelegramDestination,
} from '@/gen/agents/v1/telegram_pb'
import { StatusBadge } from '@/components/butter/primitives'
import { CREDENTIAL_STATE_LABELS } from './labels'

/**
 * Renders the exact Telegram address. An absent thread ID is shown as
 * "no topic" rather than omitted, because it is a distinct address from any
 * Forum Topic in the same chat, not a wildcard over the group.
 */
export function AddressLabel({ destination }: { destination: TelegramDestination }) {
  return (
    <span className='font-mono text-xs'>
      chat {destination.chatId}
      {destination.messageThreadId ? (
        <> · topic {destination.messageThreadId}</>
      ) : (
        <span className='text-muted-foreground'> · no topic</span>
      )}
    </span>
  )
}

export function CredentialStateBadge({ state }: { state: TelegramCredentialState }) {
  const status =
    state === TelegramCredentialState.VALID
      ? 'success'
      : state === TelegramCredentialState.INVALID
        ? 'failed'
        : 'never'
  return (
    <StatusBadge
      status={status}
      label={CREDENTIAL_STATE_LABELS[state] ?? 'Unknown'}
    />
  )
}
