import { useState, type KeyboardEvent, type ReactNode } from 'react'
import type { Agent } from '@/types/api'
import { CornerDownLeft } from 'lucide-react'
import { cn } from '@/lib/utils'
import { useImageAttachments } from '@/hooks/use-image-attachments'
import { ARRIVE } from '@/components/chat/arrive'
import { AgentHero, ChatDisclaimer } from '@/components/chat/thread-states'
import { agentIconUrl } from '@/features/agents/icon-utils'
import { ComposerAction } from './composer-action'
import {
  AttachButton,
  ImageThumb,
  RemoveImageButton,
} from './composer-attachments'
import { COMPOSER_CARD, COMPOSER_INPUT, ComposerFooter } from './composer-card'
import { dialBackdrop, dialScope } from './dial-slot'
import { ChatModelSelector, supportsChatModelOverride } from './model-selector'

// DraftMessage is the first message of a thread, written in the draft: its
// text and the images attached to it.
export interface DraftMessage {
  text: string
  images: File[]
  modelOverride?: string
}

// DraftView is a new chat before its first message: the agent it will run
// with, the selector to change that agent, and the composer. Nothing exists
// on the server yet; the first message starts the thread. Images attach as
// in a thread's composer: picked, pasted, or dropped on the draft, held to
// the same limits. about is what the message is about, if anything: it takes
// words to say what the agent should do with that, and it has to be ready.
export function DraftView({
  agent,
  agentSelector,
  about,
  aboutReady = false,
  onSend,
}: {
  agent: Agent | null
  agentSelector: ReactNode
  about?: ReactNode
  aboutReady?: boolean
  onSend: (message: DraftMessage) => void
}) {
  const [draft, setDraft] = useState('')
  const [modelOverride, setModelOverride] = useState('')
  const {
    attachments: images,
    previewUrls,
    isDragOver,
    removeAttachment,
    handleDragOver,
    handleDragEnter,
    handleDragLeave,
    handleDrop,
    handlePaste,
    fileInputRef,
    openFilePicker,
    handleFileInputChange,
    fileAccept,
  } = useImageAttachments('draft')
  const hasText = draft.trim().length > 0
  const canSend =
    !!agent && (about ? aboutReady && hasText : hasText || images.length > 0)

  function send() {
    if (!canSend) return
    onSend({
      text: draft.trim(),
      images,
      modelOverride: supportsChatModelOverride(agent) ? modelOverride : '',
    })
  }

  function handleKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (
      e.key === 'Enter' &&
      !e.shiftKey &&
      !e.nativeEvent.isComposing &&
      e.keyCode !== 229
    ) {
      e.preventDefault()
      send()
    }
  }

  return (
    <div
      className={cn(
        'relative flex min-h-0 flex-1 flex-col',
        isDragOver && 'ring-2 ring-ring/50 ring-inset'
      )}
      onDragOver={handleDragOver}
      onDragEnter={handleDragEnter}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
    >
      <div
        className={cn(
          dialScope,
          'flex flex-1 items-center justify-center overflow-y-auto px-4 py-8 sm:px-6'
        )}
      >
        <div className='w-full max-w-2xl'>
          {/* A dial opens in the place of what stands above the composer, so
              this keeps room for one. */}
          <div
            className={cn(
              dialBackdrop,
              'mb-6 flex min-h-44 flex-col justify-end gap-6'
            )}
          >
            {agent ? (
              <AgentHero
                key={agent.agent_id}
                name={agent.name}
                iconUrl={agentIconUrl(agent) || undefined}
                className={cn(ARRIVE, 'min-h-0')}
              />
            ) : (
              <div className='flex flex-col items-center text-center'>
                <h1 className='font-manrope text-2xl font-semibold text-balance'>
                  Start a new chat
                </h1>
                <p className='mt-1.5 text-sm text-muted-foreground'>
                  Choose an agent and send a message to begin.
                </p>
              </div>
            )}
            {about}
          </div>

          <div data-composer className={COMPOSER_CARD}>
            {images.length > 0 && (
              <div className='flex flex-wrap gap-2 px-4 pt-4'>
                {images.map((file, index) => (
                  <span
                    key={previewUrls[index]}
                    className='relative inline-flex'
                  >
                    <ImageThumb src={previewUrls[index]} name={file.name} />
                    <RemoveImageButton
                      name={file.name}
                      onClick={() => removeAttachment(index)}
                    />
                  </span>
                ))}
              </div>
            )}
            <input
              ref={fileInputRef}
              type='file'
              accept={fileAccept}
              multiple
              hidden
              onChange={handleFileInputChange}
            />
            <textarea
              rows={1}
              value={draft}
              disabled={!agent}
              onChange={(e) => {
                setDraft(e.target.value)
                e.target.style.height = 'auto'
                e.target.style.height = `${e.target.scrollHeight}px`
              }}
              onKeyDown={handleKeyDown}
              onPaste={handlePaste}
              aria-label='Message'
              placeholder={
                agent
                  ? about
                    ? `What should ${agent.name} do with it?`
                    : `Message ${agent.name}…`
                  : 'Choose an agent below to start chatting…'
              }
              className={cn(dialBackdrop, COMPOSER_INPUT)}
            />
            <ComposerFooter
              signal='idle'
              tools={
                <AttachButton disabled={!agent} onClick={openFilePicker} />
              }
              action={
                <ComposerAction
                  primary
                  onClick={send}
                  disabled={!canSend}
                  aria-label='Send message'
                >
                  <CornerDownLeft className='size-4' />
                </ComposerAction>
              }
            >
              {agentSelector}
              {supportsChatModelOverride(agent) && (
                <ChatModelSelector
                  value={modelOverride}
                  onChange={setModelOverride}
                />
              )}
            </ComposerFooter>
          </div>
          <ChatDisclaimer />
        </div>
      </div>
    </div>
  )
}
