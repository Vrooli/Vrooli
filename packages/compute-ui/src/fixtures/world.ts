import type { MessageInitShape } from '@bufbuild/protobuf';
import type { ChangeSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Session } from '../door.js';

/**
 * An invented set of computers, tasks and money, with rules that behave like
 * the real ones, so every screen can be opened and used without a server.
 * Times are minutes from midnight on Thursday 18 June 2026, in New York.
 */
export const ZONE = 'America/New_York';
const MIDNIGHT = Date.UTC(2026, 5, 18, 4);
export const NOW = 860;
export const TODAY = 18;
export const DAYS_IN_MONTH = 30;
/** Minutes before a rented computer is ready. */
export const SETUP = 5;
/** What a parked computer costs a month, and how long it takes to bring back. */
export const PARKED_MONTHLY = 2.4;
export const BACK_MINUTES = 10;

export const dateAt = (minutes: number): Date => new Date(MIDNIGHT + minutes * 60_000);
export const minutesAt = (date: Date): number => Math.round((date.getTime() - MIDNIGHT) / 60_000);

export type Provider = 'Harbor' | 'Kite' | 'Polar' | 'Northline' | 'Cobalt' | 'Meridian';
export const PROVIDERS: readonly Provider[] = ['Harbor', 'Kite', 'Polar', 'Northline', 'Cobalt', 'Meridian'];
export type Allowed = 'look' | 'rent';

/** What a computer costs, for a stretch of days in the month. */
export interface Bill { price: number; spare: number; from: number; to?: number }

export interface Machine {
  id: string;
  name: string;
  kind: 'own' | 'hour' | 'month';
  provider?: Provider;
  hw: string;
  os: string;
  cores: number;
  mem: number;
  gpu?: string;
  vram: number;
  /** Used and whole, in terabytes. */
  disk: [number, number];
  base: { cpu: number; mem: number; vram: number };
  sm?: boolean;
  settingUp?: 'tasks' | 'system_monitor';
  /** Setting it up waits for something only a person can do. */
  waitsForYou?: boolean;
  /** Its files are erased at the end, because a person said so. */
  erases?: boolean;
  /** An older computer this one may be, by its id. */
  like?: string;
  here?: boolean;
  rate?: number;
  month?: number;
  start?: number;
  ready?: number;
  end?: number;
  last?: number;
  /** Ends when its tasks do. */
  done?: boolean;
  unit?: number;
  bill?: Bill[];
  idle?: number;
  found?: boolean;
  /** Joined to nothing, so it can't run tasks. */
  bare?: boolean;
  neverRun?: boolean;
  /** Joined, and only to be looked at. */
  readOnly?: boolean;
  /** What a person at that computer allows this one to do there. */
  ownLimit?: 'look-only' | 'operate';
  /** Its programs wait for memory at this moment. */
  heldUp?: boolean;
  agentsBarred?: boolean;
  neverSuggest?: boolean;
  smaller?: boolean;
  going?: { how: 'end' | 'park' | 'remove'; copy: boolean };
  state?: 'new' | 'returning' | 'ending' | 'parking' | 'parked' | 'stuck' | 'failed' | 'away' | 'ended';
  lost?: number;
  wasMonth?: number;
}

export type Repeats = '' | 'daily' | 'weekdays' | 'weekly';
export interface Job {
  id: string;
  name: string;
  kindId: string;
  /** Computer id, or empty while it needs one. */
  on: string;
  start: number;
  dur: number;
  always?: boolean;
  cpu: number;
  mem: number;
  vram: number;
  who: string;
  repeats: Repeats;
  /** Rounds left out, by their start. */
  skipped: number[];
  takes?: string;
  gives?: string;
  over?: 'done' | 'failed' | 'stopped';
  finished?: number;
  long?: boolean;
  why?: string;
  /** Its computer is on and may not run it: sent back to wait here, or kept from starting over there. */
  kept?: 'here' | 'there';
  /** An agent asks to spend this. */
  ask?: number;
  /** What each further round costs. */
  each?: number;
  command?: string[];
  /** A computer is rented for each round, and gone in between. */
  rents?: { offer: string; needsYes: boolean };
  /** A round that got no computer. */
  missed?: number;
}

/** Someone who can spend. One nobody chose anything for has no amounts at all. */
export interface AgentData { id: string; on: boolean; limit?: number; above?: number; spent: number }

/** Something an agent wants, that waits for a yes. */
export interface AskData {
  id: string;
  who: string;
  change: MessageInitShape<typeof ChangeSchema>;
  /** What it said it would cost at most. */
  most: number;
  reason: string;
  at: number;
  state: 'waiting' | 'yes' | 'no' | 'late';
  /** Its time is up, and nothing has said so yet. */
  expired?: boolean;
}

export interface Ended {
  /** A disk that stayed at the provider. */
  disk?: { name: string; month: number };
  id: string;
  machine: Machine;
  tasks: string[];
  start: number | undefined;
  at: number;
  cost: number;
  most: number;
  gone: number;
  copied: boolean;
  back?: string;
}

export interface OfferData {
  id: string;
  name: string;
  provider: Provider;
  hw: string;
  cores: number;
  mem: number;
  gpu?: string;
  vram: number;
  rate: number;
  month: number;
  /** The shortest time the provider bills for, in minutes. */
  unit: number;
}

export interface Event { id: string; kind: string; subjectId: string; name: string; provider?: string; amount?: number; at: number; detail?: string; by?: string }

const machines = (): Machine[] => [
  { id: 'studio', name: 'Studio PC', kind: 'own', hw: 'tower', os: 'Linux', cores: 24, mem: 64, gpu: 'RTX 4080', vram: 16, disk: [1.24, 2], base: { cpu: 2.1, mem: 12, vram: 1 }, sm: true, here: true },
  { id: 'macbook', name: 'MacBook', kind: 'own', hw: 'laptop', os: 'macOS', cores: 10, mem: 32, vram: 0, disk: [0.41, 1], base: { cpu: 1.1, mem: 15, vram: 0 } },
  { id: 'graphics', name: 'Graphics box', kind: 'hour', provider: 'Harbor', hw: 'gpu', os: 'Linux', cores: 16, mem: 64, gpu: 'RTX 4090', vram: 24, disk: [0.09, 0.5], base: { cpu: 0.3, mem: 3, vram: 0 }, rate: 0.92, start: 770, end: 990, last: 1045, done: true, sm: true },
  { id: 'web', name: 'Web server', kind: 'month', provider: 'Northline', hw: 'blade', os: 'Linux', cores: 2, mem: 4, vram: 0, disk: [0.011, 0.04], base: { cpu: 0.1, mem: 0.6, vram: 0 }, month: 14, bill: [{ price: 14, spare: 0, from: 0 }] },
  { id: 'tests', name: 'Test runner', kind: 'month', provider: 'Kite', hw: 'rack', os: 'Linux', cores: 8, mem: 32, vram: 0, disk: [0.06, 0.2], base: { cpu: 0.2, mem: 2, vram: 0 }, month: 48, bill: [{ price: 48, spare: 29, from: 0 }] },
  { id: 'staging', name: 'Old staging', kind: 'month', provider: 'Polar', hw: 'cabinet', os: 'Linux', cores: 4, mem: 8, vram: 0, disk: [0.02, 0.08], base: { cpu: 0.1, mem: 0.9, vram: 0 }, month: 28, idle: 23, bill: [{ price: 28, spare: 28, from: 0 }] },
];
const DATABASE: Machine = { id: 'db', name: 'Shop database', kind: 'month', found: true, provider: 'Cobalt', hw: 'blade', os: 'Linux', cores: 2, mem: 8, vram: 0, disk: [0.031, 0.08], bare: true, base: { cpu: 0.4, mem: 5, vram: 0 }, month: 22, bill: [{ price: 22, spare: 0, from: 0 }] };

const job = (values: Partial<Job> & Pick<Job, 'id' | 'name' | 'on' | 'start' | 'dur' | 'cpu' | 'mem' | 'vram' | 'who'>): Job => ({ kindId: '', repeats: '', skipped: [], ...values });
const jobs = (): Job[] => [
  job({ id: 'tag', name: 'Tag 4,000 photos', on: 'studio', start: 790, dur: 150, cpu: 7, mem: 14, vram: 11, who: 'You', takes: 'Photos', gives: 'Tags' }),
  job({ id: 'photos', name: 'Product photos in 3D', on: 'graphics', start: 775, dur: 205, cpu: 9, mem: 40, vram: 21, who: 'You', takes: 'Scenes', gives: '22 photos' }),
  job({ id: 'shop', name: 'Cedar shop website', on: 'web', always: true, start: 860 - 41 * 1440, dur: 1e6, cpu: 0.3, mem: 1.4, vram: 0, who: 'You' }),
  job({ id: 'installers', name: 'Build the installers', on: 'studio', start: 1020, dur: 50, cpu: 16, mem: 20, vram: 0, who: 'Juno', takes: 'Code', gives: '3 installers' }),
  job({ id: 'webtests', name: 'Website tests', on: 'tests', start: 1080, dur: 25, cpu: 2, mem: 7, vram: 0, who: 'Juno', repeats: 'daily', takes: 'Code', gives: 'Report' }),
  job({ id: 'papers', name: 'Read 900 papers', on: 'studio', start: 1260, dur: 240, cpu: 4, mem: 24, vram: 12, who: 'Echo', takes: 'Papers', gives: 'Notes' }),
  job({ id: 'browsers', name: 'Check ten browsers', on: 'tests', start: 1290, dur: 35, cpu: 3, mem: 9, vram: 0, who: 'Juno', takes: 'Code', gives: 'Report' }),
  job({ id: 'backup', name: 'Nightly backup', on: 'studio', start: 1560, dur: 40, cpu: 3, mem: 4, vram: 0, who: 'You', repeats: 'daily', takes: 'Your files', gives: 'Backup' }),
  job({ id: 'voice', name: 'Train the voice model', on: '', start: 0, dur: 180, cpu: 8, mem: 48, vram: 24, who: 'Juno', takes: 'Recordings, 6.2 GB', gives: 'Voice model' }),
  job({ id: 'clean', name: 'Clean up a recording', on: 'studio', start: 646, dur: 42, cpu: 4, mem: 8, vram: 8, who: 'Echo', over: 'done', finished: 688, gives: 'Clean recording' }),
];

export const OFFERS: readonly OfferData[] = [
  { id: 'small', name: 'Small', provider: 'Kite', hw: 'mini', cores: 4, mem: 8, vram: 0, rate: 0.05, month: 12, unit: 60 },
  { id: 'medium', name: 'Medium', provider: 'Northline', hw: 'blade', cores: 8, mem: 32, vram: 0, rate: 0.13, month: 39, unit: 1 },
  { id: 'large', name: 'Large', provider: 'Kite', hw: 'rack', cores: 32, mem: 128, vram: 0, rate: 0.61, month: 236, unit: 60 },
  { id: 'g16', name: 'Graphics 16', provider: 'Harbor', hw: 'gpu', cores: 12, mem: 48, gpu: 'RTX 4080', vram: 16, rate: 0.54, month: 318, unit: 1 },
  { id: 'g24', name: 'Graphics 24', provider: 'Harbor', hw: 'gpu', cores: 16, mem: 64, gpu: 'RTX 4090', vram: 24, rate: 0.92, month: 540, unit: 1 },
  { id: 'g24p', name: 'Graphics 24', provider: 'Polar', hw: 'gpu', cores: 24, mem: 96, gpu: 'RTX 4090', vram: 24, rate: 1.08, month: 610, unit: 1 },
  { id: 'g48', name: 'Two graphics', provider: 'Polar', hw: 'quad', cores: 32, mem: 128, gpu: '2 × RTX 4090', vram: 48, rate: 1.86, month: 1090, unit: 1 },
  { id: 'g96', name: 'Four graphics', provider: 'Harbor', hw: 'quad', cores: 48, mem: 256, gpu: '4 × RTX 4090', vram: 96, rate: 3.52, month: 2060, unit: 1 },
];
export const SMALLER = { id: 'tests-smaller', month: 19 };

const ended = (): Ended[] => {
  const was = (name: string, offerId: string): Machine => {
    const offer = OFFERS.find(o => o.id === offerId);
    if (!offer) throw new Error(`No offer ${offerId}`);
    return { id: name, name, kind: 'hour', provider: offer.provider, hw: offer.hw, os: 'Linux', cores: offer.cores, mem: offer.mem, ...(offer.gpu ? { gpu: offer.gpu } : {}), vram: offer.vram, rate: offer.rate, disk: [0.004, 0.2], base: { cpu: 0.1, mem: 0.8, vram: 0 } };
  };
  return [
    { id: 'e1', machine: was('Graphics 24', 'g24'), tasks: ['Read 400 papers'], at: -390, start: -593, cost: 3.12, most: 3.9, gone: -388, copied: true },
    { id: 'e2', machine: was('Graphics 16', 'g16'), tasks: ['Clean up a recording'], at: -2010, start: -2299, cost: 2.6, most: 3.25, gone: -2009, copied: true },
  ];
};

/** Earlier rentals by the hour, for each day of June before today. */
const HOURLY = [0, 2.1, 0, 3.4, 1.2, 0, 0, 4.6, 2.8, 0, 3.1, 0, 1.9, 5.2, 0, 2.6, 3.12];
const EARLIER_RENTALS = 10;

export interface Asked { cpu: number; mem: number; vram: number; dur: number; always: boolean; repeats: Repeats; who: string }
export interface Reason { kind: string; needs?: number; has?: number; at?: number }
export interface Spot { machine: Machine; start: number; end: number; cost: number; most: number }
export type Placed = Spot | { machine: Machine; why: Reason };
export interface RentSpot { offer: OfferData; start: number; end: number; cost: number; most: number; rounds: number }

const sum = <T>(list: readonly T[], of: (item: T) => number): number => list.reduce((total, item) => total + of(item), 0);
const slack = (minutes: number) => Math.ceil(minutes * 0.25 / 5) * 5;
const cents = (n: number) => Math.round(n * 100) / 100;
export const isSpot = (placed: Placed): placed is Spot => 'start' in placed;
type Part = 'cpu' | 'mem' | 'vram';
const PARTS: readonly Part[] = ['cpu', 'mem', 'vram'];

/** Named the way the server names what is left at a provider. */
export const LEFT_DISK = 'leftover:kite/disk/backup';
export const LEFT_ADDRESS = 'leftover:kite/address/198.51.100.7';

export class World {
  machines = machines();
  jobs = jobs();
  ended = ended();
  /** Hourly rentals that ended while this was open. */
  finished: { cost: number; provider: Provider | undefined }[] = [];
  /** Monthly things no longer listed that still count toward the month. */
  past: { id: string; name: string; provider: Provider; bill: Bill[] }[] = [{ id: LEFT_DISK, name: 'Backup disk', provider: 'Kite', bill: [{ price: 6, spare: 6, from: 0 }] }];
  history = true;
  places: Provider[] = ['Harbor', 'Kite', 'Polar', 'Northline'];
  allowed: Partial<Record<Provider, Allowed>> = { Harbor: 'rent', Kite: 'rent', Polar: 'look', Northline: 'rent' };
  badKey: Provider | undefined;
  /** Asked for a key, and came back without one. */
  noKey: Provider | undefined;
  /** Whose prices could not be read. */
  pricesMissing: Provider[] = [];
  /** What a person added at the provider, which an end leaves there. */
  staying: { name: string; month?: number }[] = [];
  /** Where a key is typed: on a page at this address, or on one that opens beside it. */
  keyPage: 'here' | 'beside' = 'beside';
  aside: Partial<Record<Provider, { machines: Machine[]; jobs: Job[] }>> = {};
  soldOut = new Set<string>();
  watcher = 'web';
  /** An address of our own ended rental that still costs money. */
  leftAddress = false;
  /** Where this installation counts its months. */
  zone = ZONE;
  /** Who is asking. The invented owner is signed in unless a scene says otherwise. */
  session: Session['state'] = 'proven';
  /** Another device at home: it may look, and the server keeps back what only the person may see. */
  away = false;
  /** Reached in a way that proves the owner without a password. */
  newPassword = false;
  /** Apps whose tasks can't be read. */
  unread: string[] = [];
  /** False while System Monitor is a version that knows nothing of tasks. */
  servesTasks = true;
  limit: number | undefined = 200;
  /** What agents may spend, by the name a person knows them by. */
  agents: Record<string, AgentData> = { Juno: { id: 'juno', on: true, limit: 10, above: 5, spent: 3.1 }, Echo: { id: 'echo', on: true, limit: 15, above: 5, spent: 6.24 } };
  /** What agents asked for, apart from what their tasks need. */
  asks: AskData[] = [];
  /** Counts what agents spend. */
  treasury: 'there' | 'away' = 'there';
  notices = { needsYou: true, rentalEnded: true, savings: false };
  events: Event[] = [{ id: 'c', kind: 'ended', subjectId: 'e1', name: 'Graphics 24', provider: 'Harbor', amount: 3.12, at: -388, by: 'this_computer' }];
  private made = 0;

  machine(id: string): Machine | undefined { return this.machines.find(m => m.id === id); }
  job(id: string): Job | undefined { return this.jobs.find(j => j.id === id); }
  fresh(prefix: string): string { return `${prefix}${String(++this.made)}`; }
  get here(): Machine | undefined { return this.machines.find(m => m.here); }

  keep(): () => void {
    const { machines: m, jobs: j, ended: e, finished, past, places, allowed, badKey, aside, watcher, leftAddress, agents, events } = this;
    const saved = structuredClone({ machines: m, jobs: j, ended: e, finished, past, places, allowed, badKey, aside, watcher, leftAddress, agents, events });
    return () => { Object.assign(this, saved); };
  }

  record(kind: string, subject: { id: string; name: string; provider?: Provider | undefined }, more: Partial<Event> = {}): void {
    this.events.unshift({ id: this.fresh('l'), kind, subjectId: subject.id, name: subject.name, ...(subject.provider ? { provider: subject.provider } : {}), at: NOW, by: 'person', ...more });
  }

  // ---- what is where, and when ----

  end(j: Job): number { return j.long ? Math.max(j.start + j.dur, NOW + 15) : j.start + j.dur; }
  live(j: Job): boolean { return j.on !== '' && !j.over && (j.always === true || (j.start <= NOW && this.end(j) > NOW)); }
  at(id: string): Job[] { return this.jobs.filter(j => j.on === id && !j.over).sort((a, b) => a.start - b.start); }
  down(m: Machine): boolean { return m.state !== undefined && ['away', 'ending', 'stuck', 'failed', 'parking', 'parked'].includes(m.state); }
  known(m: Machine): boolean { return !(m.state && ['away', 'failed', 'new', 'returning', 'parking', 'parked'].includes(m.state)); }
  running(m: Machine): Job[] { return this.at(m.id).filter(j => this.live(j)); }

  /** Whether a repeating task comes round again this many days later. */
  private comes(j: Pick<Job, 'repeats' | 'start'>, days: number): boolean {
    if (j.repeats === 'daily') return true;
    // The eighteenth is a Thursday, so two days later is Saturday.
    if (j.repeats === 'weekdays') return ![2, 3].includes((Math.floor(j.start / 1440) + days) % 7);
    return days % 7 === 0;
  }
  rounds(j: Pick<Job, 'repeats' | 'start' | 'skipped'>): number[] {
    if (!j.repeats) return [];
    return [1, 2, 3, 4, 5, 6, 7].filter(day => this.comes(j, day)).map(day => j.start + day * 1440).filter(start => !j.skipped.includes(start));
  }
  /** When it comes round again before the month ends. */
  roundsLeft(j: Pick<Job, 'repeats' | 'start'>): number[] {
    if (!j.repeats) return [];
    const days = DAYS_IN_MONTH - TODAY - Math.floor(j.start / 1440);
    return Array.from({ length: Math.max(0, days) }, (_, i) => i + 1).filter(day => this.comes(j, day)).map(day => j.start + day * 1440);
  }
  private booked(m: Machine): Job[] {
    const list = this.at(m.id);
    if (m.kind === 'hour') return list;
    return list.flatMap(j => [j, ...this.rounds(j).map(start => ({ ...j, start }))]).sort((a, b) => a.start - b.start);
  }

  private whole(m: Machine, part: Part): number { return part === 'cpu' ? m.cores : m[part]; }
  used(m: Machine, part: Part): number { return Math.min(this.whole(m, part), m.base[part] + sum(this.running(m), j => j[part])); }
  /** A little is always kept free. */
  room(m: Machine, part: Part): number {
    return part === 'vram' ? m.vram - m.base.vram : this.whole(m, part) * (m.smaller ? 0.5 : 1) * 0.95 - m.base[part];
  }

  fits(m: Machine, start: number, asked: Asked, skip = ''): boolean {
    if (start < ((m.start ?? 0) > NOW ? NOW + SETUP : m.ready ?? 0)) return false;
    const all = this.booked(m).filter(j => j.id !== skip);
    const mine = m.kind === 'hour' ? [start] : [start, ...this.rounds({ start, repeats: asked.repeats, skipped: [] })];
    return mine.every(from => {
      const others = all.filter(j => this.end(j) > from && j.start < from + asked.dur);
      return [from, ...others.map(j => j.start).filter(s => s > from)].every(moment =>
        PARTS.every(part => !asked[part] || asked[part] + sum(others.filter(j => j.start <= moment && this.end(j) > moment), j => j[part]) <= this.room(m, part)));
    });
  }

  /** The first time this computer has room, what that adds to the bill, or the real reason it can't. */
  place(m: Machine, asked: Asked, skip = '', after = NOW, exact = false): Placed {
    const no = (kind: string, needs = 0, has = 0, at?: number): Placed => ({ machine: m, why: { kind, needs, has, ...(at === undefined ? {} : { at }) } });
    if (m.state === 'away') return no('answering');
    if (this.down(m) || m.going) return no('leaving');
    if (m.bare) return no('joined');
    if (m.neverRun) return no('set_to_never');
    if (m.agentsBarred && asked.who !== 'You') return no('agents');
    if (asked.vram && !m.vram) return no('graphics_card');
    if (m.heldUp) return no('memory_pressure');
    if (asked.vram > this.room(m, 'vram')) return no('gpu_memory', asked.vram, Math.floor(this.room(m, 'vram')));
    if (asked.cpu > this.room(m, 'cpu')) return no('cores', asked.cpu, this.room(m, 'cpu'));
    if (asked.mem > this.room(m, 'mem')) return no('memory', asked.mem, Math.floor(this.room(m, 'mem')));
    if (m.kind === 'hour' && this.job(skip)?.on !== m.id) {
      if (asked.always) return no('ends_first');
      if (asked.repeats) return no('ends_and_repeats');
    }
    if (asked.always) {
      return this.fits(m, Math.max(NOW, m.ready ?? 0), { ...asked, dur: 14_400 }, skip) ? { machine: m, start: NOW, end: NOW + 1440, cost: 0, most: 0 } : no('time');
    }
    const from = Math.max(after, m.ready ?? 0);
    const tries = exact ? [from] : [from, ...this.booked(m).filter(j => !j.always && j.id !== skip).map(j => this.end(j))].filter(t => t >= from).sort((a, b) => a - b);
    const go = tries.find(t => this.fits(m, t, asked, skip));
    if (go === undefined) return exact ? no('time', 0, 0, from) : no('time');
    return { machine: m, start: go, end: go + asked.dur, ...this.extra(m, go, asked.dur, skip) };
  }

  /** Somewhere free for a task when its computer goes. */
  rehome(j: Job, away: Machine): Spot | undefined {
    return this.machines.filter(m => m !== away && !this.down(m))
      .map(m => this.place(m, { ...this.askedOf(j) }, j.id, Math.max(j.start, NOW)))
      .filter(isSpot).filter(spot => spot.cost === 0).sort((a, b) => a.start - b.start)[0];
  }
  askedOf(j: Job): Asked { return { cpu: j.cpu, mem: j.mem, vram: j.vram, dur: j.dur, always: j.always === true, repeats: j.repeats, who: j.who }; }
  asJob(asked: Asked, start: number): Pick<Job, 'repeats' | 'start'> { return { repeats: asked.repeats, start }; }

  // ---- money ----

  fee(m: { rate?: number; unit?: number }, minutes: number): number {
    const unit = m.unit ?? 1;
    return minutes <= 0 ? 0 : Math.ceil(minutes / unit) * unit * (m.rate ?? 0) / 60;
  }
  most(m: Machine): number { return this.fee(m, (m.last ?? 0) - (m.start ?? 0)); }
  spent(m: Machine): number { return (m.start ?? 0) > NOW ? 0 : this.fee(m, NOW - (m.start ?? 0)); }
  private until(list: readonly { start: number; dur: number; long?: boolean }[], most: boolean): number {
    return Math.max(NOW, ...list.map(j => (j.long ? Math.max(j.start + j.dur, NOW + 15) : j.start + j.dur) + (most ? slack(j.dur) : 0))) + 10;
  }
  private begins(m: Machine, list: readonly { start: number }[]): number {
    return (m.start ?? 0) > NOW && m.done && list.length ? Math.min(...list.map(j => j.start)) - SETUP : m.start ?? 0;
  }
  private extra(m: Machine, go: number, dur: number, skip: string): { cost: number; most: number } {
    if (m.kind !== 'hour') return { cost: 0, most: 0 };
    const list = [...this.at(m.id).filter(j => j.id !== skip), { start: go, dur }];
    const from = this.begins(m, list);
    const was = this.fee(m, (m.end ?? 0) - (m.start ?? 0));
    const cost = Math.max(0, this.fee(m, this.until(list, false) - from) - was);
    return { cost, most: cost ? Math.max(0, this.fee(m, this.until(list, true) - from) - was) : 0 };
  }
  /** When a rental would end if it waited for its tasks. */
  whenDone(m: Machine): { end: number; last: number; adds: number } {
    const list = this.at(m.id);
    const last = this.until(list, true);
    return { end: this.until(list, false), last, adds: Math.max(0, this.fee(m, last - (m.start ?? 0)) - this.most(m)) };
  }
  /** Keeps a rental exactly as long as its tasks need, and cancels one that has nothing to start for. */
  settle(m: Machine | undefined): void {
    if (m?.kind !== 'hour' || (m.state && ['ending', 'stuck', 'failed'].includes(m.state)) || !this.machines.includes(m)) return;
    const list = this.at(m.id);
    if (!m.done) {
      m.end = Math.max(m.end ?? 0, list.length ? this.until(list, false) : 0);
      m.last = Math.max(m.end, m.last ?? 0);
    } else if (list.length) {
      m.start = this.begins(m, list);
      if (m.start > NOW) m.ready = m.start + SETUP;
      m.end = this.until(list, false);
      m.last = this.until(list, true);
    } else if ((m.start ?? 0) > NOW) {
      this.machines = this.machines.filter(other => other !== m);
    } else {
      m.end = NOW + 15;
      m.last = m.end;
    }
  }

  billed(o: OfferData, minutes: number): number { return Math.ceil(minutes / o.unit) * o.unit * o.rate / 60; }
  usual(o: OfferData, minutes: number): number { return this.billed(o, minutes + SETUP + 10); }
  mostFor(o: OfferData, minutes: number): number { return this.billed(o, minutes + SETUP + 10 + slack(minutes)); }
  slack(minutes: number): number { return slack(minutes); }
  offersFor(asked: { cpu: number; mem: number; vram: number }, keep: boolean): OfferData[] {
    return OFFERS.filter(o => o.cores * 0.95 - 0.1 >= asked.cpu && o.mem * 0.95 - 0.8 >= asked.mem && o.vram >= asked.vram)
      .sort((a, b) => Number(this.soldOut.has(a.id)) - Number(this.soldOut.has(b.id)) || (keep ? a.month - b.month : a.rate - b.rate));
  }

  rent(o: OfferData, minutes: number | undefined, start = NOW + SETUP): Machine {
    const twins = this.machines.filter(m => m.name === o.name || m.name.startsWith(`${o.name} no.`)).length;
    const m: Machine = {
      id: this.fresh('new'), name: twins ? `${o.name} no. ${String(twins + 1)}` : o.name, kind: minutes === undefined ? 'month' : 'hour', provider: o.provider, hw: o.hw, os: 'Linux',
      cores: o.cores, mem: o.mem, ...(o.gpu ? { gpu: o.gpu } : {}), vram: o.vram, disk: [0.004, 0.2], base: { cpu: 0.1, mem: 0.8, vram: 0 },
      start: start - SETUP, ready: start, state: 'new', sm: true, unit: o.unit,
      ...(minutes === undefined ? { month: o.month, bill: [{ price: o.month, spare: 0, from: TODAY - 1 }] } : { rate: o.rate, end: start + minutes + 10, last: start + minutes + 10 + slack(minutes) }),
    };
    this.machines.unshift(m);
    this.record('rented', m, { amount: minutes === undefined ? o.month : this.most(m), detail: minutes === undefined ? 'monthly' : 'at_most' });
    return m;
  }

  rest(month: number): number { return month * (DAYS_IN_MONTH - TODAY + 1) / DAYS_IN_MONTH; }
  ledger() {
    const stretch = (b: Bill, day: number) => Math.max(0, Math.min(b.to ?? day, day) - b.from);
    const listed = this.machines.flatMap(m => (m.bill && m.provider ? [{ id: m.id, name: m.name, provider: m.provider, bill: m.bill, state: m.state }] : []));
    const fixed = [...listed, ...this.past.map(p => ({ ...p, state: undefined }))].map(m => {
      const last = m.bill.at(-1);
      return {
        id: m.id, name: m.name, provider: m.provider as Provider | undefined, soFar: sum(m.bill, b => b.price * stretch(b, TODAY) / DAYS_IN_MONTH), spare: sum(m.bill, b => b.spare * stretch(b, TODAY) / DAYS_IN_MONTH),
        month: last && last.to === undefined ? last.price : 0, rentals: 0,
        state: m.id === LEFT_DISK ? 'leftover' : last?.to !== undefined ? 'ended' : m.state === 'parked' ? 'parked' : 'running', bill: m.bill,
      };
    });
    const hourly = this.machines.filter(m => m.kind === 'hour' && m.state !== 'failed');
    const today = sum(hourly, m => this.spent(m)) + sum(this.finished, f => f.cost);
    const before = this.history ? sum(HOURLY, x => x) : 0;
    const rows = [
      { id: 'hourly', name: '', provider: undefined as Provider | undefined, soFar: before + today, spare: 0, month: 0, rentals: EARLIER_RENTALS + hourly.length + this.finished.length, state: hourly.some(m => m.state === 'stuck') ? 'still_charging' : 'ended', bill: [] as Bill[] },
      ...fixed,
    ].filter(row => row.soFar > 0).sort((a, b) => b.soFar - a.soFar);
    const total = sum(rows, r => r.soFar);
    const ahead = sum(fixed, r => r.month * (DAYS_IN_MONTH - TODAY) / DAYS_IN_MONTH) + sum(hourly, m => Math.max(0, this.most(m) - this.spent(m))) + sum(this.jobs.filter(j => j.each && j.on), j => (j.each ?? 0) * this.roundsLeft(j).length);
    const days = Array.from({ length: TODAY }, (_, day) => {
      const shares = [
        { id: 'hourly', name: '', cost: day === TODAY - 1 ? today : this.history ? HOURLY[day] ?? 0 : 0, spare: 0 },
        ...fixed.map(r => {
          const now = r.bill.filter(b => day >= b.from && day < (b.to ?? 99));
          return { id: r.id, name: r.name, cost: sum(now, b => b.price) / DAYS_IN_MONTH, spare: sum(now, b => b.spare) / DAYS_IN_MONTH };
        }),
      ].filter(share => share.cost > 0);
      const spare = sum(shares, s => s.spare);
      return { spare, used: sum(shares, s => s.cost) - spare, shares };
    });
    return { rows, total, spare: sum(rows, r => r.spare), due: total + ahead, days };
  }
  spentAt(provider: Provider): number {
    const { rows } = this.ledger();
    return sum(rows.filter(r => r.provider === provider), r => r.soFar) + (this.history && provider === 'Harbor' ? sum(HOURLY, x => x) : 0)
      + sum(this.machines.filter(m => m.kind === 'hour' && m.provider === provider && m.state !== 'failed'), m => this.spent(m)) + sum(this.finished.filter(f => f.provider === provider), f => f.cost);
  }
  overBy(adds: number): number { return this.limit === undefined || adds <= 0 ? 0 : Math.max(0, this.ledger().due + adds - this.limit); }

  /** Ways to pay less that still make sense. */
  savings(): { id: string; kind: string; machine?: Machine; month: number }[] {
    const staging = this.machine('staging');
    const tests = this.machine('tests');
    const list: { id: string; kind: string; machine?: Machine; month: number }[] = [];
    if (staging?.idle && !this.at('staging').length && !this.down(staging) && !staging.going && !staging.neverSuggest) list.push({ id: 'staging', kind: 'unused_computer', machine: staging, month: 28 });
    if (this.leftAddress) list.push({ id: LEFT_ADDRESS, kind: 'leftover', month: 4 });
    if (this.past.some(p => p.id === LEFT_DISK && p.bill[0]?.to === undefined)) list.push({ id: LEFT_DISK, kind: 'leftover', month: 6 });
    if (tests && !tests.smaller && !tests.going && !this.down(tests) && !tests.neverSuggest && this.at('tests').every(j => j.cpu <= 3.4 && j.mem <= 13)) list.push({ id: 'resize', kind: 'smaller', machine: tests, month: 29 });
    return list;
  }

  // ---- leaving ----

  free(j: Job, why: string): void { Object.assign(j, { on: '', start: 0, why, long: false, each: 0 }); }
  /** Gives every planned task here somewhere else to be. */
  empty(m: Machine, why: string): void {
    for (const j of this.at(m.id).filter(x => !this.live(x) && x.start > NOW)) {
      const spot = this.rehome(j, m);
      if (spot) Object.assign(j, { on: spot.machine.id, start: spot.start });
      else this.free(j, why);
    }
  }
  reprice(m: Machine, price: number): void {
    const last = m.bill?.at(-1);
    if (last) last.to = TODAY;
    m.bill?.push({ price, spare: 0, from: TODAY });
    m.month = price;
  }
  asIs(m: Machine): void {
    if (!m.smaller) return;
    m.smaller = false;
    m.bill?.pop();
    const last = m.bill?.at(-1);
    if (last) delete last.to;
  }
  vanish(m: Machine, copied: boolean): Ended {
    const hour = m.kind === 'hour';
    const cost = hour ? this.spent(m) : sum(m.bill ?? [], b => b.price * Math.max(0, Math.min(b.to ?? TODAY, TODAY) - b.from) / DAYS_IN_MONTH);
    const { state: _, going: __, ...plain } = structuredClone(m);
    const gone: Ended = { id: `rental-${m.id}`, machine: plain, tasks: this.jobs.filter(j => j.on === m.id && j.over === 'done').map(j => j.name), at: NOW, start: hour ? m.start : undefined, cost, most: hour ? Math.max(cost, this.most(m)) : 0, gone: NOW, copied };
    this.ended.unshift(gone);
    if (hour) this.finished.push({ cost, provider: m.provider });
    else if (m.provider && m.bill) {
      const last = m.bill.at(-1);
      if (last) last.to = TODAY;
      this.past.push({ id: gone.id, name: m.name, provider: m.provider, bill: m.bill });
    }
    this.jobs = this.jobs.filter(j => j.on !== m.id);
    this.forget(m);
    this.record('ended', { ...m, id: gone.id }, { amount: cents(cost) });
    return gone;
  }
  forget(m: Machine): void {
    this.machines = this.machines.filter(other => other !== m);
    if (this.watcher === m.id) this.watcher = '';
  }

  // ---- connected providers ----

  gate(provider: Provider): 'join' | 'key' | 'look' | undefined {
    if (!this.places.includes(provider)) return 'join';
    if (this.badKey === provider) return 'key';
    return this.allowed[provider] === 'rent' ? undefined : 'look';
  }
  foundAt(provider: Provider): Machine[] {
    return provider === 'Cobalt' && !this.machine('db') ? [structuredClone(DATABASE)] : [];
  }
  connect(provider: Provider, allowed: Allowed): void {
    const joined = this.places.includes(provider);
    this.allowed[provider] = allowed;
    if (this.badKey === provider) this.badKey = undefined;
    if (joined) return;
    this.places.push(provider);
    this.record('connected', { id: provider, name: provider, provider }, { detail: allowed });
    const back = this.aside[provider];
    if (back) {
      this.past = this.past.filter(p => !back.machines.some(m => m.id === p.id));
      this.machines.push(...back.machines);
      this.jobs.push(...back.jobs);
      const { [provider]: _, ...rest } = this.aside;
      this.aside = rest;
    } else {
      this.machines.push(...this.foundAt(provider));
    }
  }
  disconnect(provider: Provider): void {
    const mine = this.machines.filter(m => m.provider === provider);
    const theirs = this.jobs.filter(j => mine.some(m => m.id === j.on));
    if (mine.length) this.aside[provider] = structuredClone({ machines: mine, jobs: theirs });
    // What it cost so far stays on the bill.
    for (const m of mine) this.past.push({ id: m.id, name: m.name, provider, bill: structuredClone(m.bill ?? []).map(b => ({ ...b, to: Math.min(b.to ?? TODAY, TODAY) })) });
    this.jobs = this.jobs.filter(j => !theirs.includes(j));
    for (const m of mine) this.forget(m);
    this.places = this.places.filter(p => p !== provider);
    if (this.badKey === provider) this.badKey = undefined;
    this.record('disconnected', { id: provider, name: provider, provider });
  }

  addMini(neverRun: boolean): Machine {
    const mini: Machine = { id: 'office', name: 'Office Mac mini', kind: 'own', hw: 'mini', os: 'macOS', cores: 8, mem: 16, vram: 0, disk: [0.12, 0.5], base: { cpu: 0.3, mem: 5, vram: 0 }, ...(neverRun ? { neverRun } : {}) };
    this.machines.splice(2, 0, mini);
    this.record('joined', mini);
    return mini;
  }

  addMany(): void {
    const names = ['Shop server', 'Build box', 'Desk laptop'];
    const [, laptop, , server, box] = machines();
    if (!laptop || !server || !box) return;
    const base = [server, box, laptop];
    for (let i = 0; i < 24; i++) {
      const like = base[i % 3];
      const provider = PROVIDERS[i % 4];
      if (!like || !provider) continue;
      this.machines.push({ ...structuredClone(like), id: `many${String(i)}`, name: `${names[i % 3] ?? ''} ${String(Math.floor(i / 3) + 1)}`, ...(i % 3 === 2 ? {} : { provider, month: 4, bill: [{ price: 4, spare: 0, from: 0 }] }) });
    }
  }
}
