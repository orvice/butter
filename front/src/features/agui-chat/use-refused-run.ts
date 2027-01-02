import { useEffect } from 'react'
import type { AssistantRuntime } from '@assistant-ui/react'
import type { ButterAGUIAgent } from './a2ui/agent'
import type { A2UIStore } from './a2ui/store'
import { QUOTA_CODE } from './errors'
import { loadThread, restoreThread, runningOf } from './history'

// useRefusedRun shows the thread as the server has it after a run that a
// limit refused. The server kept nothing of that run: the message it was to
// answer goes from the conversation, and a question it was to answer is open
// again. The run's notice still has the input (useLastRun).
//
// The thread stays as it is when it cannot be read, or when another run
// started meanwhile.
export function useRefusedRun(
  agentId: string,
  threadId: string,
  httpAgent: ButterAGUIAgent,
  runtime: AssistantRuntime,
  store: A2UIStore
) {
  useEffect(() => {
    let refused = false
    let read = new AbortController()
    const readAgain = async (signal: AbortSignal) => {
      try {
        const thread = await loadThread(agentId, threadId)
        await settled(runtime)
        if (signal.aborted || runningOf(thread)) return
        runtime.thread.import(restoreThread(thread, store))
      } catch {
        // The notice says what matters, and sending still works.
      }
    }
    const sub = httpAgent.subscribe({
      onRunInitialized: () => {
        refused = false
        read.abort()
      },
      onRunErrorEvent: ({ event }) => {
        refused = event.code === QUOTA_CODE
      },
      onRunFinalized: () => {
        if (!refused) return
        read = new AbortController()
        void readAgain(read.signal)
      },
    })
    return () => {
      sub.unsubscribe()
      read.abort()
    }
  }, [agentId, threadId, httpAgent, runtime, store])
}

// settled resolves once the runtime shows no run. It ends a run only after
// the agent's subscribers were told, and would add to an import before that.
function settled(runtime: AssistantRuntime): Promise<void> {
  return new Promise((resolve) => {
    const check = () => {
      if (runtime.thread.getState().isRunning) return
      unsubscribe()
      resolve()
    }
    const unsubscribe = runtime.thread.subscribe(check)
    check()
  })
}
