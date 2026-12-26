/**
 * Words and units for the Capacity page. The engine's figures arrive already
 * computed; this module only names them for a person reading on a phone.
 */
import { formatBytes, formatDurationSeconds } from '../../shared/utils/formatters';
import type { CapacityClaim, CapacityConsumer, DeferredJob, PoolUsage } from './types';

export type PoolKind = 'vram' | 'ram' | 'cpu' | 'other';

const MILLI_PER_CORE = 1000;

export function toNumber(value: bigint | number | undefined | null): number {
  if (value === undefined || value === null) return 0;
  const n = Number(value);
  return Number.isFinite(n) ? n : 0;
}

/** The pool a pool name or resource kind refers to. */
export function poolKind(nameOrKind: string): PoolKind {
  if (nameOrKind === 'cpu' || nameOrKind.startsWith('cpu:')) return 'cpu';
  if (nameOrKind === 'ram' || nameOrKind.startsWith('ram:')) return 'ram';
  if (nameOrKind === 'vram' || nameOrKind.startsWith('vram:')) return 'vram';
  return 'other';
}

/** GPU index named by a pool such as "vram:index-0"; undefined otherwise. */
export function poolGpuIndex(pool: string): number | undefined {
  const match = /^vram:index-(\d+)$/.exec(pool);
  return match?.[1] === undefined ? undefined : Number(match[1]);
}

/** Short pool name for tabs and rows: "GPU 0", "Memory", "CPU". */
export function poolShortLabel(pool: string, gpuIndex?: number): string {
  switch (poolKind(pool)) {
    case 'cpu':
      return 'CPU';
    case 'ram':
      return 'Memory';
    case 'vram': {
      const index = gpuIndex ?? poolGpuIndex(pool);
      return index === undefined ? 'GPU' : `GPU ${String(index)}`;
    }
    default:
      return pool || 'Unknown pool';
  }
}

/**
 * A pool's own name, distinct when a machine has several pools of one kind:
 * "GPU 0", "CPU numa0", "Memory slot 1", or "Memory" for the common single pool.
 */
export function poolSublabel(pool: PoolUsage): string {
  const kind = poolKind(pool.resourceKind || pool.pool);
  if (kind === 'cpu') {
    const suffix = pool.pool.replace(/^cpu[:-]?/i, '');
    return suffix && suffix !== pool.pool ? `CPU ${suffix}` : 'CPU';
  }
  if (kind === 'ram') {
    const suffix = pool.pool.replace(/^ram[:-]?/i, '');
    return suffix && suffix !== pool.pool ? `Memory ${suffix}` : 'Memory';
  }
  if (kind === 'vram') {
    const index = pool.gpuIndex ?? poolGpuIndex(pool.pool);
    return index === undefined ? 'GPU' : `GPU ${String(index)}`;
  }
  return pool.pool || 'Unknown pool';
}

/** A pool's title with its unit, "GPU 0 memory", "CPU", or "Memory". */
export function poolTitle(pool: PoolUsage): string {
  return poolKind(pool.resourceKind || pool.pool) === 'vram' ? `${poolSublabel(pool)} memory` : poolSublabel(pool);
}

/** An amount in the pool's unit: bytes for memory pools, millicores for CPU. */
export function formatPoolAmount(pool: string, amount: bigint | number | undefined): string {
  const value = Math.max(0, toNumber(amount));
  if (poolKind(pool) === 'cpu') {
    const cores = value / MILLI_PER_CORE;
    return `${cores.toFixed(cores >= 10 ? 0 : 1)} cores`;
  }
  return value === 0 ? '0 B' : formatBytes(value);
}

export function formatAmountBytes(amount: bigint | number | undefined): string {
  return formatPoolAmount('ram', amount);
}

/** Order pools as the page reads them: GPUs first, then memory, then CPU. */
export function orderPools(pools: PoolUsage[]): PoolUsage[] {
  const rank = (pool: PoolUsage) => ({ vram: 0, ram: 1, cpu: 2, other: 3 })[poolKind(pool.resourceKind || pool.pool)];
  return [...pools].sort((a, b) => rank(a) - rank(b) || (a.gpuIndex ?? 0) - (b.gpuIndex ?? 0) || a.pool.localeCompare(b.pool));
}

export function percentOf(part: number, total: number): number {
  if (!(total > 0) || !Number.isFinite(part)) return 0;
  return Math.min(100, Math.max(0, (part / total) * 100));
}

export function parseInstant(value: string): Date | null {
  if (!value) return null;
  const at = new Date(value);
  return Number.isNaN(at.getTime()) ? null : at;
}

/**
 * The machine's clock: its zone and UTC offset when the usage record was read.
 * The week grid, forecast hours and quiet hours are the machine's local time,
 * so every time on the page is shown on this clock, not the phone's.
 */
export interface HostClock {
  zone: string;
  offsetSeconds: number;
}

export function hostClockOf(usage: { zone: string; utcOffsetSeconds: number } | null): HostClock | undefined {
  return usage ? { zone: usage.zone, offsetSeconds: usage.utcOffsetSeconds } : undefined;
}

const localWeekdayClock = new Intl.DateTimeFormat(undefined, { weekday: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const localClock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
// A host time is formatted by shifting the instant by the host offset and
// reading it in UTC: a fixed offset needs no zone database.
const shiftedWeekdayClock = new Intl.DateTimeFormat(undefined, { weekday: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' });
const shiftedClock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' });

const localDateClock = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const shiftedDateClock = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'UTC' });

const shifted = (at: Date, clock: HostClock) => new Date(at.getTime() + clock.offsetSeconds * 1000);

// A weekday names one instant only within the six days either side of now;
// further away it repeats, so the date is shown instead.
const WEEKDAY_NAMES_IT_MS = 6 * 24 * 60 * 60 * 1000;

/** The weekday (Sunday 0) and hour of an instant on the host clock, or the reader's when there is none. */
export function hostTime(at: Date, clock?: HostClock): { weekday: number; hour: number } {
  if (!clock) return { weekday: at.getDay(), hour: at.getHours() };
  const there = shifted(at, clock);
  return { weekday: there.getUTCDay(), hour: there.getUTCHours() };
}

/**
 * "Thu 22:00" on the host clock (the reader's without one), or "5 Nov, 22:00"
 * when the instant is more than six days from now; "" when it is absent.
 */
export function formatWhen(value: string | number | Date, clock?: HostClock, now: Date = new Date()): string {
  const at = typeof value === 'number' ? new Date(value) : value instanceof Date ? value : parseInstant(value);
  if (!at || Number.isNaN(at.getTime())) return '';
  if (Math.abs(at.getTime() - now.getTime()) > WEEKDAY_NAMES_IT_MS) {
    return clock ? shiftedDateClock.format(shifted(at, clock)) : localDateClock.format(at);
  }
  return clock ? shiftedWeekdayClock.format(shifted(at, clock)) : localWeekdayClock.format(at);
}

/** "22:00" on the host clock (the reader's without one); "" when the instant is absent. */
export function formatClock(value: string | Date | number, clock?: HostClock): string {
  const at = typeof value === 'string' ? parseInstant(value) : typeof value === 'number' ? new Date(value) : value;
  if (!at || Number.isNaN(at.getTime())) return '';
  return clock ? shiftedClock.format(shifted(at, clock)) : localClock.format(at);
}

/** "UTC−5", "UTC+5:30", "UTC". */
export function formatUtcOffset(seconds: number): string {
  if (seconds === 0) return 'UTC';
  const minutes = Math.round(Math.abs(seconds) / 60);
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return `UTC${seconds < 0 ? '\u2212' : '+'}${String(hours)}${rest ? `:${String(rest).padStart(2, '0')}` : ''}`;
}

/**
 * One sentence saying the page's times are the machine's when the reader's
 * clock differs from it at the moment of the reading; "" when they agree.
 */
export function hostClockNote(clock: HostClock | undefined, at: Date): string {
  if (!clock) return '';
  const readerOffsetSeconds = -at.getTimezoneOffset() * 60;
  if (readerOffsetSeconds === clock.offsetSeconds) return '';
  const offset = formatUtcOffset(clock.offsetSeconds);
  const named = /^[A-Za-z]{2,6}$/.test(clock.zone) && clock.zone !== offset ? ` (${clock.zone})` : '';
  return `Times are the machine's local time, ${offset}${named}.`;
}

export function formatRunTime(seconds: number): string {
  return Number.isFinite(seconds) && seconds > 0 ? formatDurationSeconds(seconds) : 'unknown';
}

/** Quiet hours as the policy states them, "HH:MM-HH:MM", parsed to hours. */
export interface QuietWindow {
  label: string;
  startHour: number;
  endHour: number;
}

export function parseQuietHours(raw: string): QuietWindow | null {
  const match = /^\s*(\d{1,2}):(\d{2})\s*-\s*(\d{1,2}):(\d{2})\s*$/.exec(raw);
  if (!match) return null;
  const [, sh = '', sm = '', eh = '', em = ''] = match;
  const start = Number(sh) + Number(sm) / 60;
  const end = Number(eh) + Number(em) / 60;
  if (start === end || start >= 24 || end >= 24) return null;
  return { label: `${sh.padStart(2, '0')}:${sm}–${eh.padStart(2, '0')}:${em}`, startHour: start, endHour: end };
}

/** Whether a clock hour (its whole hour) sits inside the quiet window. */
export function inQuietWindow(window: QuietWindow, hour: number): boolean {
  const { startHour, endHour } = window;
  return startHour < endHour ? hour >= startHour && hour < endHour : hour >= startHour || hour < endHour;
}

/** What holds a deferred job back, in words. */
export const HOLD_LABEL: Record<string, string> = {
  notDue: 'Not due yet',
  downtime: 'Waiting out planned downtime',
  busyAhead: 'Waiting for a quiet stretch',
  noRoom: 'Waiting for room',
  error: 'Could not ask whether it may start',
};

export function holdLabel(hold: string, state: string): string {
  if (hold) return HOLD_LABEL[hold] ?? `Held: ${hold}`;
  return state === 'queued' ? 'Not checked yet; the queue asks on its next pass' : 'Waiting for its next check';
}

/** Why admission refused a request, in words. */
export const DENIAL_REASON: Record<string, string> = {
  pressured: 'the host was already stalling on memory',
  insufficient: 'it did not fit',
  unsensed: 'the host could not be read',
  unsized: 'the request named no size',
};

export function denialReason(reason: string): string {
  return DENIAL_REASON[reason] ?? reason;
}

/** How a claim's amount was decided, in words. */
export const BASIS_LABEL: Record<string, string> = {
  measured: 'Measured',
  sourced: 'Declared',
  assumed: 'Assumed',
  unknown: 'Unknown',
};

export const TIER_LABEL: Record<string, string> = {
  interactive: 'Interactive',
  service: 'Service',
  batch: 'Batch',
};

/** The basis badge for a claim: "Measured", "Measured in part", "Declared", "Not sized". */
export function basisLabel(basis: string, partial: boolean): string {
  if (!basis) return 'Not sized';
  if (basis === 'measured' && partial) return 'Measured in part';
  return BASIS_LABEL[basis] ?? basis;
}

export function tierLabel(tier: string): string {
  return TIER_LABEL[tier] ?? (tier || 'No tier');
}

/** Six steps of one hue for the heat map; "none" is an hour with no history (never zero). */
export function heatLevel(pct: number): string {
  if (!Number.isFinite(pct) || pct < 0) return 'none';
  if (pct === 0) return '0';
  return String(1 + Math.min(4, Math.floor(pct / 20)));
}

/** What a deferred job needs while it runs: "9.00 GiB GPU memory · 16.0 GiB memory · 2.0 cores". */
export function describeNeeds(job: DeferredJob): string {
  if (job.selfAdmits) return 'sizes itself (the queue only decides when it starts)';
  const demand = job.demand;
  const parts: string[] = [];
  if (demand && toNumber(demand.vramBytes) > 0) parts.push(`${formatAmountBytes(demand.vramBytes)} GPU memory`);
  if (demand && toNumber(demand.ramBytes) > 0) parts.push(`${formatAmountBytes(demand.ramBytes)} memory`);
  if (demand && toNumber(demand.cpuMilli) > 0) parts.push(`${(toNumber(demand.cpuMilli) / MILLI_PER_CORE).toFixed(1)} cores`);
  return parts.length > 0 ? parts.join(' · ') : 'no size given';
}

/** What is off about a claim, if anything: the evidence says it needs more than it holds. */
export function claimConcern(claim: CapacityClaim): string | null {
  const amount = toNumber(claim.amountBytes);
  const declared = claim.declaredBytes;
  const sized = claim.sizedBytes;
  if (declared !== undefined && sized !== undefined && toNumber(sized) > toNumber(declared)) {
    return `Under-declared: evidence sizes it at ${formatAmountBytes(sized)}, its owner declared ${formatAmountBytes(declared)}`;
  }
  const peak = toNumber(claim.observedPeakBytes);
  if (amount > 0 && peak > amount) {
    return `Used more than reserved: peak seen ${formatAmountBytes(peak)} against ${formatAmountBytes(amount)} reserved`;
  }
  return null;
}

const CLAIM_IDLE_WORDS: Record<string, string> = {
  active: 'in use',
  warm_idle: 'idle, still protected',
  cold_idle: 'idle, can be reclaimed',
};

/** What an app or job has asked Vega to keep free, in plain words. */
export function claimPurposeLabel(claim: CapacityClaim): string {
  const tier = tierLabel(claim.priorityTier);
  if (claim.protected) return `${tier} · kept while active`;
  if (claim.yieldWhenIdle) return `${tier} · gives way when idle`;
  return tier;
}

/** What the owner is doing now, without exposing internal state names. */
export function claimStateLabel(claim: CapacityClaim): string {
  return CLAIM_IDLE_WORDS[claim.idleReclaimState] ?? (claim.activityState || 'no activity reported');
}

/** Current accounted-for percentage of a pool, or null when it could not be read. */
export function poolNowPct(pool: PoolUsage): number | null {
  if (!pool.now) return null;
  const total = toNumber(pool.total);
  return total > 0 ? percentOf(toNumber(pool.now.used), total) : null;
}

export interface WeekWindowInsight {
  start: number;
  pct: number;
  label: string;
}

/**
 * Quietest and busiest six-hour windows in a pool's recorded week, on the
 * machine's local clock. Returns null until there is enough history.
 */
export function poolWeekWindows(pool: PoolUsage): { quiet: WeekWindowInsight; busy: WeekWindowInsight } | null {
  const pad = (hour: number) => String(hour).padStart(2, '0');
  const hourly = Array.from({ length: 24 }, (_, hour) => {
    const values = pool.week.map(day => day.firmPct[hour] ?? -1).filter(pct => pct >= 0);
    return values.length > 0 ? values.reduce((total, pct) => total + pct, 0) / values.length : null;
  });
  let quiet: { start: number; pct: number } | null = null;
  let busy: { start: number; pct: number } | null = null;
  for (let start = 0; start < 24; start += 1) {
    const window = Array.from({ length: 6 }, (_, offset) => hourly[(start + offset) % 24]).filter((pct): pct is number => pct !== null);
    if (window.length < 4) continue;
    const pct = window.reduce((total, value) => total + value, 0) / window.length;
    if (!quiet || pct < quiet.pct) quiet = { start, pct };
    if (!busy || pct > busy.pct) busy = { start, pct };
  }
  if (!quiet || !busy) return null;
  const describe = (window: { start: number; pct: number }): WeekWindowInsight => ({
    ...window,
    label: `${pad(window.start)}:00–${pad((window.start + 6) % 24)}:00`,
  });
  return { quiet: describe(quiet), busy: describe(busy) };
}

export interface ForecastRoomInsight {
  hour: string;
  room: number;
}

export function bestForecastRoom(pool: PoolUsage): ForecastRoomInsight | null {
  let best: ForecastRoomInsight | null = null;
  for (const hour of pool.ahead) {
    if (!hour.known) continue;
    const room = toNumber(hour.room);
    if (!best || room > best.room) best = { hour: hour.hour, room };
  }
  return best;
}

export function lowestForecastRoom(pool: PoolUsage): ForecastRoomInsight | null {
  let lowest: ForecastRoomInsight | null = null;
  for (const hour of pool.ahead) {
    if (!hour.known) continue;
    const room = toNumber(hour.room);
    if (!lowest || room < lowest.room) lowest = { hour: hour.hour, room };
  }
  return lowest;
}

/** What a figure the host did not expose reads as: the engine marks it -1, and it is never shown as zero. */
export const NOT_READ = 'not read';

const isUnread = (value: bigint | number): boolean => toNumber(value) < 0;

export function formatConsumerBytes(amount: bigint | number): string {
  return isUnread(amount) ? NOT_READ : formatAmountBytes(amount);
}

export function formatConsumerCores(millis: bigint | number): string {
  if (isUnread(millis)) return NOT_READ;
  const value = toNumber(millis);
  if (value === 1000) return '1 core';
  return (value / MILLI_PER_CORE).toFixed(value % 10 ? 3 : value % 100 ? 2 : 1) + ' cores';
}

export function formatConsumerTasks(tasks: bigint | number): string {
  return isUnread(tasks) ? NOT_READ : String(toNumber(tasks));
}

/** A unit as people name it: its kind and stable name, "scenario:system-monitor". */
export function consumerName(consumer: CapacityConsumer): string {
  return `${consumer.kind}:${consumer.name}`;
}

const INSTANCE_CHARACTERS = 8;

/** The names that more than one unit in the list carries; only those need their instance to be told apart. */
export function sharedConsumerNames(consumers: CapacityConsumer[]): Set<string> {
  const seen = new Set<string>();
  const shared = new Set<string>();
  for (const consumer of consumers) {
    const name = consumerName(consumer);
    if (seen.has(name)) shared.add(name);
    seen.add(name);
  }
  return shared;
}

/** The unit's name, with the first characters of its instance when the name alone is ambiguous. */
export function consumerLabel(consumer: CapacityConsumer, shared: Set<string>): string {
  const name = consumerName(consumer);
  return shared.has(name) && consumer.instance ? `${name} (${consumer.instance.slice(0, INSTANCE_CHARACTERS)})` : name;
}

const RESERVED_ORDER: Array<[kind: string, noun: string]> = [['vram', 'GPU memory'], ['ram', 'memory'], ['cpu', '']];

/** What a unit's claims reserve, "reserves 8.00 GiB GPU memory · 2.0 cores", or "no claim". */
export function describeReserved(consumer: CapacityConsumer): string {
  if (consumer.claims === 0) return 'no claim';
  const parts = RESERVED_ORDER.flatMap(([kind, noun]) => {
    const amount = consumer.claimed[kind];
    return amount === undefined ? [] : [`${formatPoolAmount(kind, amount)}${noun ? ` ${noun}` : ''}`];
  });
  return parts.length > 0 ? `reserves ${parts.join(' · ')}` : `${String(consumer.claims)} ${consumer.claims === 1 ? 'claim' : 'claims'}`;
}
