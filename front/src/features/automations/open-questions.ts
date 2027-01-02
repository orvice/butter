import type { SessionEvent } from '@/types/api'
import { humanInputQuestion } from '@/components/chat/tool-call'

// The call a workflow's Human Input node asks a person with.
const ASK = 'adk_request_input'

export interface OpenQuestion {
  id: string
  question: string
}

interface AskPart {
  id?: string
  name?: string
  args?: unknown
}

interface Part {
  functionCall?: AskPart
  functionResponse?: AskPart
}

function partsOf(event: SessionEvent): Part[] {
  try {
    const { parts } = JSON.parse(event.content_json ?? '') as {
      parts?: Part[] | null
    }
    return Array.isArray(parts) ? parts : []
  } catch {
    return []
  }
}

/**
 * The questions of a paused session that nobody answered yet, the oldest
 * first. The server finds them the same way (internal/runtime/interrupt), and
 * takes a reply as the answer to the first one.
 */
export function openQuestions(
  events: readonly SessionEvent[] = []
): OpenQuestion[] {
  const asked: OpenQuestion[] = []
  const answered = new Set<string>()
  for (const { functionCall, functionResponse } of events.flatMap(partsOf)) {
    if (functionCall?.name === ASK && functionCall.id) {
      asked.push({
        id: functionCall.id,
        question: humanInputQuestion(functionCall.args),
      })
    }
    if (functionResponse?.name === ASK && functionResponse.id) {
      answered.add(functionResponse.id)
    }
  }
  return asked.filter((q) => !answered.has(q.id))
}
