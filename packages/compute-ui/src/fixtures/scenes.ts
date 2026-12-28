import type { MessageInitShape } from '@bufbuild/protobuf';
import type { ChangeSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { ComputeClients } from '../clients.js';
import type { PanelRequest } from '../context.js';
import type { Words } from '../words/index.js';
import type { FixtureControls } from './services.js';
import type { Machine, World } from './world.js';
import { stamp } from './convert.js';
import { LEFT_DISK, NOW, OFFERS, PARKED_MONTHLY, SETUP, dateAt } from './world.js';

/** Something a person would do once the page is there. A function finds a button by its words. */
export type Step =
  | { press: string | ((w: Words) => string); times?: number }
  | { choose: string; on: (w: Words) => string }
  | { key: string; on: string; times?: number }
  /** Waits for something the app shows once an answer arrives. */
  | { see: string }
  /** Something that happens elsewhere meanwhile. */
  | { meanwhile: (controls: FixtureControls) => void };

export interface Scene {
  /** The page it opens on. */
  path: string;
  dark?: boolean;
  /** Changes the invented world before anything is asked. */
  world?: (world: World) => void;
  /** Goes through the services, as a person's own changes would. */
  before?: (clients: ComputeClients, controls: FixtureControls) => Promise<string | undefined>;
  panels?: PanelRequest[];
  steps?: Step[];
  loading?: boolean;
  /** How fast things happen, for a scene that only exists once something finished. */
  pace?: number;
}

const machine = (world: World, id: string): Machine => {
  const found = world.machine(id);
  if (!found) throw new Error(`The invented world has no computer called ${id}`);
  return found;
};
const offer = (id: string) => {
  const found = OFFERS.find(o => o.id === id);
  if (!found) throw new Error(`Nothing called ${id} can be rented`);
  return found;
};
const job = (world: World, id: string, values: Partial<World['jobs'][number]>) => {
  const found = world.job(id);
  if (!found) throw new Error(`The invented world has no task called ${id}`);
  Object.assign(found, values);
};

const firstTime = (world: World) => {
  world.machines = world.machines.slice(0, 1);
  Object.assign(world, { jobs: [], places: [], past: [], ended: [], events: [], watcher: '', history: false, limit: undefined });
};
const stuck = (world: World) => {
  world.jobs = world.jobs.filter(j => j.on !== 'graphics');
  Object.assign(machine(world, 'graphics'), { state: 'stuck', end: NOW - 4, last: NOW - 4 });
};
const asks = (world: World) => {
  job(world, 'voice', { dur: 480, ask: world.usual(offer('g24'), 480) });
};
/** Something an agent wants to rent, that no task here is tied to. */
const asksToRent = (world: World, more: Partial<World['asks'][number]> = {}) => {
  world.allowed.Polar = 'rent';
  world.asks.push({
    id: 'ask-draw', who: 'Echo', at: NOW - 6, state: 'waiting', most: world.mostFor(offer('g24p'), 360), reason: 'It costs more than this agent may spend without asking.',
    change: { action: { case: 'rent', value: { offerId: 'g24p', name: 'Dubbing', term: { case: 'duration', value: { seconds: 6n * 3600n, nanos: 0 } } } } }, ...more,
  });
};
/** Nobody chose anything for these. The last ones are the sessions a person starts. */
const noAllowance = (world: World) => {
  world.agents = { Juno: { id: 'juno', on: false, spent: 0 }, Echo: { id: 'echo', on: false, spent: 0 }, 'Pilot sessions you start in Web Console, signed in': { id: 'sessions:pilot', on: false, spent: 0 } };
};
const allow = (world: World, spent: number) => {
  noAllowance(world);
  world.agents.Juno = { id: 'juno', on: true, limit: 10, above: 5, spent };
};
const neverStarts = (world: World) => {
  const m = world.rent(offer('g24'), 180);
  m.state = 'failed';
  world.soldOut.add('g24');
  job(world, 'voice', { on: m.id, start: NOW + SETUP });
};
const parked = (world: World) => {
  const m = machine(world, 'staging');
  if (m.month !== undefined) m.wasMonth = m.month;
  world.reprice(m, PARKED_MONTHLY);
  m.state = 'parked';
};
/** Runs every night, on a computer rented for it each time. */
const rentsEachNight = (world: World, needsYes: boolean) => {
  world.jobs.push({ id: 'restyle', name: 'Restyle new photos', kindId: 'pictures', on: '', start: 1560, dur: 90, cpu: 4, mem: 16, vram: 16, who: 'You', repeats: 'daily', skipped: needsYes ? [] : [1560 + 1440], takes: 'New photos', gives: 'Pictures', rents: { offer: 'g24', needsYes } });
};
const cameBack = (world: World) => { Object.assign(machine(world, 'macbook'), { state: 'away', lost: -3 * 1440 }); };
const lookOnly = (world: World) => { world.allowed.Harbor = 'look'; };

/** Reviews a change and agrees to it, the way the app does. */
const agree = async (clients: ComputeClients, change: MessageInitShape<typeof ChangeSchema>): Promise<string> => {
  const { review } = await clients.rental.reviewChange({ change });
  const { operation } = await clients.rental.applyChange({ digest: review?.digest ?? '', idempotencyKey: `scene-${review?.digest ?? ''}` });
  return operation?.computerId ?? '';
};
const getSmaller = async (clients: ComputeClients) => {
  const { savings } = await clients.costs.getMonth({});
  const change = savings.find(s => s.id === 'resize')?.change;
  if (change) await agree(clients, change);
  return undefined;
};

const plan = (request: Omit<Extract<PanelRequest, { kind: 'plan' }>, 'kind'> = {}): PanelRequest => ({ kind: 'plan', ...request });
const task = (id: string): PanelRequest => ({ kind: 'task', id });
const app = (name: string, id = ''): PanelRequest => ({ kind: 'app', name, id });
const one = (id: string) => `/computers/${id}`;
const TOO_BIG = { cores: 8, memoryGb: 256, graphicsGb: 96, minutes: 120 };
const FAST = 0.05;

/** Every state worth looking at, by the name its picture has. */
export const SCENES: Record<string, Scene> = {
  'home': { path: '/' },
  'home-list': { path: '/?view=list' },
  'home-ended': { path: '/?show=ended' },
  'home-night': { path: '/', dark: true },
  'home-look': { path: '/', world: w => { lookOnly(w); w.watcher = ''; } },
  'own': { path: one('studio') },
  'own-quiet': { path: one('macbook') },
  'hour': { path: one('graphics') },
  'hour-short': { path: one('graphics'), steps: [{ press: w => w.until.sooner, times: 5 }] },
  'hour-long': { path: one('graphics'), steps: [{ press: w => w.until.later, times: 4 }] },
  'month': { path: one('tests') },
  'month-soon': { path: one('tests'), before: getSmaller },
  'idle': { path: one('staging') },
  'site': { path: one('web') },
  'one-night': { path: one('graphics'), dark: true },
  'end-joining': { path: '/', world: w => { w.allowed.Polar = 'rent'; }, before: async clients => one(await agree(clients, { action: { case: 'rent', value: { offerId: 'g48', name: 'Two graphics', term: { case: 'duration', value: { seconds: 3n * 3600n, nanos: 0 } } } } })), panels: [{ kind: 'end', computerId: 'new1' }] },
  'more-prices': { path: '/get-more', world: w => { w.pricesMissing = ['Cobalt', 'Kite']; } },
  'end-disk': { path: one('graphics'), world: w => { w.staying = [{ name: 'Photos', month: 4 }, { name: '203.0.113.9' }]; }, panels: [{ kind: 'end', computerId: 'graphics' }] },
  'more-unpriced': { path: '/get-more?open=g16', world: w => { w.connect('Cobalt', 'look'); const db = machine(w, 'db'); delete db.month; delete db.bill; } },
  'new': { path: '/', world: w => { w.allowed.Polar = 'rent'; }, before: async clients => one(await agree(clients, { action: { case: 'rent', value: { offerId: 'g48', name: 'Two graphics', term: { case: 'duration', value: { seconds: 3n * 3600n, nanos: 0 } } } } })) },
  'ending': {
    path: one('graphics'),
    before: async (clients, controls) => {
      await agree(clients, { computerId: 'graphics', action: { case: 'endNow', value: { copyFiles: true } } });
      controls.filesAreHome();
      return undefined;
    },
  },
  'leaving': { path: one('tests'), world: w => { job(w, 'webtests', { start: NOW - 5 }); }, before: async clients => { await agree(clients, { computerId: 'tests', action: { case: 'endAfterTasks', value: { copyFiles: true } } }); return undefined; } },
  'parked': { path: one('staging'), world: parked },
  'found': { path: one('db'), world: w => { w.connect('Cobalt', 'look'); } },
  'unknown': { path: one('nothing') },
  'end-hour': { path: one('graphics'), panels: [{ kind: 'end', computerId: 'graphics' }] },
  'end-stop': { path: one('graphics'), panels: [{ kind: 'end', computerId: 'graphics' }], steps: [{ press: w => w.end.stopNow(1) }, { press: '.vc-dr [role=switch]' }] },
  'end-site': { path: one('web'), panels: [{ kind: 'end', computerId: 'web' }] },
  'end-month': { path: one('tests'), panels: [{ kind: 'end', computerId: 'tests' }] },
  'end-park': { path: one('staging'), panels: [{ kind: 'end', computerId: 'staging', park: true }] },
  'end-own-busy': { path: one('macbook'), world: w => { job(w, 'papers', { on: 'macbook' }); }, panels: [{ kind: 'end', computerId: 'macbook' }] },
  'end-own-unknown': { path: one('macbook'), world: w => { w.servesTasks = false; }, panels: [{ kind: 'end', computerId: 'macbook' }] },
  'end-own': { path: one('macbook'), panels: [{ kind: 'end', computerId: 'macbook' }] },
  'receipt-disk': { path: '/?show=ended', world: w => { const e = w.ended.find(x => x.id === 'e1'); if (e) Object.assign(e, { copied: true, disk: { name: 'Old data', month: 4 } }); }, panels: [{ kind: 'receipt', rentalId: 'e1' }] },
  'receipt': { path: '/?show=ended', panels: [{ kind: 'receipt', rentalId: 'e1' }] },
  'stuck': { path: '/', world: stuck, panels: [{ kind: 'stuck', computerId: 'graphics' }] },
  'one-stuck': { path: one('graphics'), world: stuck },
  'one-away': { path: one('tests'), world: w => { Object.assign(machine(w, 'tests'), { state: 'away', lost: 818 }); } },
  'one-failed': { path: one('new1'), world: neverStarts },
  'rename': { path: one('web'), panels: [app('rename', 'web')] },
  'watcher': { path: '/accounts', panels: [app('watcher')] },
  'activity': { path: '/', panels: [{ kind: 'activity' }] },
  'more': { path: '/get-more' },
  'more-open': { path: '/get-more?open=g16' },
  'more-keep': { path: '/get-more?for=site&open=small' },
  'more-over': { path: '/get-more?keep=1&open=g24' },
  'more-none': { path: '/get-more?graphics=96&memory=256' },
  'more-look': { path: '/get-more?open=g16', world: lookOnly },
  'more-night': { path: '/get-more', dark: true },
  'costs': { path: '/costs' },
  'costs-sure': { path: '/costs', steps: [{ press: '[data-saving="smaller"] .vc-link' }] },
  'costs-day': { path: '/costs', steps: [{ key: 'ArrowLeft', on: '[role=slider]', times: 4 }] },
  'costs-clear': {
    path: '/costs',
    world: w => {
      machine(w, 'staging').neverSuggest = true;
      const disk = w.past.find(p => p.id === LEFT_DISK)?.bill[0];
      if (disk) disk.to = 18;
    },
    before: getSmaller,
  },
  'costs-none': { path: '/costs', world: firstTime },
  'costs-night': { path: '/costs', dark: true },
  'costs-key': { path: '/costs', world: w => { w.badKey = 'Kite'; } },
  'accounts': { path: '/accounts' },
  'accounts-over': { path: '/accounts', world: w => { w.limit = 60; } },
  'accounts-none': { path: '/accounts', world: firstTime },
  'plan': { path: '/', panels: [plan()] },
  'plan-tune': { path: '/', panels: [plan()], steps: [{ press: w => w.plan.change }] },
  'plan-guess': { path: '/', panels: [plan({ kindId: '' })] },
  'plan-tried': { path: '/', panels: [plan({ kindId: '' })], pace: FAST, steps: [{ press: '.vc-field input' }, { key: 'python train.py', on: '.vc-field input' }, { press: w => w.plan.tryIt }, { see: '.vc-src:not(.vc-guess)' }] },
  'plan-chat': { path: '/', panels: [plan()], steps: [{ press: '.vc-chips button:nth-child(3)' }, { choose: 'pelican', on: () => 'Which model' }] },
  'plan-site': { path: '/', panels: [plan({ kindId: 'site' })] },
  'plan-at': { path: '/', panels: [plan()], steps: [{ press: w => w.plan.atTime }, { choose: '2', on: w => w.plan.repeat }] },
  'plan-more': { path: '/', panels: [plan()], steps: [{ press: w => w.plan.moreToRent }] },
  'plan-rent': { path: '/', panels: [plan({ rent: true })] },
  'plan-want': { path: '/', panels: [plan({ computerId: 'macbook' })] },
  'plan-none': { path: '/', panels: [plan({ needs: TOO_BIG })] },
  'plan-over': { path: '/', world: w => { w.limit = 130; }, panels: [plan({ rent: true, needs: { cores: 8, memoryGb: 32, graphicsGb: 12, minutes: 1440 } })] },
  'plan-look': { path: '/', world: lookOnly, panels: [plan({ rent: true })] },
  'plan-join': { path: '/', world: w => { w.places = []; }, panels: [plan({ rent: true })] },
  'plan-ask': { path: '/', world: asks, panels: [plan({ taskId: 'voice' })] },
  'ask': { path: '/', world: asksToRent, panels: [app('ask', 'ask-draw')] },
  'ask-home': { path: '/', world: asksToRent },
  'ask-signed-out': { path: '/', world: w => { asksToRent(w); w.session = 'signed_out'; }, panels: [app('ask', 'ask-draw')] },
  'ask-never-allowed': { path: '/', world: w => { noAllowance(w); asksToRent(w, { reason: 'A person has not allowed this agent to spend. They have been asked about this one.' }); }, panels: [app('ask', 'ask-draw')] },
  'ask-dearer': { path: '/', world: asksToRent, before: (_, controls) => { controls.raisePrices(1.1); return Promise.resolve(undefined); }, panels: [app('ask', 'ask-draw')] },
  'ask-late': { path: '/', world: w => { asksToRent(w, { expired: true, at: NOW - 1450 }); }, panels: [app('ask', 'ask-draw')] },
  'ask-over': { path: '/', world: w => { asksToRent(w, { state: 'late', at: NOW - 1450 }); }, panels: [app('ask', 'ask-draw')] },
  'one-ask': { path: one('graphics'), world: w => { asksToRent(w, { most: 1.92, change: { computerId: 'graphics', action: { case: 'changeEnd', value: { endsAt: stamp((w.machine('graphics')?.end ?? NOW) + 60) } } } }); } },
  'agents-none': { path: '/accounts', world: noAllowance },
  'agents-one': { path: '/accounts', world: w => { allow(w, 3.1); } },
  'agents-used': { path: '/accounts', world: w => { allow(w, 10); } },
  'agents-away': { path: '/accounts', world: w => { w.treasury = 'away'; } },
  'plan-find': { path: '/', panels: [plan({ taskId: 'voice' })] },
  'task-live': { path: '/', panels: [task('tag')] },
  'task-always': { path: '/', panels: [task('shop')] },
  'task-sure': { path: '/', panels: [task('shop')], steps: [{ press: w => w.task.stopIt }] },
  'task-did': { path: '/', panels: [task('clean')] },
  'task-wait': { path: '/', panels: [task('voice')] },
  'task-cannot-start': {
    path: '/', panels: [task('backup')],
    world: w => { for (const j of w.jobs) if (j.id === 'backup') Object.assign(j, { kept: 'here', why: 'This computer is set to run no tasks. Change it on its page in Compute Manager.' }); },
  },
  'task-every': { path: '/', panels: [task('backup')] },
  'task-cost': {
    path: '/',
    world: w => {
      w.jobs.push({ id: 'x', name: 'Extra pictures', kindId: 'pictures', on: 'graphics', start: 985, dur: 60, cpu: 4, mem: 8, vram: 12, who: 'You', repeats: '', skipped: [], takes: 'Scenes', gives: 'Pictures' });
      w.settle(w.machine('graphics'));
    },
    panels: [{ kind: 'task', id: 'x', startAt: dateAt(1080) }],
  },
  'door-rent': { path: '/get-more?open=g16', world: w => { w.session = 'signed_out'; } },
  'door-home': { path: '/get-more?open=g16', world: w => { w.session = 'signed_out'; w.away = true; } },
  'door-sign-in': { path: '/get-more?open=g16', world: w => { w.session = 'signed_out'; }, panels: [{ kind: 'sign-in' }] },
  'door-code': { path: '/get-more?open=g16', world: w => { w.session = 'code_needed'; }, panels: [{ kind: 'sign-in' }] },
  'door-first': { path: '/get-more?open=g16', world: w => { w.session = 'no_account'; }, panels: [{ kind: 'sign-in' }] },
  'door-not-owner': { path: '/get-more?open=g16', world: w => { w.session = 'not_owner'; }, panels: [{ kind: 'sign-in' }] },
  'door-away': { path: '/get-more?open=g16', world: w => { w.session = 'unavailable'; }, panels: [{ kind: 'sign-in' }] },
  'door-new-password': { path: '/accounts', world: w => { w.newPassword = true; }, panels: [{ kind: 'sign-in' }] },
  'files-late': { path: one('graphics'), world: w => { Object.assign(machine(w, 'graphics'), { end: NOW + 2, last: NOW + 2 }); w.jobs = w.jobs.filter(j => j.on !== 'graphics'); } },
  'home-old-monitor': { path: '/', world: w => { w.servesTasks = false; } },
  'more-old-monitor': { path: '/get-more', world: w => { w.servesTasks = false; } },
  'one-unwatched': { path: one('graphics'), world: w => { w.watcher = ''; } },
  'files-off': { path: '/get-more?open=g16', world: w => { w.watcher = ''; } },
  'task-go-on': { path: '/', world: w => { rentsEachNight(w, true); }, panels: [{ kind: 'task', id: 'restyle', goOn: true }] },
  'task-skipped': { path: '/', world: w => { rentsEachNight(w, false); }, panels: [task('restyle')] },
  'home-rounds': { path: '/', world: w => { rentsEachNight(w, true); w.jobs.push({ id: 'dub', name: 'Dub the lessons', kindId: '', on: '', start: 1500, dur: 60, cpu: 4, mem: 16, vram: 16, who: 'You', repeats: 'daily', skipped: [], rents: { offer: 'g24', needsYes: false }, missed: 60 }); } },
  'one-like': { path: one('studio'), world: w => { cameBack(w); machine(w, 'studio').like = 'macbook'; w.unread = ['video-studio']; } },
  'one-look-only': { path: one('macbook'), world: w => { machine(w, 'macbook').ownLimit = 'look-only'; } },
  'one-look-only-here': { path: one('macbook'), world: w => { machine(w, 'macbook').readOnly = true; } },
  'one-operate': { path: one('macbook'), world: w => { machine(w, 'macbook').ownLimit = 'operate'; } },
  'plan-held': { path: '/', world: w => { for (const m of w.machines) m.heldUp = true; }, panels: [plan()] },
  'one-needs-you': { path: one('db'), world: w => { w.connect('Cobalt', 'look'); Object.assign(machine(w, 'db'), { settingUp: 'tasks', waitsForYou: true }); } },
  'again-rent': { path: '/get-more?open=g16', steps: [{ see: '.vc-deal .vc-b-go:enabled' }, { meanwhile: c => { c.turnDownNextPress(); } }, { press: '.vc-deal .vc-b-go' }, { see: '.vc-deal [role=alert]' }] },
  'again-price': { path: '/get-more?open=g16', steps: [{ see: '.vc-deal .vc-b-go:enabled' }, { meanwhile: c => { c.raisePrices(1.5); } }, { press: '.vc-deal .vc-b-go' }, { see: '.vc-deal [role=status]' }, { see: '.vc-deal .vc-b-go:enabled' }] },
  'again-plan': { path: '/', panels: [plan({ rent: true })], steps: [{ see: '.vc-dr footer .vc-b-go:enabled' }, { meanwhile: c => { c.turnDownNextPress(); } }, { press: '.vc-dr footer .vc-b-go' }, { see: '.vc-dr footer [role=alert]' }] },
  'costs-zone': { path: '/costs', world: w => { w.zone = 'Europe/Amsterdam'; } },
  'accounts-signed-out': { path: '/accounts', world: w => { w.session = 'signed_out'; } },
  'costs-address': { path: '/costs', world: w => { w.leftAddress = true; } },
  'link-again': { path: '/', world: cameBack, before: (_, controls) => { controls.someoneJoins('macbook'); return Promise.resolve(undefined); }, panels: [{ kind: 'connect' }] },
  'link': { path: '/', panels: [{ kind: 'connect' }] },
  'link-words': { path: '/', before: (_, controls) => { controls.someoneJoins(); return Promise.resolve(undefined); }, panels: [{ kind: 'connect' }] },
  'link-no': { path: '/', before: (_, controls) => { controls.someoneJoins(); return Promise.resolve(undefined); }, panels: [{ kind: 'connect' }], steps: [{ press: w => w.connect.no }] },
  'account': { path: '/', panels: [app('account')] },
  'account-one': { path: '/', panels: [app('account', 'cobalt')] },
  'account-kite': { path: '/', panels: [app('account', 'kite')], steps: [{ press: '.vc-dr .vc-link' }] },
  'account-found': { path: '/', pace: FAST, panels: [app('account', 'cobalt')], steps: [{ press: '.vc-dr footer .vc-b-go' }, { press: '.vc-dr footer .vc-b-go' }, { see: '.vc-dr .vc-fate' }] },
  'accounts-unpriced': { path: '/accounts', world: w => { w.connect('Cobalt', 'look'); const db = machine(w, 'db'); delete db.month; delete db.bill; } },
  'account-away': { path: '/accounts', world: w => { w.keyPage = 'here'; }, panels: [app('account', 'cobalt')] },
  'account-back': { path: '/accounts?account=cobalt&allow=look&key=saved', world: w => { w.connect('Cobalt', 'look'); } },
  'account-back-none': { path: '/accounts?account=cobalt&allow=look&key=none', world: w => { w.noKey = 'Cobalt'; } },
  'door-see': { path: '/accounts', world: w => { w.session = 'signed_out'; }, panels: [{ kind: 'sign-in', reason: 'see' }] },
  'door-change': { path: '/accounts', world: w => { w.session = 'signed_out'; }, panels: [{ kind: 'sign-in', reason: 'change' }] },
  'scene-first-time': { path: '/', world: firstTime },
  'scene-still-loading': { path: '/', loading: true },
  'scene-a-computer-stops-answering': { path: '/', world: w => { Object.assign(machine(w, 'tests'), { state: 'away', lost: 818 }); } },
  'scene-a-rental-wont-end': { path: '/', world: stuck },
  'scene-a-rental-never-starts': { path: '/', world: neverStarts },
  'scene-sold-out': { path: '/get-more?for=train', world: w => { w.soldOut.add('g24').add('g16'); } },
  'scene-a-task-runs-out-of-memory': { path: '/', world: w => { job(w, 'tag', { over: 'failed', dur: 44, start: 802 }); }, panels: [task('tag')] },
  'scene-a-task-runs-long': {
    path: '/',
    world: w => {
      job(w, 'photos', { long: true, start: 640, dur: 205 });
      Object.assign(machine(w, 'graphics'), { start: 630, end: 900, last: 900 });
    },
  },
  'scene-an-agent-asks-to-spend': { path: '/', world: asks },
  'scene-a-provider-locks-us-out': { path: '/accounts', world: w => { w.badKey = 'Kite'; } },
  'scene-thirty-computers': { path: '/', world: w => { w.addMany(); w.limit = 300; } },
};
