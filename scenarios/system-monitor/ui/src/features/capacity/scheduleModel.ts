/**
 * Plan jobs are a browser-local draft. This module owns their shape, the
 * forecast preview used to place them on the timeline, and the agent prompt
 * that turns the draft into real `vrooli capacity defer` submissions. Nothing
 * here claims capacity, reserves time or runs work.
 */
import type { HostClock } from './capacityFormat';
import { formatClock, formatWhen, parseInstant, poolKind, toNumber } from './capacityFormat';
import type { CapacityOverview, PoolUsage } from './types';
import type { checkJobFit } from './api';

export type JobFitResult = Awaited<ReturnType<typeof checkJobFit>>;

export type JobTier = 'batch' | 'service' | 'interactive';
export type JobTiming = 'opening' | 'after';
export type RepeatRule = 'once' | 'daily' | 'weekdays' | 'weekly';

export const HOUR_MS = 3_600_000;
export const TIMELINE_PAST_HOURS = 5;
export const TIMELINE_AHEAD_HOURS = 24;
export const TIMELINE_TOTAL_SLOTS = TIMELINE_PAST_HOURS + TIMELINE_AHEAD_HOURS;

export const PLAN_STORAGE_KEY = 'vega.plan.schedule.v1';

export interface PlanJob {
  id: string;
  name: string;
  command: string;
  cpuCores: string;
  ramGib: string;
  gpuIndex?: number;
  vramGib: string;
  durationMinutes: string;
  timing: JobTiming;
  after: string;
  repeat: RepeatRule;
  owner: string;
  tier: JobTier;
  series: string;
  noReclaim: boolean;
  deadline: string;
  workdir: string;
  env: string;
}

export interface JobDemand {
  cpuMillis: number;
  memoryMib: number;
  durationMinutes: number;
  gpuIndex?: number;
  gpuMemoryMib?: number;
}

export interface JobIssue {
  field: 'name' | 'cpuCores' | 'ramGib' | 'gpuIndex' | 'vramGib' | 'durationMinutes' | 'after' | 'deadline' | 'env';
  message: string;
}

export type JobFitState =
  | { status: 'idle' }
  | { status: 'pending' }
  | { status: 'ready'; result: JobFitResult }
  | { status: 'error'; message: string };

export type ForecastStatus = 'room' | 'tight' | 'unknown' | 'no-opening' | 'conflict' | 'invalid';
export type NowStatus = 'fits' | 'shortage' | 'unconfirmed' | 'unchecked' | 'error';

export interface JobOccurrence {
  start: number;
  end: number;
  status: ForecastStatus;
}

export interface EvaluatedJob {
  job: PlanJob;
  demand?: JobDemand;
  issues: JobIssue[];
  handoffReady: boolean;
  fit: JobFitState;
  nowStatus: NowStatus;
  forecastStatus: ForecastStatus;
  start?: number;
  pinned: boolean;
  afterPassed: boolean;
  occurrences: JobOccurrence[];
  nextOccurrences: number[];
  conflict?: { at: number; others: string[] };
}

// ── Draft shape and persistence ────────────────────────────────────────────

let idSequence = 0;
export function newJobId(): string {
  idSequence += 1;
  const random = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID().slice(0, 8)
    : Math.random().toString(36).slice(2, 10);
  return `job-${random}-${String(idSequence)}`;
}

export function blankJob(overrides: Partial<PlanJob> = {}): PlanJob {
  return {
    id: newJobId(),
    name: '',
    command: '',
    cpuCores: '2',
    ramGib: '8',
    vramGib: '',
    durationMinutes: '60',
    timing: 'opening',
    after: '',
    repeat: 'once',
    owner: '',
    tier: 'batch',
    series: '',
    noReclaim: true,
    deadline: '',
    workdir: '',
    env: '',
    ...overrides,
  };
}

/** Human label for a job: its name, or a readable derivation from the command. */
export function jobDisplayName(job: PlanJob): string {
  const name = job.name.trim();
  if (name) return name;
  const command = job.command.trim().split(/\r?\n/, 1)[0]?.trim() ?? '';
  if (!command) return 'Untitled job';
  return command.length > 34 ? `${command.slice(0, 33)}…` : command;
}

export interface JobTemplate {
  id: string;
  label: string;
  summary: string;
  job: () => PlanJob;
}

/** Examples shown in the empty schedule. They open in the composer for review first. */
export const JOB_TEMPLATES: JobTemplate[] = [
  {
    id: 'build',
    label: 'Nightly build',
    summary: 'npm run build · 1 hr · daily',
    job: () => blankJob({
      name: 'Nightly build', command: 'npm run build', cpuCores: '2', ramGib: '8',
      durationMinutes: '60', repeat: 'daily', noReclaim: true,
    }),
  },
  {
    id: 'model',
    label: 'Model run',
    summary: 'python train.py · 2 hrs · once',
    job: () => blankJob({
      name: 'Model run', command: 'python train.py', cpuCores: '4', ramGib: '32',
      durationMinutes: '120', repeat: 'once', noReclaim: true,
    }),
  },
  {
    id: 'suite',
    label: 'Weekday tests',
    summary: 'npm test · 30 min · weekdays',
    job: () => blankJob({
      name: 'Weekday tests', command: 'npm test', cpuCores: '2', ramGib: '8',
      durationMinutes: '30', repeat: 'weekdays', noReclaim: true,
    }),
  },
];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function stringField(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

function storedJob(value: unknown): PlanJob | null {
  if (!isRecord(value)) return null;
  const id = stringField(value.id);
  if (!id || id.length > 128) return null;
  const repeatValue = stringField(value.repeat, 'once');
  const timingValue = stringField(value.timing, 'opening');
  const tierValue = stringField(value.tier, 'batch');
  const repeat = repeatValue === 'daily' || repeatValue === 'weekdays' || repeatValue === 'weekly' ? repeatValue : 'once';
  const timing: JobTiming = timingValue === 'after' ? 'after' : 'opening';
  const tier: JobTier = tierValue === 'service' || tierValue === 'interactive' ? tierValue : 'batch';
  const gpuIndex = typeof value.gpuIndex === 'number' && Number.isInteger(value.gpuIndex) && value.gpuIndex >= 0
    ? value.gpuIndex : undefined;
  return {
    id,
    name: stringField(value.name, '').slice(0, 120),
    command: stringField(value.command).slice(0, 4000),
    cpuCores: stringField(value.cpuCores, '2').slice(0, 32),
    ramGib: stringField(value.ramGib, '8').slice(0, 32),
    ...(gpuIndex === undefined ? {} : { gpuIndex }),
    vramGib: stringField(value.vramGib).slice(0, 32),
    durationMinutes: stringField(value.durationMinutes, '60').slice(0, 32),
    timing,
    after: stringField(value.after).slice(0, 32),
    repeat,
    owner: stringField(value.owner).slice(0, 120),
    tier,
    series: stringField(value.series).slice(0, 120),
    noReclaim: typeof value.noReclaim === 'boolean' ? value.noReclaim : true,
    deadline: stringField(value.deadline).slice(0, 32),
    workdir: stringField(value.workdir).slice(0, 1024),
    env: stringField(value.env).slice(0, 4000),
  };
}

/** Read the saved plan. `null` means no plan has ever been stored. */
export function loadPlanJobs(): PlanJob[] | null {
  try {
    const raw = window.localStorage.getItem(PLAN_STORAGE_KEY);
    if (raw === null) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed) || parsed.version !== 1 || !Array.isArray(parsed.jobs)) return null;
    const jobs: PlanJob[] = [];
    for (const entry of parsed.jobs.slice(0, 20)) {
      const job = storedJob(entry);
      if (job) jobs.push(job);
    }
    return jobs;
  } catch {
    return null;
  }
}

export function savePlanJobs(jobs: PlanJob[]): void {
  try {
    window.localStorage.setItem(PLAN_STORAGE_KEY, JSON.stringify({ version: 1, jobs: jobs.slice(0, 20) }));
  } catch {
    // Private browsing or a full quota should not break planning.
  }
}

// ── Host clock helpers ─────────────────────────────────────────────────────

const hostInputPattern = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/;

/** Parse a datetime-local value as the machine's wall clock, not the reader's. */
export function hostInputToInstant(value: string, clock?: HostClock): number | undefined {
  const match = hostInputPattern.exec(value.trim());
  if (!match) return undefined;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const hour = Number(match[4]);
  const minute = Number(match[5]);
  if (![year, month, day, hour, minute].every(Number.isFinite)) return undefined;
  const wall = Date.UTC(year, month - 1, day, hour, minute);
  if (month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59) return undefined;
  const check = new Date(wall);
  if (check.getUTCMonth() !== month - 1 || check.getUTCDate() !== day) return undefined;
  return clock ? wall - clock.offsetSeconds * 1000 : new Date(year, month - 1, day, hour, minute).getTime();
}

export function formatHostInput(ms: number, clock?: HostClock): string {
  if (clock) {
    const there = new Date(ms + clock.offsetSeconds * 1000);
    const two = (n: number) => String(n).padStart(2, '0');
    return `${String(there.getUTCFullYear())}-${two(there.getUTCMonth() + 1)}-${two(there.getUTCDate())}T${two(there.getUTCHours())}:${two(there.getUTCMinutes())}`;
  }
  const local = new Date(ms);
  const two = (n: number) => String(n).padStart(2, '0');
  return `${String(local.getFullYear())}-${two(local.getMonth() + 1)}-${two(local.getDate())}T${two(local.getHours())}:${two(local.getMinutes())}`;
}

export function hostWeekday(ms: number, clock?: HostClock): number {
  if (!clock) return new Date(ms).getDay();
  return new Date(ms + clock.offsetSeconds * 1000).getUTCDay();
}

export function hostClockLabel(clock?: HostClock): string {
  if (!clock) return 'Your local time';
  const minutes = Math.round(Math.abs(clock.offsetSeconds) / 60);
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  const sign = clock.offsetSeconds < 0 ? '\u2212' : '+';
  const offset = minutes === 0 ? 'UTC' : `UTC${sign}${String(hours)}${rest ? `:${String(rest).padStart(2, '0')}` : ''}`;
  const zone = /^[A-Za-z]{2,6}$/.test(clock.zone) && clock.zone !== offset ? ` ${clock.zone}` : '';
  return `${offset}${zone}`;
}

// ── Validation and demand ─────────────────────────────────────────────────

function parsePositive(raw: string): number | undefined {
  const value = raw.trim() === '' ? Number.NaN : Number(raw);
  return Number.isFinite(value) && value > 0 ? value : undefined;
}

export function parseEnv(raw: string): { values: string[]; error?: string } {
  const tokens = raw.split(/[\n,]+/).map(token => token.trim()).filter(Boolean);
  const values: string[] = [];
  for (const token of tokens) {
    const index = token.indexOf('=');
    if (index <= 0) return { values: [], error: 'Environment entries must look like KEY=value.' };
    const key = token.slice(0, index).trim();
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) return { values: [], error: `Environment key ${key || '(empty)'} is not valid.` };
    values.push(token);
  }
  return { values };
}

export interface ValidatedJob {
  demand?: JobDemand;
  issues: JobIssue[];
  handoffReady: boolean;
  env: string[];
}

export function validateJob(job: PlanJob, gpus: CapacityOverview['gpus']): ValidatedJob {
  const issues: JobIssue[] = [];
  const cpu = parsePositive(job.cpuCores);
  if (cpu === undefined || cpu > 2_147_483) issues.push({ field: 'cpuCores', message: 'CPU cores must be greater than 0.' });
  const ram = parsePositive(job.ramGib);
  if (ram === undefined || ram > 2_097_151) issues.push({ field: 'ramGib', message: 'RAM must be greater than 0 GiB.' });
  const durationValue = job.durationMinutes.trim() === '' ? Number.NaN : Number(job.durationMinutes);
  const duration = Number.isFinite(durationValue) && Number.isInteger(durationValue) && durationValue >= 1 && durationValue <= 1440
    ? durationValue : undefined;
  if (duration === undefined) issues.push({ field: 'durationMinutes', message: 'Minutes must be a whole number from 1 to 1440.' });

  let vram: number | undefined;
  if (job.gpuIndex !== undefined) {
    if (!gpus.some(gpu => gpu.index === job.gpuIndex)) {
      issues.push({ field: 'gpuIndex', message: `GPU ${String(job.gpuIndex)} is not available on this machine.` });
    }
    vram = parsePositive(job.vramGib);
    if (vram === undefined || vram > 2_097_151) issues.push({ field: 'vramGib', message: 'Enter the GPU memory this job needs.' });
  } else if (job.vramGib.trim() !== '') {
    // Stale VRAM text without a chosen GPU is ignored rather than sent as a demand.
    vram = undefined;
  }

  if (job.timing === 'after') {
    if (hostInputToInstant(job.after) === undefined) {
      issues.push({ field: 'after', message: 'Choose the earliest start time.' });
    }
  }
  if (job.deadline.trim() !== '' && hostInputToInstant(job.deadline) === undefined) {
    issues.push({ field: 'deadline', message: 'Choose a valid finish-before time.' });
  }
  const env = parseEnv(job.env);
  if (env.error) issues.push({ field: 'env', message: env.error });

  const demand = cpu !== undefined && ram !== undefined && duration !== undefined && issues.every(issue => issue.field === 'name' || issue.field === 'deadline' || issue.field === 'env')
    ? {
      cpuMillis: Math.ceil(cpu * 1000),
      memoryMib: Math.ceil(ram * 1024),
      durationMinutes: duration,
      ...(job.gpuIndex !== undefined && vram !== undefined
        ? { gpuIndex: job.gpuIndex, gpuMemoryMib: Math.ceil(vram * 1024) }
        : {}),
    }
    : undefined;

  return {
    demand,
    issues,
    handoffReady: issues.length === 0 && job.command.trim() !== '',
    env: env.error ? [] : env.values,
  };
}

export function demandKey(demand: JobDemand): string {
  return [demand.cpuMillis, demand.memoryMib, demand.durationMinutes, demand.gpuIndex ?? '', demand.gpuMemoryMib ?? ''].join(':');
}

// ── Occurrences and forecast placement ─────────────────────────────────────

export function occurrenceStarts(start: number, repeat: RepeatRule, until: number, clock?: HostClock, limit = 12): number[] {
  if (repeat === 'once') return [start];
  const starts: number[] = [];
  let cursor = start;
  for (let index = 0; index < limit && cursor <= until; index += 1) {
    if (repeat === 'weekdays') {
      while ([0, 6].includes(hostWeekday(cursor, clock))) cursor += 24 * HOUR_MS;
    }
    if (cursor > until) break;
    starts.push(cursor);
    cursor += repeat === 'weekly' ? 7 * 24 * HOUR_MS : 24 * HOUR_MS;
  }
  return starts;
}

function coveredHours(start: number, end: number): number[] {
  const first = Math.floor(start / HOUR_MS) * HOUR_MS;
  const last = Math.ceil(end / HOUR_MS) * HOUR_MS;
  const hours: number[] = [];
  for (let hour = first; hour < last; hour += HOUR_MS) hours.push(hour);
  return hours;
}

interface PoolLookup {
  pools: PoolUsage[];
  ahead: Map<string, Map<number, { known: boolean; room: number }>>;
}

function buildPoolLookup(pools: PoolUsage[]): PoolLookup {
  const ahead = new Map<string, Map<number, { known: boolean; room: number }>>();
  for (const pool of pools) {
    const entries = new Map<number, { known: boolean; room: number }>();
    for (const hour of pool.ahead) {
      const at = Date.parse(hour.hour);
      if (Number.isFinite(at)) entries.set(at, { known: hour.known, room: toNumber(hour.room) });
    }
    ahead.set(pool.pool, entries);
  }
  return { pools, ahead };
}

interface PoolNeed {
  pool: string;
  amount: number;
}

function needsForDemand(demand: JobDemand, pools: PoolUsage[]): PoolNeed[] | null {
  const needs: PoolNeed[] = [];
  const ramPool = pools.find(pool => poolKind(pool.resourceKind || pool.pool) === 'ram');
  const cpuPool = pools.find(pool => poolKind(pool.resourceKind || pool.pool) === 'cpu');
  needs.push({ pool: ramPool?.pool ?? 'ram', amount: Math.max(0, demand.memoryMib) * 1024 * 1024 });
  needs.push({ pool: cpuPool?.pool ?? 'cpu', amount: Math.max(0, demand.cpuMillis) });
  if (demand.gpuIndex !== undefined && demand.gpuMemoryMib && demand.gpuMemoryMib > 0) {
    const vramPool = pools.find(pool => poolKind(pool.resourceKind || pool.pool) === 'vram' && pool.gpuIndex === demand.gpuIndex);
    if (!vramPool) return null;
    needs.push({ pool: vramPool.pool, amount: Math.max(0, demand.gpuMemoryMib) * 1024 * 1024 });
  }
  for (const need of needs) {
    if (!pools.some(pool => pool.pool === need.pool)) return null;
  }
  return needs.filter(need => need.amount > 0);
}

const extraKey = (pool: string, hour: number) => `${pool}|${String(hour)}`;

interface PlacementCheck {
  status: 'room' | 'tight' | 'unknown';
  aloneFits: boolean;
  combinedFits: boolean;
}

function checkPlacement(
  demand: JobDemand,
  start: number,
  lookup: PoolLookup,
  extra: Map<string, number>,
): PlacementCheck {
  const needs = needsForDemand(demand, lookup.pools);
  if (!needs) return { status: 'unknown', aloneFits: false, combinedFits: false };
  const hours = coveredHours(start, start + demand.durationMinutes * 60_000);
  let unknown = false;
  let fitsAlone = true;
  let fitsCombined = true;
  for (const hour of hours) {
    for (const need of needs) {
      const forecast = lookup.ahead.get(need.pool)?.get(hour);
      if (!forecast || !forecast.known) {
        unknown = true;
        continue;
      }
      if (need.amount > forecast.room) fitsAlone = false;
      if (need.amount + (extra.get(extraKey(need.pool, hour)) ?? 0) > forecast.room) fitsCombined = false;
    }
  }
  if (unknown) return { status: 'unknown', aloneFits: fitsAlone, combinedFits: false };
  if (!fitsCombined) return { status: 'tight', aloneFits: fitsAlone, combinedFits: false };
  return { status: 'room', aloneFits: true, combinedFits: true };
}

function addExtra(demand: JobDemand, start: number, lookup: PoolLookup, extra: Map<string, number>, sign = 1): void {
  const needs = needsForDemand(demand, lookup.pools);
  if (!needs) return;
  for (const hour of coveredHours(start, start + demand.durationMinutes * 60_000)) {
    for (const need of needs) {
      const key = extraKey(need.pool, hour);
      extra.set(key, (extra.get(key) ?? 0) + sign * need.amount);
    }
  }
}

function forecastOutlook(fit: JobFitState): Map<number, string> | null {
  if (fit.status !== 'ready' || fit.result.windows.length === 0) return null;
  const map = new Map<number, string>();
  for (const window of fit.result.windows) {
    const at = Date.parse(window.start);
    if (Number.isFinite(at)) map.set(at, window.outlook);
  }
  return map;
}

function candidateHours(currentHour: number, durationMinutes: number): number[] {
  const duration = durationMinutes * 60_000;
  const starts: number[] = [];
  const first = currentHour + HOUR_MS;
  // The usage record's 24 forecast hours cover [currentHour, currentHour+24h).
  // A run must finish inside that covered range to be placed by this fallback.
  const horizonEnd = currentHour + TIMELINE_AHEAD_HOURS * HOUR_MS;
  for (let start = first; start + duration <= horizonEnd && starts.length < 24; start += HOUR_MS) {
    starts.push(start);
  }
  return starts;
}

function nowStatusOf(fit: JobFitState): NowStatus {
  if (fit.status === 'error') return 'error';
  if (fit.status !== 'ready') return 'unchecked';
  if (fit.result.fits) return 'fits';
  const measuredShortage = fit.result.decisions.some(decision => decision.verdict !== 'grant' && decision.refusal !== 'unsensed');
  return measuredShortage ? 'shortage' : 'unconfirmed';
}

export interface ScheduleEvaluation {
  items: EvaluatedJob[];
  conflicts: number;
  unknownForecast: boolean;
  nextStart?: number;
  nextJobName?: string;
  readyCount: number;
  jobCount: number;
}

export interface EvaluateInput {
  jobs: PlanJob[];
  pools: PoolUsage[];
  observedAt?: string;
  clock?: HostClock;
  fits: Record<string, JobFitState>;
  gpus: CapacityOverview['gpus'];
}

export function evaluateSchedule({ jobs, pools, observedAt, clock, fits, gpus }: EvaluateInput): ScheduleEvaluation {
  const observed = parseInstant(observedAt ?? '')?.getTime() ?? Date.now();
  const currentHour = Math.floor(observed / HOUR_MS) * HOUR_MS;
  const timelineStart = currentHour - TIMELINE_PAST_HOURS * HOUR_MS;
  const timelineEnd = timelineStart + TIMELINE_TOTAL_SLOTS * HOUR_MS;
  const lookup = buildPoolLookup(pools);
  const extra = new Map<string, number>();
  const working = new Map<string, {
    evaluated: EvaluatedJob;
    validated: ValidatedJob;
  }>();

  // Validate every job first so pinned jobs can claim their forecast hours
  // before auto-placed jobs choose openings around them.
  for (const job of jobs) {
    const validated = validateJob(job, gpus);
    const fit = fits[job.id] ?? { status: 'idle' };
    working.set(job.id, {
      validated,
      evaluated: {
        job,
        ...(validated.demand ? { demand: validated.demand } : {}),
        issues: validated.issues,
        handoffReady: validated.handoffReady,
        fit,
        nowStatus: nowStatusOf(fit),
        forecastStatus: validated.demand ? 'unknown' : 'invalid',
        pinned: false,
        afterPassed: false,
        occurrences: [],
        nextOccurrences: [],
      },
    });
  }

  const order = [
    ...jobs.filter(job => job.timing === 'after').map(job => job.id),
    ...jobs.filter(job => job.timing === 'opening').map(job => job.id),
  ];

  for (const id of order) {
    const entry = working.get(id);
    if (!entry) continue;
    const { job, demand } = entry.evaluated;
    if (!demand) continue;
    const durationMs = demand.durationMinutes * 60_000;

    const afterInstant = job.timing === 'after' ? hostInputToInstant(job.after, clock) : undefined;
    const pinned = job.timing === 'after' && afterInstant !== undefined && afterInstant > observed;
    entry.evaluated.pinned = pinned;
    entry.evaluated.afterPassed = job.timing === 'after' && afterInstant !== undefined && afterInstant <= observed;

    if (pinned && afterInstant !== undefined) {
      const check = checkPlacement(demand, afterInstant, lookup, extra);
      entry.evaluated.start = afterInstant;
      entry.evaluated.forecastStatus = check.status === 'room' ? 'room' : check.status === 'unknown' ? 'unknown' : 'tight';
    } else {
      const outlook = forecastOutlook(entry.evaluated.fit);
      const hours = outlook
        ? [...outlook.entries()].sort((a, b) => a[0] - b[0]).map(([start, value]) => ({ start, outlook: value }))
        : candidateHours(currentHour, demand.durationMinutes).map(start => ({ start, outlook: '' }));
      let chosen: number | undefined;
      let sawUnknown = false;
      for (const candidate of hours) {
        const check = checkPlacement(demand, candidate.start, lookup, extra);
        if (check.status === 'unknown') sawUnknown = true;
        // Broker windows already include the forecast's safety margin. When a
        // broker check is available, only its room windows are candidates.
        if (outlook && candidate.outlook !== 'room') continue;
        if (check.status === 'room') {
          chosen = candidate.start;
          break;
        }
      }
      if (chosen !== undefined) {
        entry.evaluated.start = chosen;
        entry.evaluated.forecastStatus = 'room';
        } else {
        const anyUnknown = sawUnknown || (outlook !== null && hours.some(candidate => candidate.outlook === 'unknown'));
        entry.evaluated.forecastStatus = anyUnknown ? 'unknown' : 'no-opening';
      }
    }

    if (entry.evaluated.start !== undefined) {
      addExtra(demand, entry.evaluated.start, lookup, extra);
      const repeatStarts = occurrenceStarts(entry.evaluated.start, job.repeat, timelineEnd + 7 * 24 * HOUR_MS, clock, 8);
      entry.evaluated.nextOccurrences = repeatStarts.slice(0, 4);
      for (const start of repeatStarts) {
        const end = start + durationMs;
        if (start >= timelineEnd || end <= timelineStart) continue;
        entry.evaluated.occurrences.push({ start, end, status: entry.evaluated.forecastStatus });
      }
      // Repeated runs inside the preview window also consume their own hours
      // when later jobs look for an opening.
      for (const start of repeatStarts.slice(1)) {
        const end = start + durationMs;
        if (start >= timelineEnd || end <= timelineStart) continue;
        addExtra(demand, start, lookup, extra);
      }
    }
  }

  // Post-pass: two pinned (or repeated) jobs can collide on the same hours even
  // when each fits alone. Name the collision rather than hiding it.
  const byHour = new Map<number, Map<string, { pool: string; amount: number }[]>>();
  const jobNames = new Map(jobs.map(job => [job.id, jobDisplayName(job)]));
  for (const entry of working.values()) {
    const { evaluated } = entry;
    if (!evaluated.demand || evaluated.occurrences.length === 0) continue;
    const needs = needsForDemand(evaluated.demand, pools);
    if (!needs) continue;
    for (const occurrence of evaluated.occurrences) {
      for (const hour of coveredHours(occurrence.start, occurrence.end)) {
        const hourMap = byHour.get(hour) ?? new Map<string, { pool: string; amount: number }[]>();
        const list = hourMap.get(evaluated.job.id) ?? [];
        for (const need of needs) list.push(need);
        hourMap.set(evaluated.job.id, list);
        byHour.set(hour, hourMap);
      }
    }
  }
  for (const [hour, hourMap] of byHour) {
    if (hourMap.size < 2) continue;
    const poolTotals = new Map<string, number>();
    for (const list of hourMap.values()) {
      for (const need of list) poolTotals.set(need.pool, (poolTotals.get(need.pool) ?? 0) + need.amount);
    }
    for (const [pool, total] of poolTotals) {
      const forecast = lookup.ahead.get(pool)?.get(hour);
      if (!forecast || !forecast.known || total <= forecast.room) continue;
      for (const jobId of hourMap.keys()) {
        const entry = working.get(jobId);
        if (!entry || entry.evaluated.conflict) continue;
        const others = [...hourMap.keys()].filter(other => other !== jobId).map(other => jobNames.get(other) ?? 'another job');
        if (others.length === 0) continue;
        entry.evaluated.conflict = { at: hour, others };
        entry.evaluated.forecastStatus = 'conflict';
      }
    }
  }

  const items: EvaluatedJob[] = [];
  for (const job of jobs) {
    const entry = working.get(job.id);
    if (entry) items.push(entry.evaluated);
  }
  const placed = items.filter(item => item.start !== undefined && item.forecastStatus === 'room');
  const earliest = placed.slice().sort((a, b) => (a.start ?? 0) - (b.start ?? 0))[0];
  return {
    items,
    conflicts: items.filter(item => item.forecastStatus === 'conflict').length,
    unknownForecast: items.some(item => item.forecastStatus === 'unknown') || pools.length === 0,
    nextStart: earliest?.start,
    nextJobName: earliest ? jobDisplayName(earliest.job) : undefined,
    readyCount: items.filter(item => item.handoffReady).length,
    jobCount: items.length,
  };
}

// ── Prompt builder ─────────────────────────────────────────────────────────

export function jobSlug(name: string): string {
  const slug = name.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 32);
  return slug || 'job';
}

function shortId(id: string): string {
  let hash = 2166136261;
  for (let index = 0; index < id.length; index += 1) {
    hash ^= id.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(36).padStart(4, '0').slice(-4);
}

function shellSafe(raw: string): string {
  if (/^[A-Za-z0-9_@%+=:,./-]+$/.test(raw)) return raw;
  return `'${raw.replace(/'/g, `'\\''`)}'`;
}

function formatGib(value: number): string {
  const rounded = Math.round(value * 1000) / 1000;
  return `${String(rounded)}GiB`;
}

export function checkCommandFor(demand: JobDemand): string {
  const args = ['system-monitor capacity check', '--cpu-millis', String(demand.cpuMillis), '--memory-mib', String(demand.memoryMib), '--duration-minutes', String(demand.durationMinutes)];
  if (demand.gpuIndex !== undefined && demand.gpuMemoryMib !== undefined) {
    args.push('--gpu-index', String(demand.gpuIndex), '--gpu-memory-mib', String(demand.gpuMemoryMib));
  }
  return [...args, '--json'].join(' ');
}

export interface DeferCommandOptions {
  clock?: HostClock;
  nowMs?: number;
  recurring?: boolean;
}

export function deferCommandFor(job: PlanJob, demand: JobDemand, env: string[], options: DeferCommandOptions = {}): string {
  const nowMs = options.nowMs ?? Date.now();
  const displayName = jobDisplayName(job);
  const owner = jobSlug(job.owner.trim() || displayName);
  const baseId = `vega-${jobSlug(displayName)}-${shortId(job.id)}`;
  const recurring = options.recurring === true;
  const args = ['vrooli capacity defer'];
  args.push('--id', recurring ? `${baseId}-TIMESTAMP` : baseId);
  args.push('--owner', shellSafe(owner));
  args.push('--cpu', String(demand.cpuMillis));
  args.push('--ram', formatGib(demand.memoryMib / 1024));
  if (demand.gpuIndex !== undefined && demand.gpuMemoryMib !== undefined) {
    args.push('--vram', formatGib(demand.gpuMemoryMib / 1024));
  }
  args.push('--run', `${String(demand.durationMinutes)}m`);
  if (job.tier !== 'batch') args.push('--tier', job.tier);
  if (job.noReclaim) args.push('--no-reclaim');
  const series = job.series.trim() || (recurring ? `vega-${jobSlug(displayName)}` : '');
  if (series) args.push('--series', shellSafe(series));
  if (!recurring) {
    if (job.timing === 'after') {
      const after = hostInputToInstant(job.after, options.clock);
      if (after !== undefined && after > nowMs) args.push('--after', new Date(after).toISOString());
    }
    const deadline = job.deadline.trim() ? hostInputToInstant(job.deadline, options.clock) : undefined;
    if (deadline !== undefined && deadline > nowMs) args.push('--by', new Date(deadline).toISOString());
  }
  if (job.workdir.trim()) args.push('--dir', shellSafe(job.workdir.trim()));
  for (const entry of env) args.push('--env', shellSafe(entry));
  const command = job.command.trim().replace(/\r?\n/g, ' ').trim();
  return `${args.join(' ')} -- ${command}`;
}

function repeatWords(start: number, repeat: RepeatRule, clock?: HostClock): string {
  const clockText = formatClock(start, clock);
  if (repeat === 'daily') return `every day at ${clockText} (machine local time)`;
  if (repeat === 'weekdays') return `every weekday at ${clockText} (machine local time)`;
  if (repeat === 'weekly') return `every week at ${formatWhen(start, clock)} (machine local time)`;
  return 'once';
}

export function buildSchedulePrompt(items: EvaluatedJob[], options: { clock?: HostClock; nowMs?: number } = {}): string {
  const ready = items.filter(item => item.handoffReady && item.demand);
  if (ready.length === 0) return '';
  const nowMs = options.nowMs ?? Date.now();
  const lines: string[] = [];
  lines.push('Establish this capacity schedule on the local machine with Vrooli. Do not send work to another host. This preview reserves nothing.');
  lines.push('');
  lines.push('1. Confirm the local target and broker:');
  lines.push('   - Verify `vrooli` and `system-monitor` target this local machine; stop if the target is uncertain.');
  lines.push('   - Run `vrooli capacity usage --json` and `vrooli capacity queue --json`.');
  lines.push('');
  lines.push('2. Recheck each job against current capacity before queueing:');
  for (const item of ready) {
    if (!item.demand) continue;
    lines.push(`   - ${jobDisplayName(item.job)}`);
    lines.push(`     ${checkCommandFor(item.demand)}`);
  }
  lines.push('');
  lines.push('3. Queue each job with the host queue. Do not run the command directly; let the queue start it when capacity allows.');
  for (const item of ready) {
    if (!item.demand) continue;
    const name = jobDisplayName(item.job);
    const validated = parseEnv(item.job.env);
    const recurring = item.job.repeat !== 'once';
    const command = deferCommandFor(item.job, item.demand, validated.error ? [] : validated.values, { ...options, nowMs, recurring });
    lines.push(`   - ${name}`);
    if (item.job.timing === 'after' && item.afterPassed) {
      lines.push('     (The requested start time has already passed; let the queue choose its next opening.)');
    }
    if (recurring) {
      lines.push(`     ${command}   # one occurrence; replace TIMESTAMP with a fresh value for each run`);
    } else {
      lines.push(`     ${command}`);
    }
  }
  lines.push('');
  lines.push('4. Confirm with `vrooli capacity queue --json`. Report each job id, state and what it is waiting for. Do not say a job is reserved or running until the queue reports it.');
  const repeating = ready.filter(item => item.job.repeat !== 'once');
  if (repeating.length > 0) {
    lines.push('');
    lines.push('Recurring jobs:');
    for (const item of repeating) {
      if (!item.demand) continue;
      const name = jobDisplayName(item.job);
      const cadenceStart = item.start ?? (item.job.timing === 'after' ? hostInputToInstant(item.job.after, options.clock) : undefined) ?? nowMs;
      const owner = item.job.owner.trim() || jobSlug(jobDisplayName(item.job));
      const series = item.job.series.trim() || `vega-${jobSlug(jobDisplayName(item.job))}`;
      lines.push(`- ${name}: ${repeatWords(cadenceStart, item.job.repeat, options.clock)}. Using the host scheduler on this machine (cron, systemd timer or LaunchAgent), set up a recurring submitter that runs the defer command above at that cadence. Keep owner \`${owner}\` and \`--series ${series}\`, give every occurrence a fresh \`--id\`, and keep the other flags. Show me the installed schedule when it is ready.`);
    }
  }
  return lines.join('\n');
}

/** One-line status for a job's forecast, used in the list and editor. */
export function forecastStatusLabel(status: ForecastStatus): string {
  switch (status) {
    case 'room': return 'Room forecast';
    case 'tight': return 'Tight forecast';
    case 'unknown': return 'Forecast unknown';
    case 'no-opening': return 'No opening in 24h';
    case 'conflict': return 'Overlap';
    default: return 'Check settings';
  }
}

export function nowStatusLabel(status: NowStatus): string {
  switch (status) {
    case 'fits': return 'Fits now';
    case 'shortage': return 'No room now';
    case 'unconfirmed': return 'Fit unconfirmed';
    case 'error': return 'Check failed';
    default: return 'Checking…';
  }
}

export function statusTimeText(item: EvaluatedJob, clock?: HostClock): string {
  if (item.forecastStatus === 'invalid') return item.issues[0]?.message ?? 'Check the job settings.';
  if (item.forecastStatus === 'conflict' && item.conflict) {
    return `Overlaps ${item.conflict.others.join(' and ')} at ${formatClock(item.conflict.at, clock)}.`;
  }
  if (item.forecastStatus === 'no-opening') return 'No forecast opening in the next 24 hours. The queue will wait for room.';
  if (item.forecastStatus === 'unknown') return 'The forecast is incomplete for this run. The queue will recheck.';
  if (item.start !== undefined) {
    const when = formatWhen(new Date(item.start).toISOString(), clock);
    if (item.pinned) return `Requested start ${when}. ${item.forecastStatus === 'tight' ? 'Forecast is tight at that time.' : 'Forecast has room.'}`;
    if (item.afterPassed) return `The requested start has passed; next opening is ${when}.`;
    return `Next opening ${when}.`;
  }
  return forecastStatusLabel(item.forecastStatus);
}
