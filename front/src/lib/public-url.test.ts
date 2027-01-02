import { describe, expect, it } from 'vitest'
import { isPublicOrigin, isPublicUrl } from './public-url'

describe('the addresses that the server accepts', () => {
  it.each([
    ['https://butter.example.com', true, true],
    ['https://butter.example.com/', true, true],
    ['https://butter.example.com:8443', true, true],
    ['http://localhost:8080', true, true],
    ['http://127.0.0.1', true, true],
    ['http://[::1]:8080', true, true],
    ['https://butter.example.com/app', true, false],
    ['https://butter.example.com?x', true, false],
    ['https://butter.example.com#', true, false],
    ['https://butter.example.com@evil.example', true, false],
    ['http://butter.example.com', false, false],
    ['http://localhost.evil.example', false, false],
    ['butter.example.com', false, false],
    ['javascript://localhost', false, false],
    ['', false, false],
  ])('%s', (value, url, origin) => {
    expect(isPublicUrl(value)).toBe(url)
    expect(isPublicOrigin(value)).toBe(origin)
  })
})
