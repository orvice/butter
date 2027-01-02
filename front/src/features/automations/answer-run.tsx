import { useEffect, useId, useState, type FormEvent } from 'react'
import { Link } from '@tanstack/react-router'
import type { AutomationRun } from '@/gen/agents/v1/automation_pb'
import { useAnswerRun } from '@/api/automations'
import { useSession } from '@/api/sessions'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { Signal } from '@/components/chat/motion'
import { RequestError } from '@/components/request-error'
import { openQuestions } from './open-questions'

// AnswerRun is the question that a paused run waits for, and the field to
// answer it. Every member of the workspace may: the session belongs to the
// automation and to nobody in it. The run then goes on, and the reply is there
// once it ended or asks the next question.
export function AnswerRun({ run }: { run: AutomationRun }) {
  const session = useSession(
    run.sessionAppName,
    run.sessionUserId,
    run.sessionId,
    0,
    { refetchInterval: 15_000, meta: { quiet: true } }
  )
  const send = useAnswerRun()
  const [answer, setAnswer] = useState('')
  const questionId = useId()
  const open = openQuestions(session.data?.session_detail.events)
  const question = open[0]

  // The answer is taken as soon as it arrives, but the run goes on within
  // the request.
  useEffect(() => {
    if (!send.isPending) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [send.isPending])

  const submit = (e?: FormEvent) => {
    e?.preventDefault()
    const text = answer.trim()
    if (!question || !text || send.isPending) return
    send.mutate(
      { run, questionId: question.id, answer: text },
      { onSuccess: () => setAnswer('') }
    )
  }

  let content
  if (send.isPending) {
    content = (
      <p role='status' className='text-sm text-muted-foreground'>
        The run goes on with your answer. Keep this page open until it is done.
      </p>
    )
  } else if (session.isLoading) {
    content = <Skeleton className='h-16' />
  } else if (session.isError) {
    content = (
      <div className='space-y-2.5'>
        <RequestError
          title='The question could not be read'
          error={session.error}
        />
        <Button
          size='sm'
          variant='secondary'
          onClick={() => void session.refetch()}
        >
          Try again
        </Button>
      </div>
    )
  } else if (!question) {
    content = (
      <p className='text-sm text-muted-foreground'>
        Its question was answered, but the run did not go on.{' '}
        <Link
          to='/sessions/detail'
          search={{
            app: run.sessionAppName,
            user: run.sessionUserId,
            sid: run.sessionId,
          }}
          className='font-medium text-foreground underline underline-offset-4'
        >
          See what happened
        </Link>
      </p>
    )
  } else {
    content = (
      <form onSubmit={submit} className='space-y-2.5'>
        <p
          id={questionId}
          className='text-sm font-medium wrap-anywhere whitespace-pre-wrap'
        >
          {question.question || 'The workflow needs your input.'}
        </p>
        {open.length > 1 && (
          <p className='text-xs text-muted-foreground'>
            {open.length - 1} more{' '}
            {open.length === 2 ? 'question' : 'questions'} after this one.
          </p>
        )}
        <div className='flex flex-col gap-2 sm:flex-row sm:items-end'>
          <Textarea
            value={answer}
            onChange={(e) => setAnswer(e.target.value)}
            onKeyDown={(e) => {
              // Enter also confirms what an input method composes. Safari
              // reports that one as no longer composing, with keyCode 229.
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                submit()
              }
            }}
            rows={1}
            aria-labelledby={questionId}
            placeholder='Type your answer…'
            className='max-h-48 min-h-9 resize-none bg-background'
          />
          <Button type='submit' disabled={answer.trim() === ''}>
            Answer
          </Button>
        </div>
      </form>
    )
  }

  return (
    <div className='flex gap-3 border-b border-border bg-signal/8 px-4 py-3.5'>
      <Signal
        state={send.isPending ? 'running' : 'waiting'}
        className='mt-[3px]'
      />
      <div className='min-w-0 flex-1 space-y-2.5'>
        {content}
        {send.isError && !send.isPending && (
          <RequestError title='The run did not go on' error={send.error} />
        )}
      </div>
    </div>
  )
}
