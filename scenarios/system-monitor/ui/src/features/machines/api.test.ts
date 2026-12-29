import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchScenarioLink, parseMachineList } from './api';

describe('parseMachineList', () => {
  it('preserves machine capabilities and optional readiness details', () => {
    expect(parseMachineList([{
      id: 'node-a',
      name: 'Node A',
      os: 'linux',
      arch: 'amd64',
      online: true,
      heartbeat_fresh: true,
      heartbeat_age_seconds: 2,
      dispatchable: true,
      status: 'ready',
      grant: 'read',
      scopes: ['system:read'],
      readiness: [{ identity: 'api', passed: true, detail: 'healthy', recovery_action: 'retry' }],
    }])).toEqual([{
      id: 'node-a', name: 'Node A', os: 'linux', arch: 'amd64', online: true,
      heartbeat_fresh: true, heartbeat_age_seconds: 2, dispatchable: true,
      status: 'ready', grant: 'read', scopes: ['system:read'],
      readiness: [{ identity: 'api', passed: true, detail: 'healthy', recovery_action: 'retry' }],
    }]);
  });

  it('rejects malformed machine inventory instead of exposing unvalidated fields', () => {
    expect(() => parseMachineList({ machines: [] })).toThrow('machines response must be an array');
    expect(() => parseMachineList([{ id: 'node-a' }])).toThrow('machine.name must be a string');
  });

  it('parses the local bridge enrollment without creating a second route identity', () => {
    const [local] = parseMachineList([{
      id: '', name: 'This machine', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local',
      read_access: true,
      bridge: {
        id: 'control', name: 'swarminator', online: true, heartbeat_fresh: true, heartbeat_age_seconds: 2,
        dispatchable: true, status: 'NODE_STATUS_ONLINE', read_access: false, grant_level: 'none',
        scopes: ['vrooli-bridge:write'], readiness: [{ identity: 'heartbeat_fresh', passed: true }],
      },
    }]);
    expect(local?.id).toBe('');
    expect(local?.read_access).toBe(true);
    expect(local?.bridge).toMatchObject({ id: 'control', name: 'swarminator', read_access: false, grant_level: 'none' });
    expect(() => parseMachineList([{ id: '', name: 'This machine', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local', bridge: { id: 'x' } }]))
      .toThrow(TypeError);
  });
});

it('refuses two machines with the same id, whatever they are called', () => {
  const machine = { id: 'mini', name: 'Mini', status: 'online', online: true, heartbeat_fresh: true, dispatchable: true };
  expect(() => parseMachineList([machine, { ...machine, name: 'Other' }])).toThrow('duplicate IDs');
});

describe('where another app runs', () => {
  afterEach(() => { vi.unstubAllGlobals(); });
  const answer = (body: unknown) => { vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(Response.json(body)))); };

  it('gives its address', async () => {
    answer({ url: 'http://127.0.0.1:4000' });
    await expect(fetchScenarioLink('compute-manager')).resolves.toBe('http://127.0.0.1:4000');
  });

  it('gives none, not a broken link, when the app has no address', async () => {
    answer({ available: false });
    await expect(fetchScenarioLink('compute-manager')).resolves.toBe('');
  });
});
