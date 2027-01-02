import { expect, it } from 'vitest'
import { memberActivity } from './memberActivity'

it('projects supported observations without carrying private event payloads', () => {
  const event = { id: 'one', runId: 'run', sequence: 4, timestamp: '2026-12-14T14:26:00Z',
    eventType: 'tool_call', data: { arguments: 'private context' }, raw: { secret: 'private context' } }
  expect(memberActivity(event)).toEqual({ id: 'one', sequence: 4, timestamp: event.timestamp, label: 'Tool requested' })
  expect(memberActivity({ ...event, eventType: 'message' })).toBeNull()
  expect(memberActivity({ ...event, eventType: 'unknown' })).toBeNull()
})
