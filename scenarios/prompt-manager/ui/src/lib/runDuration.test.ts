import { describe, expect, it } from 'vitest'
import { formatRunDuration } from './runDuration'

const startedAt = '2026-02-18T00:00:00Z'
const endedAt = '2026-02-18T01:02:03Z'

describe('formatRunDuration', () => {
  it.each(['completed', 'failed', 'cancelled', 'pending', 'unknown'])('does not impute a missing end for %s', status => {
    expect(formatRunDuration({ status, startedAt }, Date.parse(endedAt))).toBeNull()
  })

  it('uses the clock only for a running interval without an end', () => {
    const run = { status: 'running', startedAt }
    expect(formatRunDuration(run, Date.parse(startedAt))).toBe('0s')
    expect(formatRunDuration(run, Date.parse(startedAt) + 5199)).toBe('5s')
    expect(formatRunDuration({ ...run, endedAt }, Date.parse(startedAt))).toBe('1h 2m 3s')
  })

  it('rejects invalid or inverted timestamps', () => {
    expect(formatRunDuration({ status: 'running', startedAt: 'bad' })).toBeNull()
    expect(formatRunDuration({ status: 'running', startedAt, endedAt: 'bad' })).toBeNull()
    expect(formatRunDuration({ status: 'failed', startedAt: endedAt, endedAt: startedAt })).toBeNull()
  })
})
