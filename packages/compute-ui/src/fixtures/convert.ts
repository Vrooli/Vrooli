import { create } from '@bufbuild/protobuf';
import type { MessageInitShape } from '@bufbuild/protobuf';
import type { Duration, Timestamp } from '@bufbuild/protobuf/wkt';
import { DurationSchema, timestampDate, timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { Computer, FilesPlanSchema, Hardware, Price, Reading } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerSchema, ComputerState, HardwareSchema, PriceSchema, ReadingSchema, Tenure } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Offer, Receipt } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Gate, OfferSchema, ReceiptSchema, Stock } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Money } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import { Basis, MoneySchema, Payer } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import type { Task, TaskSpec } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { NeedBasis, RepeatRule, TaskSchema, TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { Ended, Job, Machine, OfferData, Provider, Repeats, World } from './world.js';
import { DAYS_IN_MONTH, NOW, SETUP, TODAY, ZONE, dateAt, minutesAt } from './world.js';

const GB = 1024 ** 3;

/** Disks under a terabyte are told in round gigabytes, as their makers sell them. */
const inGb = (terabytes: number, whole: number) => terabytes * (whole < 1 ? 1000 : 1024);
export const usd = (amount: number): Money => create(MoneySchema, { currency: 'USD', micros: BigInt(Math.round(amount * 1e6)) });
export const stamp = (minutes: number): Timestamp => timestampFromDate(dateAt(minutes));
export const unstamp = (value: Timestamp): number => minutesAt(timestampDate(value));
export const lasts = (minutes: number): Duration => create(DurationSchema, { seconds: BigInt(Math.round(minutes * 60)) });
export const minutesOf = (value: Duration | undefined): number => Number(value?.seconds ?? 0n) / 60;
export const gb = (value: number): bigint => BigInt(Math.round(value * GB));
export const toGb = (value: bigint): number => Number(value) / GB;

export const providerId = (provider: Provider | undefined): string => provider?.toLowerCase() ?? '';

const hardware = (m: { os?: string; cores: number; mem: number; gpu?: string; vram: number; hw: string; disk?: [number, number] }): Hardware => create(HardwareSchema, {
  os: m.os ?? 'Linux', arch: m.os === 'macOS' ? 'arm64' : 'amd64', cores: m.cores, memoryBytes: gb(m.mem), gpuName: m.gpu ?? '', gpuMemoryBytes: gb(m.vram),
  diskBytes: gb(inGb(m.disk?.[1] ?? 0.2, m.disk?.[1] ?? 0.2)), picture: m.hw,
});

const priceOf = (m: { rate?: number; month?: number; unit?: number }): Price => create(PriceSchema, {
  ...(m.rate === undefined ? {} : { hourly: usd(m.rate) }), ...(m.month === undefined ? {} : { monthly: usd(m.month) }),
  billingUnit: lasts(m.unit ?? 1), observedAt: stamp(NOW - 12),
});

function readingAt(world: World, m: Machine, minute: number, share = 1): Reading {
  const cpu = world.used(m, 'cpu') / m.cores;
  return create(ReadingSchema, {
    at: stamp(minute), cpuPercent: Math.min(100, cpu * 100 * share), memoryUsedBytes: gb(world.used(m, 'mem') * (0.85 + 0.15 * share)),
    ...(m.vram ? { gpuMemoryUsedBytes: gb(world.used(m, 'vram') * (0.8 + 0.2 * share)) } : {}), diskUsedBytes: gb(inGb(m.disk[0], m.disk[1])),
  });
}

/** The last hour, moving gently and ending on what is true now. */
export function historyOf(world: World, m: Machine): Reading[] {
  if (!world.known(m) || (m.start ?? 0) > NOW) return [];
  const seed = [...m.id].reduce((n, letter) => n + letter.charCodeAt(0), 0);
  return Array.from({ length: 61 }, (_, i) => {
    const settle = (60 - i) / 60;
    return readingAt(world, m, NOW - 60 + i, 1 + settle * (0.35 * Math.sin((i + seed) / 5) + 0.18 * Math.sin((i * 2.7 + seed) / 3)));
  });
}

/** Minutes it takes to copy what is on it. */
const copyTakes = (m: Machine): number => Math.max(1, Math.round(m.disk[0] * 40));
/** What becomes of its files when it ends at that moment. A new one hasn't been measured. */
export function filesPlan(world: World, m: Machine | undefined, end: number, copy: boolean): MessageInitShape<typeof FilesPlanSchema> {
  if (!copy) return { what: 'erase' };
  const takes = m ? copyTakes(m) : 0;
  const late = m !== undefined && end - takes < NOW;
  const keeper = world.machine(world.watcher);
  return {
    what: 'copy', folders: ['~/Files'], leftOut: ['programs', 'databases'], place: world.here?.name ?? '', keptFor: lasts(30 * 1440),
    ...(m ? { bytes: gb(m.disk[0] * 1024 * 0.07), measuredAt: stamp(NOW - 3), takes: lasts(takes), startsAt: stamp(Math.max(NOW, end - takes)) } : {}),
    ...(late ? { risk: 'too_late', enoughUntil: stamp(NOW + takes + 15) } : {}),
    whileOff: keeper ? { where: 'watcher', place: keeper.name } : { where: 'lost' },
  };
}

export function toComputer(world: World, m: Machine): Computer {
  const rented = m.kind !== 'own';
  const planned = (m.start ?? 0) > NOW;
  const state = m.state === 'ended' ? ComputerState.ENDED : planned ? ComputerState.PLANNED
    : m.state === 'new' ? ComputerState.STARTING
      : m.state === 'returning' ? ComputerState.RETURNING
        : m.state === 'ending' ? ComputerState.ENDING
          : m.state === 'parking' ? ComputerState.PARKING
            : m.state === 'parked' ? ComputerState.PARKED
              : m.state === 'stuck' ? ComputerState.STILL_CHARGING
                : m.state === 'failed' ? ComputerState.NEVER_STARTED
                  : m.state === 'away' ? ComputerState.NOT_ANSWERING
                    : m.going ? ComputerState.LEAVING : ComputerState.ON;
  const known = world.known(m) && !planned;
  const list = world.at(m.id);
  const like = world.machine(m.like ?? '');
  const hour = m.kind === 'hour';
  const row = world.ledger().rows.find(r => r.id === m.id);
  return create(ComputerSchema, {
    id: m.id, name: m.name, tenure: !rented ? Tenure.OWNED : m.found ? Tenure.FOUND : hour ? Tenure.UNTIL : Tenure.KEPT, state,
    hardware: hardware(m), thisComputer: m.here === true, nodeId: m.bare ? '' : `node-${m.id}`, grantLevel: m.bare ? 'none' : m.readOnly || m.ownLimit === 'look-only' ? 'read' : m.ownLimit === 'operate' ? 'operate' : 'full', ownLimit: m.ownLimit ?? '',
    ...(m.bare || planned || m.state === 'new' || m.state === 'failed' ? {} : { lastSeenAt: stamp(m.state === 'away' ? m.lost ?? NOW : NOW) }),
    ...(known ? { reading: readingAt(world, m, NOW) } : {}),
    ...(rented ? {
      rental: {
        rentalId: `rental-${m.id}`, providerId: providerId(m.provider), providerName: m.provider ?? '', region: 'eu-central', payer: Payer.OWN_ACCOUNT,
        price: priceOf({ ...(m.rate === undefined ? {} : { rate: m.rate }), ...(m.month === undefined ? {} : { month: m.month }), ...(m.unit === undefined ? {} : { unit: m.unit }) }),
        startsAt: stamp(m.start ?? 0), ...(planned ? {} : { startedAt: stamp(m.start ?? 0) }),
        ...(hour ? { endsAt: stamp(m.end ?? 0), latestEndAt: stamp(m.last ?? m.end ?? 0), endsWhenTasksFinish: m.done === true, soFar: usd(world.spent(m)), atMost: usd(world.most(m)) } : { nextBillAt: stamp((DAYS_IN_MONTH - TODAY + 1) * 1440) }),
        monthSoFar: usd(hour ? world.spent(m) : row?.soFar ?? 0), providerUrl: `https://${providerId(m.provider)}.example/servers/${m.id}`, watched: world.watcher !== '', ...(hour ? { files: filesPlan(world, m, m.last ?? m.end ?? NOW, m.erases !== true) } : {}),
      },
    } : {}),
    ...(m.state === 'stuck' ? { stillCharging: { since: stamp(NOW - 4), lastTryAt: stamp(NOW - 1), nextTryAt: stamp(NOW), tries: 4, remaining: ['server'] } } : {}),
    ...(m.going ? { leaving: { how: m.going.how, waitsFor: world.running(m).filter(j => !j.always).map(j => j.name), aboutAt: stamp(Math.max(NOW, ...world.running(m).filter(j => !j.always).map(j => world.end(j)))) } } : {}),
    tasks: (world.servesTasks ? list : []).map(j => ({
      id: j.id, title: j.name, state: j.always ? 'always_on' : world.live(j) ? 'running' : 'planned', startsAt: stamp(j.start), ...(j.always ? {} : { endsAt: stamp(world.end(j)) }),
      alwaysOn: j.always === true, repeat: j.repeats, whoKind: j.who === 'You' ? 'person' : 'agent', whoName: j.who === 'You' ? '' : j.who,
    })),
    tasksKnown: world.servesTasks, ...(m.idle && !list.length ? { idleDays: m.idle } : {}),
    preferences: { neverSuggest: m.neverSuggest === true, neverRunTasks: m.neverRun === true, agentsAllowed: m.agentsBarred !== true },
    hasSystemMonitor: m.sm === true, isWatcher: world.watcher === m.id, ...(m.bare !== true ? { screenDeviceId: m.id, screenUrl: `https://device-control.example/devices/${m.id}` } : {}),
    ...(m.sm ? { systemMonitorUrl: `https://system-monitor.example/?computer=${m.id}` } : {}),
    ...(m.settingUp ? { setup: { what: m.settingUp, state: m.waitsForYou ? 'needs_you' : 'working', startedAt: stamp(NOW), openUrl: m.waitsForYou ? 'https://bridge.example/set-up' : '' } } : {}),
    ...(like ? { looksLike: { computerId: like.id, name: like.name, lastSeenAt: stamp(like.lost ?? NOW) } } : {}),
  });
}

export const gateOf = (world: World, provider: Provider | undefined): Gate => {
  if (!provider) return Gate.UNSPECIFIED;
  switch (world.gate(provider)) {
    case 'join': return Gate.NOT_CONNECTED;
    case 'key': return Gate.KEY_REFUSED;
    case 'look': return Gate.LOOK_ONLY;
    default: return world.limit === undefined ? Gate.NO_LIMIT_SET : Gate.UNSPECIFIED;
  }
};

export function toOffer(world: World, o: OfferData, minutes: number): Offer {
  return create(OfferSchema, {
    id: o.id, providerId: providerId(o.provider), providerName: o.provider, region: 'eu-central', regionName: 'Europe', size: o.id, name: o.name,
    hardware: hardware({ ...o, os: 'Linux' }), price: priceOf(o), stock: world.soldOut.has(o.id) ? Stock.SOLD_OUT : Stock.AVAILABLE, stockCheckedAt: stamp(NOW - 2),
    gate: gateOf(world, o.provider), about: usd(world.usual(o, minutes)), atMost: usd(world.mostFor(o, minutes)), usuallyReadyIn: lasts(SETUP),
  });
}

const RULES: Record<Exclude<Repeats, ''>, RepeatRule> = { daily: RepeatRule.DAILY, weekdays: RepeatRule.WEEKDAYS, weekly: RepeatRule.WEEKLY };
export const repeatsOf = (rule: RepeatRule | undefined): Repeats =>
  rule === RepeatRule.DAILY ? 'daily' : rule === RepeatRule.WEEKDAYS ? 'weekdays' : rule === RepeatRule.WEEKLY ? 'weekly' : '';

export function toTask(world: World, j: Job): Task {
  const m = world.machine(j.on);
  const live = world.live(j);
  const away = m?.state === 'away';
  const failed = j.over === 'failed';
  const state = failed ? TaskState.FAILED : j.over === 'stopped' ? TaskState.STOPPED : j.over ? TaskState.DONE
    : j.kept === 'here' ? TaskState.WAITING_FOR_COMPUTER : j.ask ? TaskState.WAITING_FOR_ANSWER : !j.on && j.rents && !j.rents.needsYes ? TaskState.PLANNED : !j.on ? TaskState.NEEDS_COMPUTER : j.always ? TaskState.ALWAYS_ON : live ? TaskState.RUNNING : TaskState.PLANNED;
  return create(TaskSchema, {
    id: j.id,
    spec: {
      title: j.name, kindId: j.kindId, alwaysOn: j.always === true, ...(j.command ? { command: { argv: j.command } } : {}),
      need: { cores: j.cpu, memoryBytes: gb(j.mem), gpuMemoryBytes: gb(j.vram), ...(j.always ? {} : { expected: lasts(j.dur) }), basis: NeedBasis.LAST_RUNS, runs: 0 },
      ...(j.repeats ? { repeat: { rule: RULES[j.repeats], timeZone: ZONE, skipped: j.skipped.map(stamp) } } : {}),
      files: { sendPath: j.takes ?? '', returnPath: j.gives ?? '', state: j.over === 'done' ? 'home' : live ? 'sent' : 'none', place: world.here?.name ?? '' },
    },
    who: j.who === 'You' ? { kind: 'person', id: 'me', name: '' } : { kind: 'agent', id: j.who.toLowerCase(), name: j.who },
    computerId: j.on, computerName: m?.name ?? '', state, holdDetail: j.why ?? '', hold: j.kept ? 'permission' : j.rents?.needsYes && !j.over ? 'needs_yes' : state === TaskState.PLANNED ? 'not_due' : '', stale: away,
    observedAt: stamp(away ? m.lost ?? NOW : NOW), ...(j.on || j.rents ? { startsAt: stamp(j.start) } : {}),
    ...(live || j.over ? { startedAt: stamp(j.start) } : {}), ...(j.on && !j.always ? { endsAt: stamp(j.long ? m?.last ?? world.end(j) : world.end(j)) } : {}),
    ...(j.over ? { finishedAt: stamp(j.finished ?? j.start + j.dur) } : {}), ...(live && !j.always && !j.long ? { progress: Math.min(0.98, (NOW - j.start) / j.dur) } : {}),
    ...(j.long ? { timeLeft: lasts((m?.last ?? NOW + 40) - NOW) } : {}),
    ...(failed ? { failure: { kind: 'out_of_gpu_memory', peakBytes: gb(j.vram), saved: '1,100 photos' }, suggested: { cores: j.cpu, memoryBytes: gb(j.mem), gpuMemoryBytes: gb(Math.ceil((j.vram * 1.5) / 8) * 8), basis: NeedBasis.MEASURED } } : {}),
    ...(j.over === 'done' ? { measured: { cores: j.cpu - 1, memoryBytes: gb(j.mem - 2), gpuMemoryBytes: gb(Math.max(0, j.vram - 2)), basis: NeedBasis.MEASURED } } : {}),
    nextRounds: world.rounds(j).map(stamp), operationId: j.ask ? `ask-${j.id}` : '', pastRuns: j.repeats ? 12 : 0, createdAt: stamp(-600),
  });
}

/** What a plan asks for, out of its contract. */
export const askedFrom = (spec: TaskSpec | undefined, who: string) => ({
  cpu: spec?.need?.cores ?? 1, mem: toGb(spec?.need?.memoryBytes ?? 0n), vram: toGb(spec?.need?.gpuMemoryBytes ?? 0n), dur: minutesOf(spec?.need?.expected) || 60,
  always: spec?.alwaysOn === true, repeats: spec?.alwaysOn ? '' as const : repeatsOf(spec?.repeat?.rule), who,
});

export function toReceipt(world: World, e: Ended): Receipt {
  return create(ReceiptSchema, {
    rentalId: e.id, computerName: e.machine.name, providerName: e.machine.provider ?? '', hardware: hardware(e.machine),
    ...(e.start === undefined ? {} : { startedAt: stamp(e.start) }), endedAt: stamp(e.at), cost: usd(e.cost), ...(e.most ? { atMost: usd(e.most) } : {}), basis: Basis.OUR_COUNT,
    gone: [{ kind: 'server', providerResourceId: `srv-${e.id}`, confirmedGoneAt: stamp(e.gone), confirmedBy: 'this_computer' }], reallyGone: true,
    files: e.copied ? { state: 'copied', place: world.here?.name ?? '', bytes: gb(6.2), keptUntil: stamp(e.at + DAYS_IN_MONTH * 1440), disks: e.disk ? [{ kind: 'disk', id: 'disk-1', name: e.disk.name, monthly: usd(e.disk.month) }, { kind: 'address', id: 'address-1', name: '203.0.113.9' }] : [] } : { state: 'erased' },
    taskTitles: e.tasks, endedBy: e.id.startsWith('e') ? 'tasks_done' : 'person', canBringBack: e.back === undefined || world.machine(e.back) === undefined,
  });
}
