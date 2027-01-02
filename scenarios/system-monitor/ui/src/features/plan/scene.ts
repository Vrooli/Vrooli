import { create, toBinary, toJson, type DescMessage, type MessageInitShape } from '@bufbuild/protobuf';
import {
  GetCapacityFootprintsResponseSchema, GetCapacityOverviewResponseSchema, GetCapacityPolicyResponseSchema, GetCapacityQueueResponseSchema,
  GetCapacityUsageResponseSchema, ReconcileCapacityResponseSchema,
} from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import type { PanelRequest } from '@vrooli/compute-ui';
import { SCENES, createFixture, type Scene } from '@vrooli/compute-ui/fixtures';
import { startWith } from './start';

const PLAN = '/plan';
const like = (name: string): Scene => ({ ...SCENES[name], path: PLAN });
const withPanel = (panel: PanelRequest): Scene => ({ path: PLAN, panels: [panel] });

/** The named states of the Plan page: `/?scene=sm-one`. */
export const PLAN_SCENES: Record<string, Scene> = {
  'sm': { path: PLAN },
  'sm-one': { path: `${PLAN}?computer=studio` },
  'sm-quiet': { path: `${PLAN}?computer=macbook` },
  'sm-day': { path: PLAN, steps: [{ press: '.plan-days button:last-child' }] },
  'sm-peek': withPanel({ kind: 'peek', computerId: 'graphics' }),
  'sm-find': withPanel({ kind: 'plan', taskId: 'voice' }),
  'sm-move': withPanel({ kind: 'plan', taskId: 'papers' }),
  'sm-rented': { ...withPanel({ kind: 'plan', taskId: 'voice' }), steps: [{ press: '.vc-opt[aria-pressed="false"]' }, { press: '.vc-dr footer .vc-b-go' }] },
  'sm-running-long': like('scene-a-task-runs-long'),
  'sm-away': like('scene-a-computer-stops-answering'),
  'sm-crowd': like('scene-thirty-computers'),
  'sm-first': like('scene-first-time'),
  'sm-loading': like('scene-still-loading'),
};

const GB = 1024 ** 3;
const HOUR = 3_600_000;
const bytes = (gb: number): bigint => BigInt(Math.round(gb * GB));

/** Answers in the form it was asked for. */
type Answer = (asked: string) => Response;

const json = (value: unknown): Answer => () => Response.json(value);
const message = <T extends DescMessage>(schema: T, init: MessageInitShape<T>): Answer => {
  const value = create(schema, init);
  return asked => (asked.includes('json') ? Response.json(toJson(schema, value))
    : new Response(new Uint8Array(toBinary(schema, value)), { headers: { 'Content-Type': 'application/proto' } }));
};

/** What System Monitor on the invented Studio PC would answer. */
function readings(now: Date): Record<string, Answer> {
  const offsetSeconds = -4 * 3600;
  const thisHour = Math.floor(now.getTime() / HOUR) * HOUR;
  const at = (hours: number) => new Date(thisHour + hours * HOUR).toISOString();
  const local = (hours: number) => new Date(thisHour + hours * HOUR + offsetSeconds * 1000).getUTCHours();
  // Quiet at night, busiest in the afternoon.
  const rhythm = (day: number, hour: number) =>
    Math.max(0.02, Math.min(1, Math.sin((hour / 24) * 6.283 - 2.4) * 0.34 + Math.sin(day * 2.1 + hour * 0.7) * 0.16 + (day === 0 || day === 6 ? -0.12 : 0.06) + 0.36));
  const pool = (name: string, kind: string, total: bigint, used: bigint, usual: bigint) => {
    const share = (hours: number) => BigInt(Math.round(Number(usual) * (0.6 + rhythm(4, local(hours)) * 0.6)));
    return {
      pool: name, resourceKind: kind, total, ...(kind === 'vram' ? { gpuIndex: 0 } : {}),
      now: { used, firm: used, held: usual, free: total - used, measured: used }, hours: 900,
      week: Array.from({ length: 7 }, (_, weekday) => ({ weekday, firmPct: Array.from({ length: 24 }, (__, hour) => Math.round(rhythm(weekday, hour) * 100)) })),
      ahead: Array.from({ length: 24 }, (_, hour) => ({ hour: at(hour), known: true, firm: share(hour), room: total - share(hour) })),
      recentHours: Array.from({ length: 24 }, (_, index) => ({ hour: at(index - 24), samples: 60n, usedMean: share(index - 24), usedPeak: share(index - 24), total })),
    };
  };
  const claim = (ownerId: string, resourceKind: string, gb: number, yieldWhenIdle = false) =>
    ({ claimId: ownerId, ownerKind: 'scenario', ownerId, resourceKind, amountBytes: bytes(gb), status: 'granted', priorityTier: 'service', activityState: 'active', yieldWhenIdle });
  return {
    GetCapacityUsage: message(GetCapacityUsageResponseSchema, {
      success: true, observedAt: now.toISOString(), since: at(-24 * 40), quietHours: '01:00-06:00', zone: 'EDT', utcOffsetSeconds: offsetSeconds,
      pools: [
        pool('cpu', 'cpu', 24_000n, 9_100n, 2_100n),
        pool('ram', 'ram', bytes(64), bytes(26), bytes(12)),
        pool('vram:index-0', 'vram', bytes(16), bytes(12), bytes(1)),
      ],
    }),
    GetCapacityOverview: message(GetCapacityOverviewResponseSchema, {
      success: true, sensingAvailable: true, gpus: [{ index: 0, name: 'RTX 4080', totalBytes: bytes(16), usedBytes: bytes(12) }],
      claims: [claim('desktop-and-browser', 'ram', 9), claim('search', 'ram', 3), claim('speech', 'vram', 1, true)],
    }),
    ReconcileCapacity: message(ReconcileCapacityResponseSchema, { success: true }),
    GetCapacityPolicy: message(GetCapacityPolicyResponseSchema, { success: true }),
    GetCapacityQueue: message(GetCapacityQueueResponseSchema, { success: true }),
    GetCapacityFootprints: message(GetCapacityFootprintsResponseSchema, { success: true }),
    machines: json([{ id: '', name: 'Studio PC', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' }]),
    connect: json({ bridge_available: true, enrollment_available: true, pending_requests: [], presets: [] }),
    'scenario-links': json({ url: 'https://compute-manager.example' }),
    health: json({ status: 'healthy', processor_active: true }),
  };
}

/** Opens one named state over an invented world, with no server. Only the development server ever loads this file. */
export async function startScene(name: string, options: URLSearchParams): Promise<() => void> {
  const pace = options.get('pace');
  const fixture = await createFixture(PLAN_SCENES[name] ?? name, pace === null ? {} : { pace: pace === 'still' ? Infinity : Number(pace) });
  const answers = readings(fixture.clock());
  const loading = PLAN_SCENES[name]?.loading === true;
  window.fetch = (input, init) => {
    if (loading) return new Promise(() => undefined);
    const url = new URL(input instanceof Request ? input.url : input, window.location.href);
    const answer = answers[url.pathname.split('/').at(-1) ?? ''];
    return Promise.resolve(answer?.(new Headers(init?.headers).get('Content-Type') ?? 'json') ?? Response.json({ error: 'Not part of this scene' }, { status: 404 }));
  };
  document.documentElement.dataset.scenes = Object.keys(PLAN_SCENES).join(' ');
  window.history.replaceState(null, '', fixture.path);
  startWith({ clients: fixture.clients, clock: fixture.clock, timeZone: fixture.timeZone, panels: fixture.panels });
  return () => { void fixture.play('en-US').then(() => { document.documentElement.dataset.scene = name; }); };
}
