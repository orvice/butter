import { format } from 'date-fns'

/**
 * The latest time a datetime-local input takes. Without it browsers accept
 * years of more than four digits, which JavaScript cannot read back.
 */
export const MAX_INPUT_TIME = '9999-12-31T23:59'

/** A time as the value of a datetime-local input. */
export const toInputTime = (time: Date) => format(time, "yyyy-MM-dd'T'HH:mm")

/** The ISO time that a text means, if it means one. */
export function isoTime(text: string): string | undefined {
  const date = new Date(text)
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString()
}
