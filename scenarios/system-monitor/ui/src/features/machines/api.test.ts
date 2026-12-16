import { afterEach, describe, expect, it, vi } from 'vitest';
import { applyMachinePermissions, forgetMachine, parseMachineList, renameMachine } from './api';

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

describe('fleet rental terms', () => {
  const machine = { id: 'mini', name: 'Mini', status: 'online', online: true, heartbeat_fresh: true, dispatchable: true };
  const rental = { provider: 'hetzner', region: 'fsn1', currency: 'EUR', monthly_minor: 599, tax_basis: 'pre-tax',
    price_observed_at: '2025-10-31T12:00:00Z', cleanup_due_at: '2025-11-01T12:00:00Z' };
  it('rejects duplicate route identities even with different labels', () => {
    expect(() => parseMachineList([machine, { ...machine, name: 'Other' }])).toThrow('duplicate IDs');
  });
  it('keeps a scheduled deadline only for a managed rental', () => {
    const [managed, linked] = parseMachineList([{ ...machine, rental }, { ...machine, id: 'second', rental: { ...rental, provider: 'adopted-vps' } }]);
    expect(managed?.rental).toEqual(rental);
    expect(linked?.rental?.monthly_minor).toBe(599);
    expect(linked?.rental?.cleanup_due_at).toBeUndefined();
    expect(linked?.rental?.region).toBeUndefined();
  });
  it('preserves DigitalOcean terms only with a verified cleanup deadline', () => {
    const terms = { ...rental, provider: 'digitalocean', region: 'nyc3', currency: 'USD' };
    const [active, incomplete] = parseMachineList([
      { ...machine, rental: terms }, { ...machine, id: 'second', rental: { ...terms, cleanup_due_at: undefined } },
    ]);
    expect(active?.rental).toEqual(terms);
    expect(incomplete?.rental).toBeUndefined();
    expect(incomplete?.rental_unavailable).toBe(true);
    const [unavailable] = parseMachineList([{ ...machine, rental: terms, rental_unavailable: true }]);
    expect(unavailable?.rental_unavailable).toBe(true);
    expect(unavailable?.rental).toBeUndefined();
  });
  it('leaves monitoring usable when cost or deadline evidence is ambiguous', () => {
    for (const change of [{ monthly_minor: 0 }, { monthly_minor: 2.1 }, { currency: '$' }, { cleanup_due_at: 'unknown' },
      { tax_basis: null }, { provider: 'unknown' }, { price_observed_at: '2099-01-01T00:00:00Z' }]) {
      const [row] = parseMachineList([{ ...machine, rental: { ...rental, ...change } }]);
      expect(row?.id).toBe('mini');
      expect(row?.rental).toBeUndefined();
    }
  });
});

describe('machine lifecycle API', () => {
  afterEach(() => { vi.unstubAllGlobals(); });

  it('posts rename, preset permission and confirmed forget payloads', async () => {
    const calls: Array<{ url: string; init?: RequestInit }> = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, init });
      if (url.endsWith('/rename')) {
        return new Response(JSON.stringify({ id: 'mini', name: 'mini-renamed', read_access: true, grant_level: 'read', grant: 'Read only', scopes: ['system-monitor:read'] }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      if (url.endsWith('/permissions')) {
        return new Response(JSON.stringify({ id: 'mini', name: 'mini-renamed', read_access: true, grant_level: 'operate', grant: 'Read and operate', scopes: ['system-monitor:read', 'system-monitor:write'] }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      if (url.endsWith('/forget')) {
        return new Response(JSON.stringify({ id: 'mini', removed: true }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      throw new Error(`unexpected request ${url}`);
    }));

    expect((await renameMachine('mini', 'mini-renamed')).name).toBe('mini-renamed');
    expect((await applyMachinePermissions('mini', { preset: 'operate', confirm: true })).grant_level).toBe('operate');
    expect((await forgetMachine('mini', 'mini-renamed')).removed).toBe(true);

    expect(calls.map(call => call.url.split('/api/v1')[1])).toEqual([
      '/machines/mini/rename',
      '/machines/mini/permissions',
      '/machines/mini/forget',
    ]);
    expect(JSON.parse(String(calls[0]?.init?.body))).toEqual({ name: 'mini-renamed' });
    expect(JSON.parse(String(calls[1]?.init?.body))).toEqual({ preset: 'operate', confirm: true });
    expect(JSON.parse(String(calls[2]?.init?.body))).toEqual({ confirm_name: 'mini-renamed' });
    expect(calls.every(call => call.init?.method === 'POST')).toBe(true);
  });

  it('rejects a malformed machine removal response', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ id: 'mini', removed: 'yes' }), { status: 200, headers: { 'Content-Type': 'application/json' } })));
    await expect(forgetMachine('mini', 'mini')).rejects.toThrow();
  });
});
