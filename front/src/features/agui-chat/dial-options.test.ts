import { expect, test } from 'vitest'
import { matchingOptions, stepOption, type DialOption } from './dial-options'

const options: DialOption[] = [
  { value: '', label: 'Agent default model' },
  { value: 'opus', label: 'opus', detail: 'Anthropic', group: 'Anthropic' },
  { value: 'mini', label: 'mini', detail: 'OpenAI', group: 'OpenAI' },
]
const values = (found: readonly DialOption[]) => found.map((o) => o.value)

test('an empty query keeps every option', () => {
  expect(matchingOptions(options, '  ')).toBe(options)
})

test('a query matches label, detail and group, by words in any order', () => {
  expect(values(matchingOptions(options, 'OPENAI'))).toEqual(['mini'])
  expect(values(matchingOptions(options, 'anthropic op'))).toEqual(['opus'])
  expect(values(matchingOptions(options, 'model mini'))).toEqual([])
})

test('keys step through the options and stop at the ends', () => {
  const [first, second, last] = options
  expect(stepOption(options, first, 'ArrowRight')).toBe(second)
  expect(stepOption(options, last, 'ArrowDown')).toBe(last)
  expect(stepOption(options, first, 'ArrowLeft')).toBe(first)
  expect(stepOption(options, last, 'Home')).toBe(first)
  expect(stepOption(options, first, 'End')).toBe(last)
  expect(stepOption([], undefined, 'ArrowRight')).toBeUndefined()
})
