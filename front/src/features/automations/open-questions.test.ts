import type { SessionEvent } from '@/types/api'
import { expect, it } from 'vitest'
import { openQuestions } from './open-questions'

const event = (content: unknown): SessionEvent => ({
  event_id: 'e',
  content_json: typeof content === 'string' ? content : JSON.stringify(content),
})
const ask = (id: string, message: string) =>
  event({
    role: 'model',
    parts: [
      { functionCall: { id, name: 'adk_request_input', args: { message } } },
    ],
  })
const answer = (id: string) =>
  event({
    role: 'user',
    parts: [
      {
        functionResponse: {
          id,
          name: 'adk_request_input',
          response: { payload: 'yes' },
        },
      },
    ],
  })

it('lists the questions nobody answered, the oldest first', () => {
  const first = { id: 'a', question: 'Ship it?' }
  const second = { id: 'b', question: 'Which region?' }
  const asked = [ask('a', 'Ship it?'), ask('b', 'Which region?')]
  expect(openQuestions(asked)).toEqual([first, second])
  expect(openQuestions([...asked, answer('a')])).toEqual([second])
  expect(openQuestions([...asked, answer('b'), answer('a')])).toEqual([])
})

it('reads over everything else a session holds', () => {
  expect(
    openQuestions([
      event('not JSON'),
      event(''),
      event('null'),
      event({ role: 'model', parts: null }),
      event({
        parts: [{ text: 'hello' }, { functionCall: { name: 'search' } }],
      }),
      // Without an ID nothing could answer it.
      event({ parts: [{ functionCall: { name: 'adk_request_input' } }] }),
      ask('a', 'Ship it?'),
    ])
  ).toEqual([{ id: 'a', question: 'Ship it?' }])
  expect(openQuestions(undefined)).toEqual([])
})
