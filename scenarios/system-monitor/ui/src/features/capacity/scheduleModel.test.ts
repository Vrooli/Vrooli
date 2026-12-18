import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { CheckJobFitResponseSchema } from '../../shared/api/proto-contracts/capacity';
import { GiB, poolUsage } from '../../test-utils/factories/capacity';
import {
  HOUR_MS,
  PLAN_STORAGE_KEY,
  blankJob,
  buildSchedulePrompt,
  deferCommandFor,
  evaluateSchedule,
  formatHostInput,
  jobDisplayName,
  hostClockLabel,
  hostInputToInstant,
  loadPlanJobs,
  savePlanJobs,
  validateJob,
  type JobDemand,
  type JobFitState,
  type PlanJob,
} from './scheduleModel';

const observedAt = '2026-12-15T14:30:00Z';
const observedMs = Date.parse(observedAt);
const clock = { zone: 'UTC', offsetSeconds: 0 };
const currentHour = Date.parse('2026-12-15T14:00:00Z');

function poolsWith(ramRoom: (hourIndex: number) => number | null, cpuRoom = () => 8000) {
  const ramAhead = Array.from({ length: 24 }, (_, index) => {
    const room = ramRoom(index);
    return {
      hour: new Date(currentHour + index * HOUR_MS).toISOString(),
      known: room !== null,
      firm: 0n,
      room: room === null ? 0n : BigInt(room) * GiB,
    };
  });
  const cpuAhead = Array.from({ length: 24 }, (_, index) => ({
    hour: new Date(currentHour + index * HOUR_MS).toISOString(),
    known: true,
    firm: 0n,
    room: BigInt(cpuRoom()),
  }));
  return [
    poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, ahead: ramAhead }),
    poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16000n, ahead: cpuAhead }),
  ];
}

const allRoom = () => poolsWith(() => 32);

function job(overrides: Partial<PlanJob> = {}): PlanJob {
  return blankJob({ id: 'job-a', name: 'Nightly build', command: 'npm run build', cpuCores: '2', ramGib: '8', durationMinutes: '60', ...overrides });
}

function evaluated(jobValue: PlanJob, fit: JobFitState = { status: 'idle' }, pools = allRoom()) {
  return evaluateSchedule({ jobs: [jobValue], pools, observedAt, clock, fits: { [jobValue.id]: fit }, gpus: [] });
}

it('derives a readable job name from the command when no name is set', () => {
  expect(jobDisplayName(blankJob({ command: 'npm run build' }))).toBe('npm run build');
  expect(jobDisplayName(blankJob({ name: 'Nightly build', command: 'npm run build' }))).toBe('Nightly build');
  expect(jobDisplayName(blankJob())).toBe('Untitled job');
});

describe('plan job validation', () => {
  it('requires real resource values and a matching GPU memory request', () => {
    const gpus = [{ index: 0, name: 'NVIDIA RTX' }] as never[];
    const withoutDemand = validateJob(blankJob({ cpuCores: '0', ramGib: '', durationMinutes: '0', gpuIndex: 0, vramGib: '' }), gpus);
    expect(withoutDemand.demand).toBeUndefined();
    expect(withoutDemand.handoffReady).toBe(false);
    expect(withoutDemand.issues.map(issue => issue.field)).toEqual(expect.arrayContaining(['cpuCores', 'ramGib', 'durationMinutes', 'vramGib']));

    const missingGpu = validateJob(blankJob({ gpuIndex: 1, vramGib: '8' }), gpus);
    expect(missingGpu.issues.map(issue => issue.field)).toContain('gpuIndex');

    const withGpu = validateJob(blankJob({ command: 'python run.py', gpuIndex: 0, vramGib: '12' }), gpus);
    expect(withGpu.issues).toEqual([]);
    expect(withGpu.demand).toEqual({ cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60, gpuIndex: 0, gpuMemoryMib: 12288 });
    expect(withGpu.handoffReady).toBe(true);
  });

  it('treats a missing command as a handoff gap rather than broken capacity settings', () => {
    const result = validateJob(job({ command: '' }), []);
    expect(result.issues).toEqual([]);
    expect(result.demand).toBeDefined();
    expect(result.handoffReady).toBe(false);
  });

  it('rejects malformed environment entries and missing start times', () => {
    const badEnv = validateJob(job({ env: '1BAD=value' }), []);
    expect(badEnv.issues.map(issue => issue.field)).toContain('env');
    const missingAfter = validateJob(job({ timing: 'after', after: '' }), []);
    expect(missingAfter.issues.map(issue => issue.field)).toContain('after');
    const hasAfter = validateJob(job({ timing: 'after', after: '2026-12-15T18:00' }), []);
    expect(hasAfter.issues).toEqual([]);
    expect(hasAfter.demand).toBeDefined();
  });
});

describe('forecast placement', () => {
  it('places a job at the first forecast hour with room across the whole run', () => {
    const pools = poolsWith(index => index === 1 ? 4 : 32);
    const result = evaluated(job({ command: '' }), { status: 'idle' }, pools);
    const item = result.items[0];
    expect(item?.forecastStatus).toBe('room');
    expect(item?.start).toBe(Date.parse('2026-12-15T16:00:00Z'));
    expect(result.nextStart).toBe(Date.parse('2026-12-15T16:00:00Z'));
    expect(item?.occurrences).toEqual([{
      start: Date.parse('2026-12-15T16:00:00Z'),
      end: Date.parse('2026-12-15T17:00:00Z'),
      status: 'room',
    }]);
  });

  it('prefers the broker’s own room windows when a live check is available', () => {
    const fit: JobFitState = {
      status: 'ready',
      result: create(CheckJobFitResponseSchema, {
        observedAt,
        fits: false,
        demand: { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 },
        decisions: [{ resourceKind: 'ram', verdict: 'deny', refusal: 'insufficient' }],
        windows: [
          { start: '2026-12-15T17:00:00Z', end: '2026-12-15T18:00:00Z', outlook: 'tight', limitingPools: ['cpu'] },
          { start: '2026-12-15T18:00:00Z', end: '2026-12-15T19:00:00Z', outlook: 'room' },
        ],
      }),
    };
    const result = evaluated(job(), fit);
    expect(result.items[0]?.start).toBe(Date.parse('2026-12-15T18:00:00Z'));
    expect(result.items[0]?.nowStatus).toBe('shortage');
  });

  it('reports forecast unknown instead of empty when history is missing', () => {
    const result = evaluated(job(), { status: 'idle' }, poolsWith(() => null));
    expect(result.items[0]?.forecastStatus).toBe('unknown');
    expect(result.items[0]?.start).toBeUndefined();
    expect(result.unknownForecast).toBe(true);
  });

  it('stages multiple jobs around each other and names a pinned overlap', () => {
    const pinned = job({ id: 'pinned', name: 'Pinned run', timing: 'after', after: '2026-12-15T15:00', command: '' });
    const flexible = job({ id: 'flex', name: 'Flexible run', command: '' });
    const staged = evaluateSchedule({
      jobs: [flexible, pinned], pools: poolsWith(() => 12), observedAt, clock, fits: {}, gpus: [],
    });
    expect(staged.conflicts).toBe(0);
    const pinnedItem = staged.items.find(item => item.job.id === 'pinned');
    const flexItem = staged.items.find(item => item.job.id === 'flex');
    expect(pinnedItem?.start).toBe(Date.parse('2026-12-15T15:00:00Z'));
    expect(flexItem?.start).toBe(Date.parse('2026-12-15T16:00:00Z'));

    const clash = evaluateSchedule({
      jobs: [
        job({ id: 'one', name: 'First job', timing: 'after', after: '2026-12-15T15:00', command: '' }),
        job({ id: 'two', name: 'Second job', timing: 'after', after: '2026-12-15T15:00', command: '' }),
      ],
      pools: poolsWith(() => 12), observedAt, clock, fits: {}, gpus: [],
    });
    expect(clash.conflicts).toBe(2);
    const first = clash.items.find(item => item.job.id === 'one');
    const second = clash.items.find(item => item.job.id === 'two');
    expect(first?.forecastStatus).toBe('conflict');
    expect(first?.conflict?.others).toEqual(['Second job']);
    expect(second?.conflict?.others).toEqual(['First job']);
    expect(first?.conflict?.at).toBe(Date.parse('2026-12-15T15:00:00Z'));
  });

  it('uses the next opening when an explicit start time has already passed', () => {
    const result = evaluated(job({ timing: 'after', after: '2026-12-15T13:00' }));
    const item = result.items[0];
    expect(item?.afterPassed).toBe(true);
    expect(item?.start).toBe(Date.parse('2026-12-15T15:00:00Z'));
    expect(item?.forecastStatus).toBe('room');
  });

  it('does not call a pinned unknown hour a forecast opening', () => {
    const result = evaluateSchedule({
      jobs: [job({ timing: 'after', after: '2026-12-15T16:00', command: '' })],
      pools: poolsWith(() => null), observedAt, clock, fits: {}, gpus: [],
    });
    expect(result.items[0]?.forecastStatus).toBe('unknown');
    expect(result.nextStart).toBeUndefined();
  });

  it('lists upcoming repeated runs even though the chart preview covers the next 24 hours', () => {
    const result = evaluated(job({ repeat: 'daily' }));
    expect(result.items[0]?.nextOccurrences).toEqual([
      Date.parse('2026-12-15T15:00:00Z'),
      Date.parse('2026-12-16T15:00:00Z'),
      Date.parse('2026-12-17T15:00:00Z'),
      Date.parse('2026-12-18T15:00:00Z'),
    ]);
    expect(result.items[0]?.occurrences).toHaveLength(1);
  });
});

describe('agent schedule prompt', () => {
  const demand: JobDemand = { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 };

  it('builds exact check and defer commands from the job settings', () => {
    const plan = job({
      id: 'job-once', name: 'Nightly build', command: 'npm run build', timing: 'after', after: '2026-12-15T16:00',
      deadline: '2026-12-15T18:00', tier: 'interactive', workdir: '/tmp/build dir', env: 'KEY=value\nOTHER=two',
    });
    const result = evaluated(plan);
    const prompt = buildSchedulePrompt(result.items, { clock, nowMs: observedMs });
    expect(prompt).toContain('system-monitor capacity check --cpu-millis 2000 --memory-mib 8192 --duration-minutes 60 --json');
    expect(prompt).toMatch(/vrooli capacity defer --id vega-nightly-build-[a-z0-9]+ --owner nightly-build --cpu 2000 --ram 8GiB --run 60m --tier interactive --no-reclaim --after 2026-12-15T16:00:00\.000Z --by 2026-12-15T18:00:00\.000Z --dir '\/tmp\/build dir' --env KEY=value --env OTHER=two -- npm run build/);
    expect(prompt).toContain('This preview reserves nothing');
    expect(prompt).toContain('vrooli capacity queue --json');
    expect(prompt).not.toContain('Private GPU');
  });

  it('includes a realistic recurring submitter request with a series and fresh ids', () => {
    const result = evaluated(job({ id: 'job-repeat', name: 'Nightly build', repeat: 'daily', command: 'npm run build' }));
    const prompt = buildSchedulePrompt(result.items, { clock, nowMs: observedMs });
    expect(prompt).toContain('Recurring jobs:');
    expect(prompt).toContain('every day at 15:00 (machine local time)');
    expect(prompt).toContain('--series vega-nightly-build');
    expect(prompt).toMatch(/--id vega-nightly-build-[a-z0-9]+-TIMESTAMP/);
    expect(prompt).toContain('fresh `--id`');
    expect(prompt).not.toContain('<timestamp>');
  });

  it('omits a passed --after and skips jobs without a command', () => {
    const passed = job({ command: 'make build', timing: 'after', after: '2026-12-15T13:00' });
    const command = deferCommandFor(passed, demand, [], { clock, nowMs: observedMs });
    expect(command).toContain('-- make build');
    expect(command).not.toContain('--after');

    const missing = evaluated(job({ command: '' }));
    expect(buildSchedulePrompt(missing.items, { clock, nowMs: observedMs })).toBe('');
  });

  it('does not include host or device names in the generated prompt', () => {
    const gpus = [{ index: 0, name: 'Private Device Name' }] as never[];
    const plan = job({ command: 'python train.py', gpuIndex: 0, vramGib: '8' });
    const result = evaluateSchedule({
      jobs: [plan], pools: poolsWith(() => 32), observedAt, clock,
      fits: {}, gpus: [{ index: 0, name: 'Private Device Name' }],
    });
    const prompt = buildSchedulePrompt(result.items, { clock, nowMs: observedMs });
    expect(prompt).toContain('--vram 8GiB');
    expect(prompt).not.toMatch(/Private Device/);
    expect(prompt).not.toMatch(/hostname|swarminator|minimouse/i);
    expect(validateJob(plan, gpus).issues).toEqual([]);
  });
});

describe('browser-local plan storage and host clock', () => {
  it('round-trips jobs and preserves an intentionally empty plan', () => {
    expect(loadPlanJobs()).toBeNull();
    const saved = job({ id: 'saved-job' });
    savePlanJobs([saved]);
    expect(loadPlanJobs()).toEqual([saved]);
    savePlanJobs([]);
    expect(loadPlanJobs()).toEqual([]);

    window.localStorage.setItem(PLAN_STORAGE_KEY, '{not json');
    expect(loadPlanJobs()).toBeNull();
  });

  it('interprets start inputs on the machine clock and formats offsets', () => {
    const est = { zone: 'EST', offsetSeconds: -5 * 3600 };
    const instant = hostInputToInstant('2026-12-15T09:00', est);
    expect(instant).toBe(Date.parse('2026-12-15T14:00:00Z'));
    expect(formatHostInput(instant ?? 0, est)).toBe('2026-12-15T09:00');
    expect(hostClockLabel(est)).toBe('UTC\u22125 EST');
    expect(hostClockLabel({ zone: 'UTC', offsetSeconds: 0 })).toBe('UTC');
  });
});
