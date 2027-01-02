import { z } from 'zod'
import type { AuthSettings } from '@/gen/agents/v1/auth_settings_pb'

/**
 * Resets a form to what was saved. Otherwise a form's resetOptions count here as
 * well, and what was entered would stay, a client secret included.
 */
export const ALL = { keepDirtyValues: false }

const SECONDS = { seconds: 1, minutes: 60, hours: 3600, days: 86400 } as const

export type Unit = keyof typeof SECONDS
export const UNITS = Object.keys(SECONDS) as [Unit, ...Unit[]]

// The limits of the server.
const MIN_SECONDS = 5 * SECONDS.minutes
const MAX_SECONDS = 365 * SECONDS.days

/** The largest unit that needs no fraction. */
function split(seconds: number): { amount: number; unit: Unit } {
  const unit =
    [...UNITS].reverse().find((u) => seconds % SECONDS[u] === 0) ?? 'seconds'
  return { amount: seconds / SECONDS[unit], unit }
}

export function formatDuration(seconds: number): string {
  const { amount, unit } = split(seconds)
  return `${amount} ${amount === 1 ? unit.slice(0, -1) : unit}`
}

export function parseEntries(text: string): string[] {
  return text.split(/[\s,;]+/).filter(Boolean)
}

/** An address, or a domain such as @example.com. */
function isEntry(entry: string): boolean {
  return /^[^@\s]*@[^@*\s]+$/.test(entry)
}

/** Who a list lets in, in words. */
export function describeSignup(emails: string[]): string {
  if (emails.includes('*')) return 'anyone'
  return emails.join(', ') || 'nobody'
}

// The `file` choices leave the setting to the configuration file.
export const accountsSchema = z
  .object({
    signup: z.enum(['file', 'nobody', 'listed', 'anyone']),
    entries: z.string(),
    duration: z.enum(['file', 'custom']),
    amount: z.string(),
    unit: z.enum(UNITS),
  })
  .superRefine((v, ctx) => {
    if (v.signup === 'listed') {
      const entries = parseEntries(v.entries)
      const wrong = entries.filter((e) => !isEntry(e))
      if (entries.length === 0 || wrong.length > 0) {
        ctx.addIssue({
          code: 'custom',
          path: ['entries'],
          message: wrong.length
            ? `Enter addresses like ann@example.com or domains like @example.com, not ${wrong.join(', ')}.`
            : 'Enter at least one address or domain, or choose Nobody new.',
        })
      }
    }
    if (v.duration === 'custom') {
      const seconds = Number(v.amount) * SECONDS[v.unit]
      if (
        !Number.isInteger(seconds) ||
        seconds < MIN_SECONDS ||
        seconds > MAX_SECONDS
      ) {
        ctx.addIssue({
          code: 'custom',
          path: ['amount'],
          message: 'Enter a time from 5 minutes to 365 days.',
        })
      }
    }
  })

export type AccountsValues = z.infer<typeof accountsSchema>

export function toAccountsValues(
  settings: AuthSettings,
  defaults: AuthSettings
): AccountsValues {
  const emails = settings.oauthSignup?.emails
  const { amount, unit } = split(
    settings.sessionTtlSeconds ?? defaults.sessionTtlSeconds ?? 0
  )
  const signup = !emails
    ? 'file'
    : emails.includes('*')
      ? 'anyone'
      : emails.length
        ? 'listed'
        : 'nobody'
  return {
    signup,
    entries: signup === 'listed' && emails ? emails.join('\n') : '',
    duration: settings.sessionTtlSeconds === undefined ? 'file' : 'custom',
    amount: String(amount),
    unit,
  }
}

export function fromAccountsValues(v: AccountsValues) {
  const emails = {
    file: undefined,
    nobody: [],
    listed: parseEntries(v.entries),
    anyone: ['*'],
  }[v.signup]
  return {
    oauthSignup: emails && { emails },
    sessionTtlSeconds:
      v.duration === 'custom' ? Number(v.amount) * SECONDS[v.unit] : undefined,
  }
}
