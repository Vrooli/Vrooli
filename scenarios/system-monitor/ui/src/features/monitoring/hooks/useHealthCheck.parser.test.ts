import { describe, expect, it } from 'vitest';
import { parseSystemHealthStatus } from './useHealthCheck';

describe('parseSystemHealthStatus', () => {
  it('keeps the health fields the product consumes', () => {
    expect(parseSystemHealthStatus({
      status: 'ok',
      service: 'system-monitor',
      timestamp: '2026-12-09T12:00:00Z',
      uptime: 12.5,
      processor_active: true,
      maintenance_state: 'active',
    })).toEqual({
      status: 'ok',
      service: 'system-monitor',
      timestamp: '2026-12-09T12:00:00Z',
      uptime: 12.5,
      processor_active: true,
      maintenance_state: 'active',
    });
  });

  it('accepts omitted optional fields', () => {
    expect(parseSystemHealthStatus({ timestamp: '2026-12-09T12:00:00Z' })).toEqual({
      status: undefined,
      service: undefined,
      timestamp: '2026-12-09T12:00:00Z',
      uptime: undefined,
      processor_active: undefined,
      maintenance_state: undefined,
    });
  });

  it.each([
    [null, 'health response must be an object'],
    [{}, 'health.timestamp is required'],
    [{ status: 1 }, 'health.status must be a string'],
    [{ service: 1 }, 'health.service must be a string'],
    [{ timestamp: {} }, 'health.timestamp must be text or a number'],
    [{ timestamp: 'yesterday' }, 'health.timestamp must be a valid RFC3339 time'],
    [{ timestamp: Number.NaN }, 'health.timestamp must be a positive Unix time'],
    [{ uptime: Number.POSITIVE_INFINITY }, 'health.uptime must be finite'],
    [{ processor_active: 1 }, 'health.processor_active must be boolean'],
    [{ maintenance_state: 1 }, 'health.maintenance_state must be a string'],
  ])('rejects malformed input %#', (value, message) => {
    const candidate = value && typeof value === 'object' && !Array.isArray(value) && Object.keys(value).length > 0 && !('timestamp' in value)
      ? { ...value, timestamp: '2026-12-09T12:00:00Z' }
      : value;
    expect(() => parseSystemHealthStatus(candidate)).toThrow(message);
  });
});
