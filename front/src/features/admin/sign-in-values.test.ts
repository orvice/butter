import { AuthSettingsSchema } from '@/gen/agents/v1/auth_settings_pb'
import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  accountsSchema,
  formatDuration,
  fromAccountsValues,
  toAccountsValues,
} from './sign-in-values'

const defaults = create(AuthSettingsSchema, {
  oauthSignup: { emails: [] },
  sessionTtlSeconds: 7 * 86400,
})

describe('the sign-in settings in a form', () => {
  it.each([
    ['nothing set', {}],
    ['nobody', { oauthSignup: { emails: [] } }],
    ['anyone', { oauthSignup: { emails: ['*'] } }],
    ['a list', { oauthSignup: { emails: ['a@b.example', '@c.example'] } }],
    ['a time', { sessionTtlSeconds: 90 * 60 }],
    ['a time of no whole minutes', { sessionTtlSeconds: 301 }],
  ])('keeps %s as it is', (_, init) => {
    const settings = create(AuthSettingsSchema, init)
    const values = toAccountsValues(settings, defaults)
    expect(accountsSchema.safeParse(values).success).toBe(true)
    expect(create(AuthSettingsSchema, fromAccountsValues(values))).toEqual(
      settings
    )
  })

  it('names a time in the largest unit that fits', () => {
    expect([604800, 86400, 5400, 3600, 301].map(formatDuration)).toEqual([
      '7 days',
      '1 day',
      '90 minutes',
      '1 hour',
      '301 seconds',
    ])
  })

  it.each([
    ['', 'days'],
    ['0', 'days'],
    ['-1', 'days'],
    ['4', 'minutes'],
    ['366', 'days'],
    ['5.01', 'minutes'],
  ] as const)('refuses %s %s', (amount, unit) => {
    const values = toAccountsValues(create(AuthSettingsSchema), defaults)
    expect(
      accountsSchema.safeParse({ ...values, duration: 'custom', amount, unit })
        .success
    ).toBe(false)
  })
})
