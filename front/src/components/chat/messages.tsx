import { useCallback, useState } from 'react'
import {
  ActionBarPrimitive,
  AuiIf,
  MessagePrimitive,
  ThreadPrimitive,
  useAuiState,
  type AssistantState,
  type Attachment,
  type MessageState,
} from '@assistant-ui/react'
import { Copy } from 'lucide-react'
import { cn } from '@/lib/utils'
import { AgentAvatar } from '@/components/butter/primitives'
import { ARRIVE } from './arrive'
import { useChatAgent } from './chat-agent'
import { MessageErrorBoundary } from './error-boundary'
import { attachmentImage } from './images'
import { UserMarkdownText } from './markdown'
import { Signal } from './motion'

// PartComponents is how a chat draws the parts of a message: its text, tool
// calls and data parts.
export type PartComponents = MessagePrimitive.Parts.Props['components']

// ThreadMessages draws a thread's messages: what the user sent, and each
// reply with replyParts. replyParts must keep its identity across renders,
// or every message is drawn again.
export function ThreadMessages({ replyParts }: { replyParts: PartComponents }) {
  const render = useCallback(
    ({ message }: { message: MessageState }) => {
      switch (message.role) {
        case 'user':
          return <UserMessage />
        case 'assistant':
          return <AssistantMessage parts={replyParts} />
        default:
          return null
      }
    },
    [replyParts]
  )
  return <ThreadPrimitive.Messages>{render}</ThreadPrimitive.Messages>
}

const USER_PARTS: PartComponents = { Text: UserMarkdownText }

// The images a message the user sent carries. While the composer still
// prepares the message, they are on its submission.
const sentImages = (s: AssistantState) =>
  s.message.role === 'user'
    ? (s.message.submission?.attachments ?? s.message.attachments)
    : []
const hasImages = (s: AssistantState) => sentImages(s).length > 0
const hasText = (s: AssistantState) => s.message.content.length > 0

// A message that joins the conversation while the page shows it arrives; the
// ones a thread opens with are simply there.
const justSent = (s: AssistantState) =>
  s.thread.isRunning && s.message.index >= s.thread.messages.length - 2

function useArrival() {
  const arriving = useAuiState(justSent)
  const [arrived] = useState(arriving)
  return arrived ? ARRIVE : undefined
}

// UserMessage is a message the user sent: the images they attached, then
// their text, drawn as Markdown that keeps the lines they typed. A message
// of images alone has no text bubble.
function UserMessage() {
  const arrival = useArrival()
  return (
    <MessagePrimitive.Root
      data-message-role='user'
      className={cn('flex flex-col items-end gap-2 py-3', arrival)}
    >
      <AuiIf condition={hasImages}>
        <div className='flex max-w-[92%] flex-wrap justify-end gap-1.5 sm:max-w-[min(80%,48rem)]'>
          <MessagePrimitive.Attachments>
            {({ attachment }) => <SentImage attachment={attachment} />}
          </MessagePrimitive.Attachments>
        </div>
      </AuiIf>
      <AuiIf condition={hasText}>
        <div className='max-w-[92%] rounded-2xl rounded-br-sm bg-secondary px-4 py-2.5 text-[0.9rem] leading-relaxed text-secondary-foreground sm:max-w-[min(80%,48rem)]'>
          <MessageErrorBoundary>
            <MessagePrimitive.Parts components={USER_PARTS} />
          </MessageErrorBoundary>
        </div>
      </AuiIf>
    </MessagePrimitive.Root>
  )
}

// SentImage is one image of a message the user sent.
function SentImage({ attachment }: { attachment: Attachment }) {
  const src = attachmentImage(attachment)
  if (!src) return null
  return (
    <img
      src={src}
      alt={attachment.name}
      title={attachment.name}
      className='h-28 w-auto max-w-56 rounded-xl object-cover outline outline-1 -outline-offset-1 outline-black/10 dark:outline-white/10'
    />
  )
}

// startsReply holds while a run has produced nothing of the reply yet.
const startsReply = (s: AssistantState) =>
  s.message.status?.type === 'running' && s.message.content.length === 0

// AssistantMessage is one reply: the agent's avatar and name in small, the
// reply's parts as the chat draws them, and a copy action.
function AssistantMessage({ parts }: { parts: PartComponents }) {
  const agent = useChatAgent()
  const arrival = useArrival()
  const starting = useAuiState(startsReply)
  const isLast = useAuiState((s) => s.message.isLast)
  return (
    <MessagePrimitive.Root
      data-message-role='assistant'
      className={cn('group/message min-w-0 pt-3', arrival)}
    >
      <div className='mb-1.5 flex items-center gap-2 text-xs text-muted-foreground'>
        <AgentAvatar
          name={agent.name}
          iconUrl={agent.iconUrl}
          size='sm'
          className='size-4 rounded text-[0.6rem]'
        />
        <span>{agent.name}</span>
      </div>
      <div className='text-[0.9rem] leading-6 text-foreground'>
        {starting && (
          <div className='flex h-6 items-center'>
            <Signal state='running' />
          </div>
        )}
        <MessageErrorBoundary>
          <MessagePrimitive.Parts components={parts} />
        </MessageErrorBoundary>
      </div>
      {/* The row keeps its room while it does not show: a reply that grew
          under the pointer would move the conversation. */}
      <div
        className={cn(
          '-ms-2 flex h-8 items-center gap-0.5 text-muted-foreground opacity-0 transition-opacity group-hover/message:opacity-100 focus-within:opacity-100',
          isLast && 'max-sm:opacity-100',
          starting && 'invisible'
        )}
      >
        <ActionBarPrimitive.Root>
          <ActionBarPrimitive.Copy asChild>
            <button
              type='button'
              title='Copy message'
              aria-label='Copy message'
              className='inline-flex size-8 items-center justify-center rounded-lg transition-colors hover:bg-muted hover:text-foreground'
            >
              <Copy className='size-3.5' />
            </button>
          </ActionBarPrimitive.Copy>
        </ActionBarPrimitive.Root>
      </div>
    </MessagePrimitive.Root>
  )
}
