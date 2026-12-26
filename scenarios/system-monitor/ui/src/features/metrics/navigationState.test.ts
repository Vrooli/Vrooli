import { describe, expect, it } from 'vitest';
import { readMetricNavigationState } from './navigationState';

describe('metric navigation state', () => {
  it('keeps valid alert context and ignores removed or malformed sample state', () => {
    expect(readMetricNavigationState({
      condition: {
        alert: { id: 'alert-1', timestamp: '2026-01-01T00:00:00Z', severity: 'warning', category: 'cpu', message: 'High CPU', resolved: false },
        revalidated: true, subject: 'node-a', target: 'cpu',
      },
      sample: { selected: { timestamp: 'bad', raw: Number.NaN }, subject: 'node-a', target: 'cpu' },
    })).toEqual({ condition: expect.objectContaining({ subject: 'node-a', target: 'cpu', revalidated: true }) });
  });

  it('drops malformed or absent router state', () => {
    expect(readMetricNavigationState(null)).toEqual({});
    expect(readMetricNavigationState({ condition: { subject: 'node-a', target: 'mystery', revalidated: 'yes' } })).toEqual({});
  });
});
