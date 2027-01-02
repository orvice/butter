// errorReporter shows each failure once. The AG-UI runtime reports a failed
// run through onError (an HTTP failure even twice) and then rejects the call
// that started the run with that same error; a call that fails before any run
// starts is never reported. Giving the reporter both onError and every send's
// rejection shows each failure exactly once.
export function errorReporter(
  show: (message: string) => void
): (err: unknown) => void {
  const shown = new WeakSet<object>()
  return (err) => {
    if (typeof err === 'object' && err !== null) {
      if (shown.has(err)) return
      shown.add(err)
    }
    show(errorMessage(err))
  }
}

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message
  if (typeof err === 'string' && err) return err
  return 'AG-UI request failed'
}

// STOPPED_CODE is the code of the RUN_ERROR that ends a stopped run
// (docs/api.md "Stopping a run").
export const STOPPED_CODE = 'stopped'

// QUOTA_CODE is the code of the RUN_ERROR of a run that a limit of the
// workspace kept from starting (docs/api.md "Quotas"). The message names the
// limit.
export const QUOTA_CODE = 'quota_exceeded'

// RunErrorEvent is what the page reads of a RUN_ERROR: its message, and its
// code, such as STOPPED_CODE when a person stopped the run.
export interface RunErrorEvent {
  message?: string
  code?: string
}

// runStopped reports whether err ended a run that a person stopped: from
// this page's Stop, or from anywhere else. The AG-UI runtime reports a
// RUN_ERROR as an Error that carries the event's code. A stopped run did not
// fail, so it is not reported as a failure.
export function runStopped(err: unknown): boolean {
  return codeOf(err) === STOPPED_CODE
}

// runRefused reports whether err is that of a run that a limit refused. Its
// notice under the conversation says so, with a link that helps.
export function runRefused(err: unknown): boolean {
  return codeOf(err) === QUOTA_CODE
}

function codeOf(err: unknown): unknown {
  return err instanceof Error ? (err as { code?: unknown }).code : undefined
}

// runErrorOf is the Error the AG-UI runtime reports for a RUN_ERROR: the
// event's message, carrying its code. The runtime reports only the runs it
// streams itself, so the page reports a run it follows from the run's log
// (RunFollower) with it.
export function runErrorOf(event: RunErrorEvent): Error {
  return Object.assign(
    new Error(event.message ?? 'Run failed'),
    event.code === undefined ? {} : { code: event.code }
  )
}

// The server refuses a run before its stream opens, with 403, when the
// thread cannot be used from here (docs/api.md, AG-UI Sessions): another
// user holds the threadId, it is the caller's own thread from another
// workspace, or the thread is bound to another agent.
const THREAD_REFUSALS = [
  'threadId is not available',
  'threadId belongs to another agent',
]

// threadRefusal returns the server's message when err is such a refusal,
// and null for any other failure. The AG-UI client rejects a non-2xx run
// with an Error carrying the HTTP status and the parsed JSON body.
export function threadRefusal(err: unknown): string | null {
  if (typeof err !== 'object' || err === null) return null
  const { status, payload } = err as { status?: unknown; payload?: unknown }
  if (status !== 403 || typeof payload !== 'object' || payload === null) {
    return null
  }
  const message = (payload as { error?: unknown }).error
  if (typeof message !== 'string') return null
  return THREAD_REFUSALS.some((prefix) => message.startsWith(prefix))
    ? message
    : null
}
