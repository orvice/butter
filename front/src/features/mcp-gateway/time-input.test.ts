import { describe, expect, it } from 'vitest'
import { isoTime, MAX_INPUT_TIME, toInputTime } from './time-input'

describe('isoTime', () => {
  it('reads what an input holds', () => {
    const date = new Date(2026, 11, 1, 10, 10)
    expect(isoTime(toInputTime(date))).toBe(date.toISOString())
    expect(isoTime(MAX_INPUT_TIME)).toBeDefined()
  })

  it('has no time for an empty input or a year of six digits', () => {
    expect(isoTime('')).toBeUndefined()
    expect(isoTime('202610-12-01T10:00')).toBeUndefined()
  })
})
