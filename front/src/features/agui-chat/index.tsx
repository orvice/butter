import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
  type RefObject,
  type SyntheticEvent,
} from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import type { Agent } from '@/types/api'
import {
  AssistantRuntimeProvider,
  AuiIf,
  ThreadPrimitive,
  ComposerPrimitive,
  useAui,
  useAuiEvent,
  useAuiState,
  type AssistantRuntime,
  type ChatModelRunResult,
  type CreateAppendMessage,
  type ThreadHistoryAdapter,
} from '@assistant-ui/react'
import {
  useAgUiRuntime,
  useAgUiInterrupts,
  useAgUiSetState,
  useAgUiSteerAway,
  useAgUiState,
} from '@assistant-ui/react-ag-ui'
import {
  ArrowDown,
  ChevronDown,
  CornerDownLeft,
  History,
  Reply,
  Square,
} from 'lucide-react'
import { toast } from 'sonner'
import { useAgents } from '@/api/agents'
import { AGUI_FALLBACK_EVENT, stopAGUIRun } from '@/api/agui'
import { BASE_URL, authHeaders } from '@/api/client'
import { useSessionInfo, useUpdateSessionTitle } from '@/api/sessions'
import { useAuthStore } from '@/stores/auth-store'
import { cn } from '@/lib/utils'
import { useWorkspace } from '@/context/workspace-provider'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { ChatAgentContext, type ChatAgent } from '@/components/chat/chat-agent'
import { ThreadErrorBoundary } from '@/components/chat/error-boundary'
import { MarkdownText } from '@/components/chat/markdown'
import { ThreadMessages, type PartComponents } from '@/components/chat/messages'
import { MorphText, Signal } from '@/components/chat/motion'
import {
  AgentHero,
  ChatDisclaimer,
  ThreadSkeleton,
} from '@/components/chat/thread-states'
import { ToolCallView } from '@/components/chat/tool-views'
import { chatAuiConfig } from '@/components/chat/toolkit'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { agentIconUrl } from '@/features/agents/icon-utils'
import { AboutWorkItem } from '@/features/work-station/about-work-item'
import { useWorkItem } from '@/features/work-station/use-work-item'
import { ButterAGUIAgent } from './a2ui/agent'
import { readableReply, submissionPayload } from './a2ui/form'
import { EVENT_NAME, envelopeOp, isA2UIEventValue } from './a2ui/protocol'
import { A2UIStore, useA2UIStore } from './a2ui/store'
import { A2UISurfaceView } from './a2ui/surface-view'
import { AgentSelector } from './agent-selector'
import {
  draftAgent,
  isSelectableAgent,
  readLastAgent,
  rememberLastAgent,
} from './agents'
import {
  ImageAttachmentAdapter,
  attachmentRefusal,
  imageAttachment,
  sendAll,
} from './attachments'
import { ComposerAction } from './composer-action'
import { AttachImagesButton, ComposerImages } from './composer-attachments'
import { COMPOSER_CARD, COMPOSER_INPUT, ComposerFooter } from './composer-card'
import { dialBackdrop, dialScope } from './dial-slot'
import { DraftView, type DraftMessage } from './draft-view'
import {
  errorReporter,
  runErrorOf,
  runRefused,
  runStopped,
  threadRefusal,
} from './errors'
import {
  loadThread,
  restoreThread,
  runningOf,
  threadReads,
  type ThreadHistory,
} from './history'
import { runningInput, type LastRun, type TurnInput } from './last-run'
import { LastRunNotice } from './last-run-notice'
import { ChatModelSelector, supportsChatModelOverride } from './model-selector'
import {
  ThreadLoadFailed,
  ThreadLoading,
  ThreadNotFound,
} from './open-thread-states'
import { RunFollower } from './run-follower'
import { stopper, type LocalRun } from './stop'
import { useThreadDelete, type SessionAddress } from './thread-delete'
import { ThreadHeader } from './thread-header'
import {
  AGUI_APP_NAME,
  TITLE_REFRESH_DELAYS_MS,
  newThreadId,
  resolveThreadView,
  sessionIdOf,
  threadIdOf,
} from './threads'
import { useLastRun } from './use-last-run'
import { useRefusedRun } from './use-refused-run'
import { useThreadSessions } from './use-threads'

function makeHttpAgent(agentId: string, threadId: string): ButterAGUIAgent {
  return new ButterAGUIAgent({
    url: `${BASE_URL}/api/agui/${encodeURIComponent(agentId)}`,
    threadId,
    fetch: (url, init) => {
      const headers = {
        ...authHeaders(),
        ...(init.headers as Record<string, string> | undefined),
      }
      return globalThis.fetch(url, { ...init, headers })
    },
  })
}

// StartedThread is a thread this page started from the new-chat draft. It
// opens before its session exists, and its first message is sent once its
// runtime is up.
interface StartedThread {
  workspaceId: string
  userId: string
  agentId: string
  firstMessage?: DraftMessage
}

// AGUIChatPage is Chat, the dashboard's chat, at /chat: it runs on the AG-UI
// endpoint. The URL is its source of truth: ?thread=<id> opens that thread
// with the agent its binding names; without it the page is a new-chat draft,
// whose agent ?agent=<agent_id> preselects, and whose first message is about
// the Work Station item ?work_item=<id> names. The first message of a draft
// starts a thread and puts it in the URL.
export function AGUIChatPage() {
  const search = useSearch({ from: '/_authenticated/chat' })
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { selectedWorkspaceId, workspaces } = useWorkspace()
  const userId = useAuthStore((state) => state.auth.user?.id ?? '')
  const agentsQuery = useAgents({ page_size: 200 })
  const agents = useMemo(
    () => (agentsQuery.data?.agents ?? []).filter(isSelectableAgent),
    [agentsQuery.data]
  )
  const threadId = search.thread || null

  // The caller's threads, as the sidebar lists them.
  const sessionsQuery = useThreadSessions()

  // A new chat starts with the agent the URL names, else the one picked
  // last in this workspace. A pick is remembered and goes into the URL.
  const draft = draftAgent(
    agents,
    search.agent,
    readLastAgent(selectedWorkspaceId)
  )
  const pickAgent = (agent: Agent) => {
    const id = agent.agent_id
    if (!id || !selectedWorkspaceId) return
    rememberLastAgent(selectedWorkspaceId, id)
    void navigate({
      to: '/chat',
      search: { agent: id, work_item: search.work_item },
      replace: true,
    })
  }
  const workItem = useWorkItem(threadId ? undefined : search.work_item)

  // The thread the URL names: read by its address, which is authoritative,
  // with the thread list's copy standing in until then. Threads started here
  // open before their session exists.
  const [started, setStarted] = useState<Record<string, StartedThread>>({})
  const startedHere = threadId ? started[threadId] : undefined
  const startedThread =
    startedHere?.workspaceId === selectedWorkspaceId &&
    startedHere.userId === userId
      ? startedHere
      : undefined
  const sessionQuery = useSessionInfo(
    AGUI_APP_NAME,
    userId,
    threadId ? sessionIdOf(threadId) : '',
    { enabled: !!selectedWorkspaceId }
  )
  const view =
    threadId && selectedWorkspaceId
      ? resolveThreadView({
          threadId,
          workspaceId: selectedWorkspaceId,
          requestedAgentId: search.agent,
          startedAgentId: startedThread?.agentId,
          session: sessionQuery.data,
          // A read being retried shows as loading again.
          sessionError: sessionQuery.isFetching ? null : sessionQuery.error,
          listed: sessionsQuery.data?.sessions?.find(
            (s) => threadIdOf(s) === threadId
          ),
          agentIds: agentsQuery.data
            ? agents.map((a) => a.agent_id ?? '')
            : undefined,
          agentsError: agentsQuery.isFetching ? null : agentsQuery.error,
        })
      : null
  const open = view?.kind === 'open' ? view : null
  const openAgentId = open?.agentId ?? null
  const openAgent = agents.find((a) => a.agent_id === openAgentId) ?? null
  const openSession = open?.session ?? null
  // Threads are deleted from the header and from the sidebar alike; the
  // open thread's run is held there, so the page stops following it first.
  const { requestDelete, openRun } = useThreadDelete()

  // A thread the server refused to run, and one whose conversation could
  // not be read, show that instead of the conversation. A retry reads the
  // conversation again with a new runtime.
  const [refused, setRefused] = useState<{
    threadId: string
    message: string
  } | null>(null)
  const [attempt, setAttempt] = useState(0)
  const runtimeKey =
    openAgentId && threadId
      ? `${selectedWorkspaceId}:${userId}:${openAgentId}:${threadId}:${attempt}`
      : null
  const [historyFailure, setHistoryFailure] = useState<{
    runtimeKey: string
    error: unknown
  } | null>(null)
  const handleRefused = useCallback(
    (message: string) => {
      if (threadId) setRefused({ threadId, message })
    },
    [threadId]
  )
  const handleHistoryFailed = useCallback(
    (error: unknown) => {
      if (runtimeKey) setHistoryFailure({ runtimeKey, error })
    },
    [runtimeKey]
  )
  const handleFirstMessageSent = useCallback(() => {
    if (!threadId) return
    setStarted((s) =>
      s[threadId]
        ? { ...s, [threadId]: { ...s[threadId], firstMessage: undefined } }
        : s
    )
  }, [threadId])

  // Switching workspace leaves the previous workspace's thread or draft for
  // a new chat. A stored workspace that turned out invalid and was replaced
  // was never shown, so a link opened meanwhile stays.
  const shownWorkspace = useRef(selectedWorkspaceId)
  useEffect(() => {
    const previous = shownWorkspace.current
    shownWorkspace.current = selectedWorkspaceId
    if (
      previous &&
      selectedWorkspaceId &&
      previous !== selectedWorkspaceId &&
      workspaces.some((w) => w.id === previous) &&
      (search.thread || search.agent || search.work_item)
    ) {
      void navigate({ to: '/chat', search: {}, replace: true })
    }
  }, [
    selectedWorkspaceId,
    workspaces,
    search.thread,
    search.agent,
    search.work_item,
    navigate,
  ])

  // The first message of a draft names a new thread and moves the page to
  // it; the thread's runtime sends the message.
  const startThread = (message: DraftMessage) => {
    const agentId = draft?.agent_id
    if (!agentId || !selectedWorkspaceId || !userId) return
    const id = newThreadId()
    setStarted((s) => ({
      ...s,
      [id]: {
        workspaceId: selectedWorkspaceId,
        userId,
        agentId,
        firstMessage: {
          ...message,
          // The work item comes first, see itemMessage.
          text: [workItem.message, message.text].filter(Boolean).join('\n\n'),
        },
      },
    }))
    // The composer glides from the middle of the draft to the thread's end.
    void navigate({
      to: '/chat',
      search: { thread: id },
      replace: true,
      viewTransition: true,
    })
  }

  const startNewChat = (agentId?: string | null) =>
    void navigate({
      to: '/chat',
      search: agentId ? { agent: agentId } : {},
      replace: true,
    })

  // After every run: a thread's first run creates its session, so refresh
  // the threads. The server titles a thread that has none once a run on it
  // succeeds, and that title lands after the run ends, so for an untitled
  // thread they are read again later to show it.
  const handleRunSettled = () => {
    void queryClient.invalidateQueries({ queryKey: ['sessions'] })
    if (openSession?.title?.trim()) return
    for (const delay of TITLE_REFRESH_DELAYS_MS) {
      setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: ['sessions'] })
      }, delay)
    }
  }

  const renameMutation = useUpdateSessionTitle()
  const handleRename = async (session: SessionAddress, title: string) => {
    await renameMutation.mutateAsync({
      app_name: session.app_name,
      user_id: session.user_id,
      session_id: session.session_id,
      title,
    })
  }

  let header: ReactNode = null
  let content: ReactNode
  if (!threadId) {
    content = (
      <DraftView
        agent={draft}
        agentSelector={<AgentSelector selected={draft} onPick={pickAgent} />}
        about={
          search.work_item && (
            <AboutWorkItem
              workItem={workItem}
              onRemove={() =>
                void navigate({
                  to: '/chat',
                  search: { agent: search.agent },
                  replace: true,
                })
              }
            />
          )
        }
        aboutReady={!!workItem.message}
        onSend={startThread}
      />
    )
  } else if (refused?.threadId === threadId) {
    content = (
      <ThreadNotFound
        detail={refused.message}
        onStartNew={() => startNewChat(openAgentId)}
      />
    )
  } else if (!view || view.kind === 'loading') {
    content = <ThreadLoading />
  } else if (view.kind === 'failed') {
    content = (
      <ThreadLoadFailed
        error={view.error}
        onRetry={() => {
          if (sessionQuery.isError) void sessionQuery.refetch()
          if (agentsQuery.isError) void agentsQuery.refetch()
        }}
      />
    )
  } else if (view.kind === 'not-found') {
    content = <ThreadNotFound onStartNew={() => startNewChat()} />
  } else if (historyFailure && historyFailure.runtimeKey === runtimeKey) {
    content = (
      <ThreadLoadFailed
        error={historyFailure.error}
        onRetry={() => setAttempt((a) => a + 1)}
      />
    )
  } else if (!runtimeKey) {
    content = <ThreadLoading />
  } else {
    const agentName = openAgent?.name ?? 'Agent'
    const title = openSession?.title?.trim() || agentName
    const address: SessionAddress = {
      app_name: AGUI_APP_NAME,
      user_id: userId,
      session_id: sessionIdOf(threadId),
    }
    header = (
      <ThreadHeader
        title={title}
        agentName={agentName}
        agentIconUrl={openAgent ? agentIconUrl(openAgent) : undefined}
        threadId={threadId}
        onRename={(t) => handleRename(address, t)}
        onDelete={() =>
          requestDelete({ session: address, title, agentId: openAgentId })
        }
      />
    )
    content = (
      <AGUIChatWithRuntime
        key={runtimeKey}
        openRunRef={openRun}
        agentId={view.agentId}
        agent={openAgent ?? undefined}
        threadId={threadId}
        fresh={!!startedThread?.firstMessage}
        firstMessage={startedThread?.firstMessage}
        onFirstMessageSent={handleFirstMessageSent}
        onRunSettled={handleRunSettled}
        onThreadRefused={handleRefused}
        onHistoryFailed={handleHistoryFailed}
      />
    )
  }

  return (
    <>
      <PageHeader />
      <Main fixed fluid className='flex flex-col px-0 py-0'>
        {header}
        {content}
      </Main>
    </>
  )
}

// A2UIStoreContext gives message parts access to the thread's surfaces.
const A2UIStoreContext = createContext<A2UIStore | null>(null)

function useA2UIContext(): A2UIStore {
  const store = useContext(A2UIStoreContext)
  if (!store) throw new Error('A2UI store missing')
  return store
}

// useOwnedA2UIStore creates and owns one thread's surfaces and feeds every
// butter.a2ui CUSTOM event to it in arrival order. What the thread already
// holds arrives with its history (useThreadHistory).
function useOwnedA2UIStore(httpAgent: ButterAGUIAgent) {
  const [store] = useState(() => new A2UIStore())

  useEffect(() => {
    const sub = httpAgent.subscribe({
      onCustomEvent: ({ event }) => {
        if (event.name === EVENT_NAME) store.apply(event.value)
      },
    })
    return () => sub.unsubscribe()
  }, [httpAgent, store])

  useEffect(() => () => store.dispose(), [store])
  return store
}

// useThreadHistory hydrates the runtime with the thread's conversation. Its
// history and UI snapshot load together: the surfaces land in the store and
// each reply shows the ones it produced. The runtime loads once per thread,
// so StrictMode's rehearsal unmount must not cancel the load. A failed load
// goes to onFailed, and the page offers Retry. The history also tells how
// the thread's last run ended, if it failed or was stopped (readingLastRun,
// useLastRun).
//
// A run can hold the thread when it opens (ADR-0016 decision 8). The reads
// then show the thread up to the turn that started the run, and load() has
// the runtime resume the run: the runtime puts the run's reply, running,
// under that turn and runs resume(), which hands the run to follower. That
// turn is the run's input, which its notice quotes if it fails or is
// stopped (followingLastRun).
function useThreadHistory(
  agentId: string,
  threadId: string,
  store: A2UIStore,
  follower: RunFollower,
  onFailed: (err: unknown) => void,
  readingLastRun: () => (history: ThreadHistory) => void,
  followingLastRun: (input: TurnInput) => void
): ThreadHistoryAdapter {
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  return useMemo<ThreadHistoryAdapter>(
    () => ({
      async load() {
        try {
          const takeLastRun = readingLastRun()
          const read = await loadThread(agentId, threadId)
          const repository = restoreThread(read, store)
          takeLastRun(read.history)
          if (!runningOf(read)) return repository
          // A run only the snapshot names started after the history was
          // read, which lacks its turn: follower waits that one out.
          follower.found(read.history.running)
          followingLastRun(runningInput(read.history))
          // unstable_resume goes with a resume(): without one, the runtime
          // would start a run of its own.
          return { ...repository, unstable_resume: true }
        } catch (err) {
          if (mounted.current) onFailed(err)
          return { messages: [] }
        }
      },
      // resume follows the run until it ended (RunFollower.follow): it
      // streams the run's reply from the run's log, or waits the run out and
      // shows its end through a new read of the thread.
      async *resume(options) {
        yield* follower.follow(options)
      },
      // The server keeps the conversation; nothing to write back.
      async append() {},
    }),
    [
      agentId,
      threadId,
      store,
      follower,
      onFailed,
      readingLastRun,
      followingLastRun,
    ]
  )
}

// useRunErrorReporter shows each failed run once, as a toast. A run the
// server refused because the thread cannot be used from here goes to
// onRefused instead, and the page shows the thread as not found. A run a
// person stopped did not fail, and one that a limit refused has its notice
// (LastRunNotice), so neither is reported.
function useRunErrorReporter(onRefused: (message: string) => void) {
  const refusedRef = useRef(onRefused)
  useEffect(() => {
    refusedRef.current = onRefused
  })
  const [report] = useState(() => {
    const toastOnce = errorReporter((message) => toast.error(message))
    return (err: unknown) => {
      if (runStopped(err) || runRefused(err)) return
      const refusal = threadRefusal(err)
      if (refusal === null) toastOnce(err)
      else refusedRef.current(refusal)
    }
  })
  return report
}

// useFirstMessage sends the message that started the thread from the draft
// once its runtime is up, as the composer sends one: its text, and its
// images read into attachments. A failure is reported instead of lost.
function useFirstMessage(
  runtime: AssistantRuntime,
  message: DraftMessage | undefined,
  onSent: () => void,
  onError: (err: unknown) => void
) {
  const sent = useRef(false)
  useEffect(() => {
    if (!message || sent.current) return
    sent.current = true
    onSent()
    void Promise.all(message.images.map(imageAttachment))
      .then((attachments) =>
        runtime.thread.append({
          role: 'user',
          content: message.text ? [{ type: 'text', text: message.text }] : [],
          attachments,
        })
      )
      .catch(onError)
  }, [runtime, message, onSent, onError])
}

// useStreamFallback hands a run this page started to the follower when the
// run's own stream ends with the butter.fallback marker (docs/api.md "The
// fallback marker"): the run goes on, but its log cannot carry it to its
// end, so the stream ended without the run's end. Once the runtime settled
// the run, the reply is resumed under the run's turn as running, and the
// follower waits the run out (RunFollower.waitOut) until the read after the
// run replaces it. A run the page starts before then calls the wait off.
function useStreamFallback(
  httpAgent: ButterAGUIAgent,
  runtime: AssistantRuntime,
  follower: RunFollower
) {
  useEffect(() => {
    let fellBack = false
    // pending is a run that fell back, which the page waits out once the
    // runtime no longer runs it.
    let pending = false
    let timer: ReturnType<typeof setTimeout> | undefined
    // The runtime settles a run after the agent's subscribers were told it
    // ended, and its state shows that a render later. The wait starts out of
    // the runtime's notification, once its state shows no run.
    const waitWhenSettled = () => {
      if (!pending || timer !== undefined) return
      timer = setTimeout(() => {
        timer = undefined
        if (!pending || runtime.thread.getState().isRunning) return
        pending = false
        waitOutRun(runtime, follower)
      })
    }
    const unsubscribe = runtime.thread.subscribe(waitWhenSettled)
    const sub = httpAgent.subscribe({
      onRunInitialized: () => {
        fellBack = false
        pending = false
      },
      onCustomEvent: ({ event }) => {
        if (event.name === AGUI_FALLBACK_EVENT) fellBack = true
      },
      onRunFinalized: () => {
        if (!fellBack) return
        fellBack = false
        pending = true
        waitWhenSettled()
      },
    })
    return () => {
      sub.unsubscribe()
      unsubscribe()
      clearTimeout(timer)
    }
  }, [httpAgent, runtime, follower])
}

// waitOutRun resumes the reply of a run whose stream fell back as running,
// in its place under the run's turn, showing what the stream showed of it,
// and has the follower wait the run out.
function waitOutRun(runtime: AssistantRuntime, follower: RunFollower) {
  const { messages } = runtime.thread.getState()
  const last = messages[messages.length - 1]
  const reply = last?.role === 'assistant' ? last : undefined
  const turn = reply ? messages[messages.length - 2] : last
  const shown: ChatModelRunResult | undefined = reply && {
    content: reply.content.filter(
      (part) => !(part.type === 'data' && part.name === AGUI_FALLBACK_EVENT)
    ),
  }
  // The runtime reports what fails in the reply's stream (onError); the
  // rejection only repeats it.
  void Promise.resolve(
    runtime.thread.resumeRun({
      parentId: turn?.id ?? null,
      stream: (options) => follower.waitOut(options, shown),
    })
  ).catch(() => {})
}

// AGUIChatWithRuntime is one thread's conversation and composer, with its own
// AG-UI client. The page keys it by thread, so it lives exactly as long as
// that thread is open; openRunRef holds its run meanwhile. Every run outlives
// its request, so unmounting it, as switching thread, New thread and leaving
// the page do, only detaches the page from a run: the run goes on. A run
// that holds the thread when it opens is followed (RunFollower): streamed
// from its log as a run started here streams, or, when its log cannot be
// followed, waited out with the composer disabled until the run ended. So is
// a run started here whose own stream falls back (useStreamFallback).
function AGUIChatWithRuntime({
  openRunRef,
  agentId,
  agent,
  threadId,
  fresh,
  firstMessage,
  onFirstMessageSent,
  onRunSettled,
  onThreadRefused,
  onHistoryFailed,
}: {
  openRunRef: RefObject<LocalRun | null>
  agentId: string
  // agent is the thread's agent as the agent list has it, for its name and
  // avatar.
  agent: Agent | undefined
  threadId: string
  // fresh is a thread started on this page: it has no conversation to read.
  fresh: boolean
  firstMessage?: DraftMessage
  onFirstMessageSent: () => void
  onRunSettled: () => void
  onThreadRefused: (message: string) => void
  onHistoryFailed: (err: unknown) => void
}) {
  const [httpAgent] = useState(() => {
    const client = makeHttpAgent(agentId, threadId)
    client.setModelOverride(firstMessage?.modelOverride ?? '')
    return client
  })
  // The runtime reads the thread once, when it starts.
  const [readsHistory] = useState(!fresh)
  const store = useOwnedA2UIStore(httpAgent)
  // The thread's last run when it failed or was stopped, shown under the
  // conversation.
  const { lastRun, stopped, reading, following, runError } =
    useLastRun(httpAgent)
  const [follower] = useState(
    () => new RunFollower(threadReads(agentId, threadId))
  )
  const waiting = useSyncExternalStore(follower.subscribe, follower.isPolling)
  const history = useThreadHistory(
    agentId,
    threadId,
    store,
    follower,
    onHistoryFailed,
    reading,
    following
  )
  const reportError = useRunErrorReporter(onThreadRefused)
  // The composer takes images through the adapter, whose limits count the
  // images the composer holds once the runtime is up.
  const [imageAdapter] = useState(() => new ImageAttachmentAdapter())
  const adapters = useMemo(
    () =>
      readsHistory
        ? { history, attachments: imageAdapter }
        : { attachments: imageAdapter },
    [readsHistory, history, imageAdapter]
  )
  // While the page waits out a run, the run holds the thread, so the
  // composer is disabled: a message would be refused.
  const runtime = useAgUiRuntime({
    agent: httpAgent,
    onError: reportError,
    adapters,
    isDisabled: waiting,
  })
  const runSettledRef = useRef(onRunSettled)
  useEffect(() => {
    runSettledRef.current = onRunSettled
  })
  // Once a run the page waited out ended, the thread shows as a new read has
  // it: its conversation replaces the runtime's, which drops the reply that
  // showed as running, and its surfaces replace the store's. Its history
  // tells how the run ended, if it failed or was stopped (reading). A run the
  // page streamed from its log ends as one it started: a RUN_ERROR shows the
  // run's notice and, unless a person stopped the run, its failure. Either
  // way the page then settles as after a run of its own, and so it does when
  // it stops following a run before its end, as after aborting a run's
  // request.
  useEffect(() => {
    follower.endWith({
      show: (read) => {
        runtime.thread.import(restoreThread(read, store))
        runSettledRef.current()
      },
      failed: onHistoryFailed,
      reading,
      ended: (event) => {
        if (event.type === 'RUN_ERROR') {
          runError(event)
          reportError(runErrorOf(event))
        }
        runSettledRef.current()
      },
      detached: () => runSettledRef.current(),
    })
  }, [
    follower,
    runtime,
    store,
    onHistoryFailed,
    reading,
    runError,
    reportError,
  ])
  useEffect(() => {
    imageAdapter.serve(() => runtime.thread.composer.getState().attachments)
  }, [imageAdapter, runtime])
  useFirstMessage(runtime, firstMessage, onFirstMessageSent, reportError)
  useStreamFallback(httpAgent, runtime, follower)
  useRefusedRun(agentId, threadId, httpAgent, runtime, store)

  // The run as this page follows it. Cancelling it through the runtime
  // detaches the page: it aborts the run's request, or stops the reads of a
  // run the page waits out, and ends the reply as cancelled. Deleting the
  // thread does only that. Stop ends the run on the server first, then
  // cancels a run the page streams, and waits for the end of one it waits
  // out (untilEnded).
  const localRun = useMemo<LocalRun>(
    () => ({
      canCancel: () => runtime.thread.composer.getState().canCancel,
      cancel: () => runtime.thread.composer.cancel(),
      untilEnded: () => follower.untilEnded(),
    }),
    [runtime, follower]
  )
  useEffect(() => {
    openRunRef.current = localRun
    return () => {
      if (openRunRef.current === localRun) openRunRef.current = null
    }
  }, [openRunRef, localRun])
  // A Stop that ends the run here shows it as stopped: its stream may end
  // before it says so. A run the page waits out is not ended here: the read
  // that shows its end tells how it ended (lastRun).
  const stop = useMemo(
    () =>
      stopper(() => stopAGUIRun(agentId, threadId), {
        canCancel: localRun.canCancel,
        cancel: () => {
          localRun.cancel()
          stopped()
        },
        untilEnded: localRun.untilEnded,
      }),
    [agentId, threadId, localRun, stopped]
  )

  useEffect(() => {
    const sub = httpAgent.subscribe({
      onRunFinalized: () => {
        runSettledRef.current()
      },
    })
    return () => sub.unsubscribe()
  }, [httpAgent])

  return (
    <AssistantRuntimeProvider runtime={runtime} config={chatAuiConfig}>
      <A2UIStoreContext.Provider value={store}>
        <FormSubmitBridge store={store} httpAgent={httpAgent} />
        <RunEffectsBridge follower={follower} store={store} />
        {/* Images dropped anywhere on the conversation go to the composer. */}
        <ComposerPrimitive.AttachmentDropzone
          disabled={waiting}
          className={cn(
            dialScope,
            'flex min-h-0 flex-1 flex-col data-[dragging=true]:ring-2 data-[dragging=true]:ring-ring/50 data-[dragging=true]:ring-inset'
          )}
        >
          <ThreadArea
            agent={agent}
            httpAgent={httpAgent}
            lastRun={lastRun}
            onSendError={reportError}
          />
          <SharedStatePanel />
          <ComposerArea
            agent={agent}
            httpAgent={httpAgent}
            imageAdapter={imageAdapter}
            onSendError={reportError}
            onStop={stop}
          />
        </ComposerPrimitive.AttachmentDropzone>
      </A2UIStoreContext.Provider>
    </AssistantRuntimeProvider>
  )
}

// FormSubmitBridge sends form submissions through the chat runtime so the
// resumed run streams into this conversation. The submission shows up as a
// readable user reply; the request itself carries only the form's own
// addressed resume entry (ButterAGUIAgent.resumeNextRunWith).
function FormSubmitBridge({
  store,
  httpAgent,
}: {
  store: A2UIStore
  httpAgent: ButterAGUIAgent
}) {
  const steerAway = useAgUiSteerAway()
  useEffect(() => {
    store.setSubmitter(async (entry, values) => {
      const form = entry.form
      if (!form) throw new Error('not a form')
      httpAgent.resumeNextRunWith(
        form.interruptId,
        submissionPayload(entry.id, form, values)
      )
      try {
        await steerAway(readableReply(form, values))
      } finally {
        httpAgent.clearNextRun()
      }
    })
    return () => store.setSubmitter(undefined)
  }, [store, httpAgent, steerAway])
  return null
}

// RunEffectsBridge lets a run the page follows from its log (RunFollower)
// change what a run the page streams changes besides its reply, which the
// runtime applies only for the runs it streams itself: its butter.a2ui
// events go to the A2UI store, as useOwnedA2UIStore feeds them, and its
// STATE_* events to the shared state, through the runtime's setter, which is
// reachable only inside the runtime's provider.
function RunEffectsBridge({
  follower,
  store,
}: {
  follower: RunFollower
  store: A2UIStore
}) {
  const setState = useAgUiSetState<unknown>()
  useEffect(() => {
    follower.setEffects({
      a2ui: (value) => store.apply(value),
      state: setState,
    })
  }, [follower, store, setState])
  return null
}

// useReplies answers open Interrupts the way a form does: the runtime's
// steer-away path shows the reply as the user's message and starts the run
// although Interrupts are open, and the agent decides what that one run's
// resume carries. A failure is reported instead of lost.
function useReplies(
  httpAgent: ButterAGUIAgent,
  onError: (err: unknown) => void
) {
  const steerAway = useAgUiSteerAway()
  const steer = async (reply: CreateAppendMessage) => {
    try {
      await steerAway(reply)
    } catch (err) {
      onError(err)
    } finally {
      httpAgent.clearNextRun()
    }
  }
  return {
    // answer sends text as the answer to exactly this Interrupt.
    answer(interruptId: string, text: string) {
      httpAgent.resumeNextRunWith(interruptId, text)
      return steer(text)
    },
    // answerOldest sends a plain message, which the server takes as the
    // answer to its oldest open Interrupt (ADR-0002): its text is the
    // answer, and its images go with it.
    answerOldest(reply: CreateAppendMessage) {
      httpAgent.sendNextRunAsMessage()
      return steer(reply)
    },
  }
}

function PageHeader() {
  return (
    <Header fixed className='h-14 border-b border-border/60 bg-background/95'>
      <Search className='sm:w-44 md:w-52 lg:w-60 xl:w-72' />
      <div className='ms-auto flex items-center gap-1 sm:gap-2'>
        <ThemeSwitch />
        <ProfileDropdown />
      </div>
    </Header>
  )
}

// A2UIDataPart places a surface where its create event arrived in the
// message; later updates of the same surface re-render it in place.
function A2UIDataPart({ data }: { data: unknown }) {
  const store = useA2UIContext()
  const locked = useAuiState((s) => s.thread.isRunning)
  if (
    !isA2UIEventValue(data) ||
    envelopeOp(data.envelope) !== 'createSurface'
  ) {
    return null
  }
  return (
    <A2UISurfaceView
      store={store}
      surfaceId={data.surfaceId}
      locked={locked}
      className='my-2 max-w-full'
    />
  )
}

// The parts of a reply: Markdown text, tool calls (the shared toolkit draws
// render_ui and adk_request_input, ToolCallView the rest), and each A2UI
// surface where its create event landed.
const REPLY_PARTS: PartComponents = {
  Text: MarkdownText,
  tools: { Fallback: ToolCallView },
  data: { by_name: { [EVENT_NAME]: A2UIDataPart } },
}

// restoredSurfaces lists what the UI snapshot brought back that no reply of
// the restored history shows.
function restoredSurfaces(store: A2UIStore) {
  return store
    .list()
    .filter(
      (e) => e.origin === 'snapshot' && !e.deleted && !store.isPlaced(e.id)
    )
}

// RestoredSurfaces shows the restored surfaces no reply shows, so each
// surface says where it came from.
function RestoredSurfaces() {
  const store = useA2UIStore(useA2UIContext())
  const locked = useAuiState((s) => s.thread.isRunning)
  const restored = restoredSurfaces(store)
  if (restored.length === 0) return null
  return (
    <section
      aria-label='Restored from this conversation'
      className='flex flex-col gap-3'
    >
      <p className='flex items-center gap-1.5 text-xs text-muted-foreground'>
        <History className='size-3.5' />
        Restored from earlier in this conversation
      </p>
      {restored.map((entry) => (
        <div key={entry.id} className='flex flex-col gap-1'>
          <p className='text-xs text-muted-foreground'>
            {entry.kind === 'form'
              ? 'Waiting for your answer'
              : 'Result card from an earlier reply'}
          </p>
          <A2UISurfaceView store={store} surfaceId={entry.id} locked={locked} />
        </div>
      ))}
    </section>
  )
}

// The runtime starts loading a thread's history only after it mounts, so
// for a moment every thread looks empty, and a quick load shows its skeleton
// only briefly. The skeleton and the hero fade in after a short delay, so
// neither flashes.
const FADE_IN_LATE = 'animate-in fade-in fill-mode-both delay-150 duration-300'

// ThreadArea shows the conversation, and follows it while it grows as long as
// its end is in view. Each reply carries the agent's avatar
// and name; a skeleton stands in while the history loads, and a thread
// without messages introduces the agent. A last run that failed or was
// stopped shows under it. A thread that opened during a run still loads
// until the page followed the run to its end, but it shows its conversation
// and the run's reply as running meanwhile, so the skeleton stands in only
// for a thread with no messages yet.
function ThreadArea({
  agent,
  httpAgent,
  lastRun,
  onSendError,
}: {
  agent: Agent | undefined
  httpAgent: ButterAGUIAgent
  lastRun: LastRun | null
  onSendError: (err: unknown) => void
}) {
  const chatAgent = useMemo<ChatAgent>(
    () => ({
      name: agent?.name || 'Agent',
      iconUrl: (agent && agentIconUrl(agent)) || undefined,
    }),
    [agent]
  )
  return (
    <ChatAgentContext.Provider value={chatAgent}>
      <ThreadErrorBoundary>
        <ThreadPrimitive.Root
          className={cn(dialBackdrop, 'relative flex min-h-0 flex-1 flex-col')}
        >
          <ThreadPrimitive.Viewport className='min-h-0 flex-1 scrollbar-thin overflow-y-auto px-4 pt-4 pb-10'>
            <div className='mx-auto flex max-w-3xl flex-col gap-3'>
              <AuiIf
                condition={(s) =>
                  s.thread.isLoading && s.thread.messages.length === 0
                }
              >
                <ThreadSkeleton className={FADE_IN_LATE} />
              </AuiIf>
              <AuiIf condition={(s) => s.thread.isEmpty}>
                <EmptyThread agent={chatAgent} />
              </AuiIf>
              <RestoredSurfaces />
              <div>
                <ThreadMessages replyParts={REPLY_PARTS} />
              </div>
              <InterruptPrompts
                httpAgent={httpAgent}
                onSendError={onSendError}
              />
              <LastRunNotice lastRun={lastRun} />
            </div>
          </ThreadPrimitive.Viewport>
          {/* The conversation fades into the header and the composer. */}
          <div
            aria-hidden
            className='pointer-events-none absolute inset-x-0 top-0 h-4 bg-linear-to-b from-background to-transparent'
          />
          <div
            aria-hidden
            className='pointer-events-none absolute inset-x-0 bottom-0 h-8 bg-linear-to-t from-background to-transparent'
          />
          <ThreadPrimitive.ScrollToBottom asChild>
            <button
              type='button'
              aria-label='Scroll to the latest message'
              className='absolute bottom-3 left-1/2 inline-flex size-9 -translate-x-1/2 touch-manipulation items-center justify-center rounded-full border border-border/70 bg-card text-muted-foreground shadow-sm transition-[color,opacity,scale] duration-200 ease-out hover:text-foreground active:scale-[0.96] disabled:pointer-events-none disabled:opacity-0 motion-reduce:active:scale-100'
            >
              <ArrowDown className='size-4' />
            </button>
          </ThreadPrimitive.ScrollToBottom>
        </ThreadPrimitive.Root>
      </ThreadErrorBoundary>
    </ChatAgentContext.Provider>
  )
}

// EmptyThread introduces the agent of a thread without messages, unless
// cards restored from the thread are shown instead.
function EmptyThread({ agent }: { agent: ChatAgent }) {
  const store = useA2UIStore(useA2UIContext())
  if (restoredSurfaces(store).length > 0) return null
  return (
    <AgentHero
      name={agent.name}
      iconUrl={agent.iconUrl}
      className={FADE_IN_LATE}
    />
  )
}

// InterruptPrompts asks each open question that has no form. An answer goes
// to its own Interrupt alone; the others stay open.
function InterruptPrompts({
  httpAgent,
  onSendError,
}: {
  httpAgent: ButterAGUIAgent
  onSendError: (err: unknown) => void
}) {
  const interrupts = useAgUiInterrupts()
  const replies = useReplies(httpAgent, onSendError)
  const store = useA2UIStore(useA2UIContext())

  // An Interrupt with a form is answered through the form; the text prompt
  // is only for the rest.
  const textOnly = interrupts.filter((i) => !store.formFor(i.id))
  if (textOnly.length === 0) return null

  return (
    <>
      {textOnly.map((interrupt) => (
        <InterruptPrompt
          key={interrupt.id}
          interrupt={interrupt}
          onResolve={(answer) => void replies.answer(interrupt.id, answer)}
        />
      ))}
    </>
  )
}

function InterruptPrompt({
  interrupt,
  onResolve,
}: {
  interrupt: { id: string; message?: string }
  onResolve: (answer: string) => void
}) {
  const [answer, setAnswer] = useState('')
  const questionId = useId()
  return (
    <div
      role='group'
      aria-labelledby={questionId}
      className='max-w-[72ch] rounded-2xl border border-signal/35 bg-signal/8 p-3.5 text-sm'
    >
      <div className='flex items-center gap-2.5'>
        <Signal state='waiting' />
        <p id={questionId} className='min-w-0 font-medium'>
          {interrupt.message || 'The workflow needs your input.'}
        </p>
      </div>
      <div className='mt-3 flex items-end gap-2'>
        <Textarea
          value={answer}
          onChange={(e) => setAnswer(e.target.value)}
          onKeyDown={(e) => {
            // Enter also confirms what an input method composes. Safari
            // reports that one as no longer composing, with keyCode 229.
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault()
              if (answer.trim() !== '') onResolve(answer.trim())
            }
          }}
          rows={1}
          className='min-h-0 resize-none bg-background text-sm'
          placeholder='Type your answer…'
        />
        <Button
          size='sm'
          disabled={answer.trim() === ''}
          onClick={() => onResolve(answer.trim())}
        >
          Answer
        </Button>
      </div>
    </div>
  )
}

function SharedStatePanel() {
  const state = useAgUiState()
  const [stateOpen, setStateOpen] = useState(false)

  if (state === undefined) return null

  return (
    <div className={cn(dialBackdrop, 'px-4 pb-2')}>
      <div className='mx-auto max-w-3xl'>
        <button
          type='button'
          className='flex items-center gap-1 text-xs text-muted-foreground'
          onClick={() => setStateOpen((v) => !v)}
        >
          <ChevronDown
            className={cn(
              'size-3 transition-transform',
              !stateOpen && '-rotate-90'
            )}
          />
          Shared state
        </button>
        {stateOpen && (
          <pre className='mt-1 max-h-40 overflow-auto rounded border border-border bg-muted/40 p-2 text-xs'>
            {JSON.stringify(state, null, 2)}
          </pre>
        )}
      </div>
    </div>
  )
}

// ComposerArea sends the user's messages, with the images attached to them:
// picked, pasted, or dropped on the conversation. A file the adapter refuses
// is reported with why. While questions are open the runtime refuses an
// ordinary send, so the message goes out as a plain message instead, and the
// server takes its text as the answer to its earliest open question
// (ADR-0002), its images going with it. A hint says so. While a run goes on,
// the line under the message says so and Stop takes Send's place. While the page waits out a run, the composer is
// disabled, images included.
function ComposerArea({
  agent,
  httpAgent,
  imageAdapter,
  onSendError,
  onStop,
}: {
  agent: Agent | undefined
  httpAgent: ButterAGUIAgent
  imageAdapter: ImageAttachmentAdapter
  onSendError: (err: unknown) => void
  onStop: () => Promise<void>
}) {
  const answering = useAgUiInterrupts().length > 0
  const disabled = useAuiState((s) => s.thread.isDisabled)
  const running = useAuiState((s) => s.thread.isRunning)
  const [modelOverride, setModelOverride] = useState(() =>
    httpAgent.getModelOverride()
  )
  const replies = useReplies(httpAgent, onSendError)
  const aui = useAui()
  const hintId = useId()

  useAuiEvent('composer.attachmentAddError', (event) => {
    toast.error(attachmentRefusal(event))
  })

  // Takes over Enter (the form's submit) and the Send button.
  const sendAsAnswer = (e: SyntheticEvent) => {
    if (!answering) return
    e.preventDefault()
    const { text, attachments } = aui.composer.getState()
    const answer = text.trim()
    if (answer === '') {
      // The server takes a message's text as the answer, so images alone
      // answer nothing.
      if (attachments.length > 0) {
        toast.error('Type your answer; the images are sent with it.')
      }
      return
    }
    aui.composer.setText('')
    void aui.composer.clearAttachments()
    void sendAll(imageAdapter, attachments).then(
      (sent) =>
        replies.answerOldest({
          role: 'user',
          content: [{ type: 'text', text: answer }],
          attachments: sent,
        }),
      onSendError
    )
  }

  const overridable = supportsChatModelOverride(agent)
  const idle = overridable ? '' : (agent?.name ?? '')
  return (
    <div className='px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))]'>
      <div className='mx-auto max-w-3xl'>
        <ComposerPrimitive.Root
          data-composer
          onSubmit={sendAsAnswer}
          className={COMPOSER_CARD}
        >
          {answering && (
            <p
              id={hintId}
              className='flex items-center gap-1.5 px-4 pt-3 text-xs text-muted-foreground'
            >
              <Reply className='size-3.5' />
              Sending answers the earliest open question.
            </p>
          )}
          <ComposerImages className='gap-2 px-4 pt-4' />
          <ComposerPrimitive.Input
            autoFocus
            placeholder='Message the agent…'
            aria-describedby={answering ? hintId : undefined}
            rows={1}
            className={cn(dialBackdrop, COMPOSER_INPUT)}
          />
          <ComposerFooter
            signal={running ? 'running' : answering ? 'waiting' : 'idle'}
            tools={<AttachImagesButton disabled={disabled} />}
            action={
              <>
                <AuiIf condition={(s) => s.thread.isRunning}>
                  <StopButton onStop={onStop} />
                </AuiIf>
                <AuiIf condition={(s) => !s.thread.isRunning}>
                  <ComposerPrimitive.Send asChild onClick={sendAsAnswer}>
                    <ComposerAction primary aria-label='Send'>
                      <CornerDownLeft className='size-4' />
                    </ComposerAction>
                  </ComposerPrimitive.Send>
                </AuiIf>
              </>
            }
          >
            <MorphText
              text={running ? 'Running…' : idle}
              className='shrink-0 text-[0.8rem] text-muted-foreground'
            />
            {overridable && (
              <ChatModelSelector
                value={modelOverride}
                disabled={disabled || running}
                onChange={(value) => {
                  httpAgent.setModelOverride(value)
                  setModelOverride(value)
                }}
              />
            )}
          </ComposerFooter>
        </ComposerPrimitive.Root>
        <ChatDisclaimer />
      </div>
    </div>
  )
}

// StopButton stops the run: on the server, then here (stopper). It is
// disabled while the Stop is under way. A Stop the server refused is
// reported, and the run goes on.
function StopButton({ onStop }: { onStop: () => Promise<void> }) {
  const canCancel = useAuiState((s) => s.composer.canCancel)
  const [stopping, setStopping] = useState(false)
  const [reportFailure] = useState(() =>
    errorReporter((message) =>
      toast.error(`Could not stop the run: ${message}`)
    )
  )
  return (
    <ComposerAction
      aria-label='Stop'
      disabled={stopping || !canCancel}
      onClick={() => {
        setStopping(true)
        onStop()
          .catch(reportFailure)
          .finally(() => setStopping(false))
      }}
    >
      <Square className='size-3 fill-current' />
      Stop
    </ComposerAction>
  )
}
