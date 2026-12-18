import { afterEach, describe, expect, it } from 'vitest';
import { applyRemoteSubject, remoteSubjectQuery, resetRemoteSubject, setRemoteSubject } from './remoteSubject';

afterEach(() => { resetRemoteSubject(); });

describe('remote subject API routing', () => {
  it('leaves local requests unchanged', () => {
    expect(applyRemoteSubject('/alerts?status=active')).toBe('/alerts?status=active');
    expect(remoteSubjectQuery('/alerts?status=active')).toBe('');
  });

  it('adds node and binding to machine-scoped REST and Connect paths', () => {
    setRemoteSubject({ node: 'node-1', binding: 'node-1/0/1' });
    expect(applyRemoteSubject('/alerts?status=active')).toBe('/alerts?status=active&node=node-1&binding=node-1%2F0%2F1');
    expect(applyRemoteSubject('/api/v1/capacity/usage?include_recent=true')).toBe('/api/v1/capacity/usage?include_recent=true&node=node-1&binding=node-1%2F0%2F1');
    expect(applyRemoteSubject('/logs?limit=10')).toBe('/logs?limit=10&node=node-1&binding=node-1%2F0%2F1');
    expect(remoteSubjectQuery('/forensics/summary')).toBe('?node=node-1&binding=node-1%2F0%2F1');
    expect(remoteSubjectQuery('/alerts?status=active')).toBe('?node=node-1&binding=node-1%2F0%2F1');
    expect(remoteSubjectQuery('/api/v1/metrics/processes/timeline?window=1h')).toBe('?node=node-1&binding=node-1%2F0%2F1');
    expect(remoteSubjectQuery('/investigations/scripts')).toBe('?node=node-1&binding=node-1%2F0%2F1');
  });

  it('waits for a verified selection before sending any implicit remote reads', () => {
    setRemoteSubject({ node: 'node-1' });
    expect(() => remoteSubjectQuery('/alerts')).toThrow('Verify machine access');
    expect(() => applyRemoteSubject('/logs')).toThrow('Verify machine access');
    expect(applyRemoteSubject('/machines')).toBe('/machines');
  });

  it('preserves explicit node and binding parameters for Connect procedures', () => {
    setRemoteSubject({ node: 'node-2' });
    expect(remoteSubjectQuery('/investigations?limit=10&node=node-1&binding=node-1%2F0%2F1'))
      .toBe('?node=node-1&binding=node-1%2F0%2F1');
    expect(applyRemoteSubject('/metrics/current?node=node-1&binding=b')).toBe('/metrics/current?node=node-1&binding=b');
  });

  it('keeps fleet and host-coordination calls local', () => {
    setRemoteSubject({ node: 'node-1', binding: 'b' });
    expect(applyRemoteSubject('/capacity/check-remote-job-fit')).toBe('/capacity/check-remote-job-fit');
    expect(applyRemoteSubject('/api/v1/capacity/check-remote-job-fit')).toBe('/api/v1/capacity/check-remote-job-fit');
    expect(remoteSubjectQuery('/api/v1/capacity/check-remote-job-fit')).toBe('');
    expect(remoteSubjectQuery('/capacity/check-remote-job-fit')).toBe('');
    expect(remoteSubjectQuery('/metrics/disk/read-activity')).toBe('?node=node-1&binding=b');
    expect(remoteSubjectQuery('/machines')).toBe('');
    expect(applyRemoteSubject('/health')).toBe('/health');
  });
});
