import { describe, expect, it } from 'vitest';
import { formatCompactAge } from '../../shared/utils/formatters';
import { distinguishMachines, describeMachine, grantLevelFor, readingBinding, machinePresenceTone, sortMachinesForPicker } from './presence';
import type { Machine } from '../../types';

const machine = (overrides: Partial<Machine>): Machine => ({
  id: 'node-1',
  name: 'minimouse',
  os: 'darwin',
  arch: 'amd64',
  online: true,
  heartbeat_fresh: true,
  dispatchable: true,
  status: 'NODE_STATUS_ONLINE',
  ...overrides
});

describe('formatCompactAge', () => {
  it('reads a week of silence as days, not hours', () => {
    // 639479s is a real swarminator heartbeat age. "177h 41m" is arithmetically
    // correct and useless: the reader is judging alarm, not measuring.
    expect(formatCompactAge(639479)).toBe('7d');
  });

  it('keeps short ages precise', () => {
    expect(formatCompactAge(8)).toBe('8s');
    expect(formatCompactAge(125)).toBe('2m');
    expect(formatCompactAge(7200)).toBe('2h');
    expect(formatCompactAge(0)).toBe('<1s');
  });
});

describe('grantLevelFor', () => {
  it('uses the effective grant from discovery', () => {
    expect(grantLevelFor(machine({ grant_level: 'read', scopes: ['*:read'] }))).toBe('read');
    expect(grantLevelFor(machine({ grant_level: 'operate', scopes: ['*:read', '*:write'] }))).toBe('operate');
    expect(grantLevelFor(machine({ grant_level: 'full', scopes: ['*'] }))).toBe('full');
  });

  it('does not imply read access for a node that holds no scopes', () => {
    expect(grantLevelFor(machine({ scopes: ['other:write'] }))).toBe('none');
    expect(grantLevelFor(machine({ scopes: [] }))).toBe('none');
    expect(grantLevelFor(machine({}))).toBe('none');
  });

  it('treats the local machine as its own level', () => {
    expect(grantLevelFor(machine({ id: '', name: 'This machine' }))).toBe('local');
  });
});

describe('describeMachine', () => {
  it('states platform and age for a machine that is answering', () => {
    const presence = describeMachine(machine({ heartbeat_age_seconds: 8, grant_level: 'read', scopes: ['*:read'] }));
    expect(presence.tone).toBe('live');
    expect(presence.meta).toBe('darwin · amd64 · 8s ago');
    expect(presence.platform).toBe('darwin/amd64');
    expect(presence.grantLabel).toBe('read only');
  });

  it('names the readiness fact that failed instead of a generic label', () => {
    const presence = describeMachine(machine({
      dispatchable: false,
      heartbeat_fresh: false,
      heartbeat_age_seconds: 639479,
      readiness: [
        { identity: 'registry_record', passed: true },
        { identity: 'heartbeat_fresh', passed: false },
        { identity: 'channel_held', passed: false }
      ]
    }));
    expect(presence.tone).toBe('unreachable');
    expect(presence.unreachableReason).toBe('not responding');
    expect(presence.meta).toBe('not responding · 7d ago');
  });

  it('distinguishes a node that beats but cannot be dispatched to', () => {
    const presence = describeMachine(machine({
      dispatchable: false,
      heartbeat_fresh: true,
      heartbeat_age_seconds: 3,
      readiness: [
        { identity: 'heartbeat_fresh', passed: true },
        { identity: 'channel_held', passed: false }
      ]
    }));
    // "not responding" would be a lie here: it is responding, and the channel
    // is the thing that is missing.
    expect(presence.unreachableReason).toBe('no open channel');
  });

  it('names the other ways a machine can fail readiness', () => {
    const failing = (identity: string) => describeMachine(machine({
      dispatchable: false,
      readiness: [{ identity, passed: false }]
    })).unreachableReason;
    expect(failing('channel_held')).toBe('no open channel');
    expect(failing('protocol_compatible')).toBe('incompatible agent version');
    expect(failing('registry_record')).toBe('not registered');
    // Undispatchable with every listed fact passing: say the honest generic
    // thing rather than inventing a cause.
    expect(describeMachine(machine({ dispatchable: false, readiness: [{ identity: 'heartbeat_fresh', passed: true }] })).unreachableReason)
      .toBe('not dispatchable');
    expect(describeMachine(machine({ dispatchable: false })).unreachableReason).toBe('not dispatchable');
  });

  it('marks a dispatchable machine with an aged heartbeat as stale, not unreachable', () => {
    const presence = describeMachine(machine({ heartbeat_fresh: false, heartbeat_age_seconds: 90 }));
    expect(presence.tone).toBe('stale');
  });

  it('says "unknown platform" rather than inventing one', () => {
    const presence = describeMachine(machine({ os: undefined, arch: undefined }));
    expect(presence.platform).toBe('unknown platform');
  });

  it('describes the local machine without a grant or an age', () => {
    const presence = describeMachine({ id: '', name: 'This machine', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' });
    expect(presence.tone).toBe('local');
    expect(presence.grantLabel).toBe('');
    expect(presence.meta).toBe('this computer');
  });

  it('never claims an age the API did not send', () => {
    const presence = describeMachine(machine({ heartbeat_age_seconds: undefined }));
    expect(presence.age).toBeUndefined();
    expect(presence.meta).toBe('darwin · amd64');
  });
});

it('attaches a binding only to a current grant on a reachable enrollment', () => {
  const linked = machine({ comparison_binding: 'node-1/8/1', read_access: true, grant_level: 'read' });
  expect(readingBinding(linked)).toBe('node-1/8/1');
  expect(readingBinding({ ...linked, read_access: false })).toBeUndefined();
  expect(readingBinding({ ...linked, grant_level: 'none' })).toBeUndefined();
  expect(readingBinding({ ...linked, status: 'NODE_STATUS_REVOKED' })).toBeUndefined();
  expect(readingBinding({ ...linked, heartbeat_fresh: false })).toBeUndefined();
  expect(readingBinding({ ...linked, dispatchable: false })).toBeUndefined();
});

describe('machinePresenceTone', () => {
  it('lets unreachable outrank a failing poll', () => {
    const presence = describeMachine(machine({ dispatchable: false }));
    // There is no "last reading" to freeze for a channel that never opened.
    expect(machinePresenceTone(presence, true)).toBe('unreachable');
  });

  it('narrows a live machine to stale while the poll is failing', () => {
    expect(machinePresenceTone(describeMachine(machine({})), true)).toBe('stale');
    expect(machinePresenceTone(describeMachine(machine({})), false)).toBe('live');
  });

  it('never calls this computer stale', () => {
    const local = describeMachine({ id: '', name: 'This machine', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' });
    // A failing poll against this computer is the API being down, which the
    // connection banner owns; it is not the machine going quiet.
    expect(machinePresenceTone(local, true)).toBe('local');
  });
});

describe('sortMachinesForPicker', () => {
  it('puts this computer first, then reachable machines, then the rest', () => {
    const ordered = sortMachinesForPicker([
      machine({ id: 'z', name: 'zeta' }),
      machine({ id: 'off', name: 'swarminator', dispatchable: false }),
      machine({ id: '', name: 'This machine' }),
      machine({ id: 'a', name: 'alpha' })
    ]);
    expect(ordered.map(entry => entry.name)).toEqual(['This machine', 'alpha', 'zeta', 'swarminator']);
  });
});

describe('machine display identity', () => {
  it('distinguishes duplicate labels across pages without mutating routing identities', () => {
    const hosts = ['12345678a', '12345678b', 'aabbccddx'].map((id, i) => ({
      id, name: i === 1 ? 'MINI' : 'Mini', dispatchable: false, heartbeat_fresh: false, online: false, status: 'offline',
    }));
    const named = distinguishMachines(hosts);
    expect(named.map(m => m.name)).toEqual(['Mini · 12345678a', 'MINI · 12345678b', 'Mini · aabbccdd']);
    expect(named.map(m => m.id)).toEqual(hosts.map(m => m.id));
    expect(hosts[0]?.name).toBe('Mini');
    expect(distinguishMachines([...hosts].reverse())).toEqual([...named].reverse());
  });
});
