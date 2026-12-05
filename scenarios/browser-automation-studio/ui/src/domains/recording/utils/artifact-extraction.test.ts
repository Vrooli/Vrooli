import { describe, expect, it } from 'vitest';
import type { TimelineFrame } from '@/domains/executions';
import { extractConsoleLogs, extractNetworkEvents } from './artifact-extraction';

const frame = (id: string, artifacts: NonNullable<TimelineFrame['artifacts']>): TimelineFrame => ({
  id,
  stepIndex: 0,
  success: true,
  artifacts,
});

describe('recording artifact extraction', () => {
  it('preserves console fields, order, and defaults while filtering other artifacts', () => {
    const timestamp = '2026-11-28T01:00:00.000Z';
    const logs = extractConsoleLogs([frame('f', [
      { id: 'log', type: 'console_log', payload: { level: 'error', text: 'failed', timestamp, stack: 'at run()', location: 'workflow.ts:12' } },
      { id: 'empty', type: 'console_log', payload: {} },
      { id: 'no-payload', type: 'console_log', payload: null },
      { id: 'other', type: 'network_event', payload: {} },
    ])]);

    expect(logs).toHaveLength(2);
    expect(logs[0]).toEqual({ id: 'log', level: 'error', text: 'failed', timestamp: new Date(timestamp), stack: 'at run()', location: 'workflow.ts:12' });
    expect(logs[1]).toMatchObject({ id: 'empty', level: 'log', text: '' });
    expect(logs[1].timestamp).toBeInstanceOf(Date);
  });

  it('preserves network fields and event kind while filtering other artifacts', () => {
    const timestamp = '2026-11-28T01:01:00.000Z';
    const events = extractNetworkEvents([frame('f', [
      { id: 'event', type: 'network_event', payload: { type: 'failure', url: 'https://example.test/api', method: 'POST', resourceType: 'fetch', status: 503, ok: false, failure: 'unavailable', timestamp, durationMs: 81 } },
      { id: 'empty', type: 'network_event', payload: {} },
      { id: 'no-payload', type: 'network_event', payload: null },
      { id: 'other', type: 'console_log', payload: {} },
    ])]);

    expect(events).toHaveLength(2);
    expect(events[0]).toEqual({ id: 'event', type: 'failure', url: 'https://example.test/api', method: 'POST', resourceType: 'fetch', status: 503, ok: false, failure: 'unavailable', timestamp: new Date(timestamp), durationMs: 81 });
    expect(events[1]).toMatchObject({ id: 'empty', type: 'request', url: '' });
    expect(events[1].timestamp).toBeInstanceOf(Date);
  });
});
