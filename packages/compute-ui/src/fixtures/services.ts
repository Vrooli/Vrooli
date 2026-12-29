import { create, toJsonString } from '@bufbuild/protobuf';
import type { MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import type { ConnectRouter, Transport } from '@connectrpc/connect';
import type { Account } from '@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb';
import { AccountSchema, AccountsService, Permission } from '@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb';
import { ActivityService } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import type { EntrySchema } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import { ComputersService } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { CostsService } from '@vrooli/proto-types/compute-manager/v1/costs/costs_pb';
import type { SavingSchema } from '@vrooli/proto-types/compute-manager/v1/costs/costs_pb';
import type { Change, ConsequenceSchema, Operation, Review, ReviewSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ChangeSchema, Gate, OperationSchema, OperationState, RentalService } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Basis } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import { WatchService, WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import type { PlacementSchema, TaskSpec, Trial, UpdateTaskRequest, When } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { NeedBasis, TaskService, TrialSchema } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { PairingRequestStatus, PairingService } from '@vrooli/proto-types/vrooli-bridge/v1/pairing/pairing_pb';
import { askedFrom, filesPlan, gateOf, gb, historyOf, lasts, minutesOf, providerId, stamp, toComputer, toGb, toOffer, toReceipt, toTask, unstamp, usd } from './convert.js';
import type { AgentData, AskData, Job, Machine, OfferData, Provider, Repeats, World } from './world.js';
import { BACK_MINUTES, DAYS_IN_MONTH, LEFT_ADDRESS, LEFT_DISK, NOW, OFFERS, PARKED_MONTHLY, PROVIDERS, SETUP, SMALLER, TODAY, isSpot } from './world.js';

type ReviewInit = Exclude<MessageInitShape<typeof ReviewSchema>, Review>;
type Fate = MessageInitShape<typeof ConsequenceSchema>;
type Row = MessageInitShape<typeof PlacementSchema>;

const refuse = (text: string) => new ConnectError(text, Code.FailedPrecondition);
const missing = (what: string) => new ConnectError(`There is no ${what} like that.`, Code.NotFound);
/** The provider answers in steps; each takes about this long in the prototype. */
const STEP_MS = 1300;
const START_MS = 2600;
const NIGHT = 1440 + 180;
const LATE = 'Nobody answered in time.';
/** Rented, at a price nobody knows. */
const unpricedOf = (world: World) => world.machines.filter(m => m.provider && m.month === undefined && m.rate === undefined);
/** What only the owner may do. */
const MONEY = ['ApplyChange', 'AnswerRequest', 'CancelOperation', 'SetLimit', 'SetAgentAllowance', 'Connect', 'Disconnect', 'ChooseWatcher'];
/** Midnight after the last day of the month. */
const MONTH_ENDS = (DAYS_IN_MONTH - TODAY + 1) * 1440;

const KINDS = [
  { id: 'pictures', name: 'Pictures and 3D', icon: 'image', cpu: 8, mem: 32, vram: 12, dur: 120, basis: NeedBasis.LAST_RUNS, runs: 6, takes: 'Scenes, 1.4 GB', gives: 'Pictures' },
  { id: 'train', name: 'Train a model', icon: 'brain', cpu: 8, mem: 48, vram: 24, dur: 180, basis: NeedBasis.LAST_RUNS, runs: 4, takes: 'Recordings, 6.2 GB', gives: 'Trained model' },
  { id: 'chat', name: 'Run a chat model', icon: 'message-circle', cpu: 4, mem: 24, vram: 24, dur: 120, basis: NeedBasis.MODEL_SIZE, runs: 0, takes: 'The model, 19 GB', gives: 'Answers' },
  { id: 'build', name: 'Build and test', icon: 'hammer', cpu: 8, mem: 16, vram: 0, dur: 60, basis: NeedBasis.LAST_RUNS, runs: 11, takes: 'Code', gives: 'Installers' },
  { id: 'site', name: 'Run a website', icon: 'globe', cpu: 1, mem: 2, vram: 0, dur: 1440, always: true, basis: NeedBasis.LAST_RUNS, runs: 3, takes: 'Site', gives: '' },
  { id: 'other', name: 'Something else', icon: 'terminal', cpu: 2, mem: 4, vram: 0, dur: 30, basis: NeedBasis.GUESS, runs: 0, takes: 'A command you type', gives: '' },
];
const MODELS = [['heron', 'Heron, medium', 24], ['wren', 'Wren, small', 8], ['pelican', 'Pelican, large', 48], ['condor', 'Condor, very large', 96]] as const;
const modelMemory = (graphics: number) => (graphics > 48 ? 128 : graphics > 24 ? 64 : 24);
const needFor = (k: { cpu: number; mem: number; vram: number; dur: number; always?: boolean; basis: NeedBasis; runs: number }) => ({
  cores: k.cpu, memoryBytes: gb(k.mem), gpuMemoryBytes: gb(k.vram), ...(k.always ? {} : { expected: lasts(k.dur) }), basis: k.basis, runs: k.runs,
});

interface Live { operation: Operation; undo?: () => void }

export interface FixtureOptions {
  /** How fast things happen. 1 is as people see it, 0.01 is for tests, and Infinity never moves on. */
  pace?: number;
  /** The list never arrives. */
  loading?: boolean;
}

export interface FixtureControls {
  /** The next change goes through, but its answer is lost on the way. */
  loseNextAnswer: () => void;
  /** The next press finds that something changed, or was done elsewhere. */
  turnDownNextPress: () => void;
  raisePrices: (by: number) => void;
  /** What was asked of the services, in order. */
  calls: string[];
  /** Moves a computer that is ending on to asking its provider. */
  filesAreHome: () => void;
  /** Another computer asks to join. It can be one that was here before. */
  someoneJoins: (like?: string) => void;
}

/** The same services the apps call, answered in the browser from an invented world. */
export function createFixtureServices(world: World, { pace = 1, loading = false }: FixtureOptions = {}): { transport: Transport; controls: FixtureControls } {
  const reviews = new Map<string, Change>();
  const done = new Map<string, Operation>();
  const answers = new Map<string, string>();
  const open = new Map<string, Live>();
  const trials = new Map<string, Trial>();
  const calls: string[] = [];
  const pairing = { issued: false, waiting: false, decided: false, round: 1, like: undefined as Machine | undefined };
  let lost = false;
  let turnDown = false;
  let markup = 1;
  /** How often what a review says was done, so a used one is never handed out again. */
  const uses = new Map<string, number>();

  const later = (ms: number, work: () => void) => { if (Number.isFinite(pace)) setTimeout(work, ms * pace); };
  const machine = (id: string): Machine => {
    const found = world.machine(id);
    if (!found) throw missing('computer');
    return found;
  };
  const job = (id: string): Job => {
    const found = world.job(id);
    if (!found) throw missing('task');
    return found;
  };
  const provider = (id: string): Provider => {
    const found = PROVIDERS.find(p => providerId(p) === id);
    if (!found) throw missing('provider');
    return found;
  };
  const offer = (id: string): OfferData => {
    const found = OFFERS.find(o => o.id === id);
    if (!found) throw missing('offer');
    return found;
  };

  // ---- renting: review, apply, follow ----

  const files = (m: Machine): Fate => ({ kind: 'files_copied', subject: m.name, subjectId: m.id, destination: world.here?.name ?? '', bytes: gb(m.disk[0] * 1024 * 0.07), takes: lasts(Math.max(1, Math.round(m.disk[0] * 40))) });
  const fates = (m: Machine, { copy, waits, parks = false }: { copy: boolean; waits: boolean; parks?: boolean }): Fate[] => {
    const list: Fate[] = [];
    for (const j of world.at(m.id)) {
      if (j.always) list.push({ kind: 'website_offline', subject: j.name, subjectId: j.id });
      // Its tasks stay with a parked computer.
      else if (parks) list.push({ kind: world.live(j) ? 'task_starts_over' : 'task_misses', subject: j.name, subjectId: j.id, ...(world.live(j) ? {} : { at: stamp(j.start) }) });
      else if (world.live(j)) { if (!waits) list.push({ kind: 'task_ends', subject: j.name, subjectId: j.id }); } else {
        const spot = world.rehome(j, m);
        list.push(spot ? { kind: 'task_moves', subject: j.name, subjectId: j.id, destination: spot.machine.name, at: stamp(spot.start) } : { kind: 'task_waits', subject: j.name, subjectId: j.id });
      }
    }
    if (copy) list.push(files(m));
    if (world.watcher === m.id) list.push({ kind: 'watcher_lost', subject: m.name, subjectId: m.id });
    return list;
  };
  const limited = (init: ReviewInit, by: Provider | undefined, adds: number): ReviewInit => {
    const unpriced = adds > 0 ? unpricedOf(world).map((m): Fate => ({ kind: 'price_unknown', subject: m.name, subjectId: m.id })) : [];
    const over = world.overBy(adds);
    const gate = gateOf(world, by);
    return {
      ...init, consequences: [...(init.consequences ?? []), ...unpriced], gate: gate !== Gate.UNSPECIFIED ? gate : over ? Gate.OVER_LIMIT : Gate.UNSPECIFIED,
      limit: { ...(world.limit === undefined ? {} : { limit: usd(world.limit) }), due: usd(world.ledger().due), adds: usd(Math.max(0, adds)), ...(over ? { overBy: usd(over) } : {}) },
    };
  };

  const stays = (): Fate[] => world.staying.map(one => ({ kind: 'stays_yours', subject: one.name, subjectId: one.name, ...(one.month === undefined ? {} : { monthly: usd(one.month) }) }));

  /** Ending and parking cost nothing more, but the account must allow them. */
  const doorOf = (m: Machine): ReviewInit => {
    const gate = m.kind === 'own' ? Gate.UNSPECIFIED : gateOf(world, m.provider);
    return gate === Gate.NO_LIMIT_SET ? {} : { gate };
  };

  /** Like the server: a copy that can't be made is refused, and never quietly left out. */
  const refusedEnd = (m: Machine, copyFiles: boolean): ReviewInit | undefined => {
    if (m.state === 'ending') return { gate: Gate.CANNOT, gateReason: 'It is already ending.', gateCode: 'ending' };
    if (!copyFiles || m.kind === 'own' || (m.start ?? 0) > NOW || m.state === 'stuck') return undefined;
    return m.state === 'new' || m.state === 'failed' || world.here === undefined
      ? { gate: Gate.CANNOT, gateReason: 'Its files cannot be copied: It has not joined yet.', gateCode: 'files_cannot_copy', gateDetail: 'It has not joined yet.' } : undefined;
  };

  const review = (change: Change): ReviewInit => {
    const { action } = change;
    switch (action.case) {
      case 'rent': {
        const o = offer(action.value.offerId);
        const { term, rounds, copyFiles } = action.value;
        if (term.case === 'keep') return limited({ about: usd(world.rest(o.month)), monthly: usd(o.month), readyAbout: stamp(NOW + SETUP) }, o.provider, world.rest(o.month));
        const minutes = minutesOf(term.case === 'forTasks' ? term.value.expected : term.value);
        const from = action.value.startAt ? Math.max(NOW + SETUP, unstamp(action.value.startAt)) : NOW + SETUP;
        const most = world.mostFor(o, minutes);
        const consequences: Fate[] = [...(o.unit > 1 ? [{ kind: 'billed_by_full_hour', subject: o.provider }] : []), ...(world.watcher ? [] : [{ kind: 'only_while_on', subject: world.here?.name ?? '' }]), ...(term.case === 'forTasks' ? [{ kind: 'ends_without_tasks', takes: lasts(10) }] : [])];
        return limited({ about: usd(world.usual(o, minutes)), atMost: usd(most), readyAbout: stamp(from), endsAt: stamp(from + minutes + 10), latestEndAt: stamp(from + minutes + 10 + world.slack(minutes)), consequences, files: filesPlan(world, undefined, from + minutes, copyFiles !== false), ...(rounds.length ? { rounds: { at: rounds, atMostEach: usd(most), atMost: usd(most * rounds.length) } } : {}) }, o.provider, most * (1 + rounds.length));
      }
      case 'changeEnd': {
        const m = machine(change.computerId);
        const to = action.value.endsAt ? unstamp(action.value.endsAt) + (m.done ? 10 : 0) : m.end ?? 0;
        const start = m.start ?? 0;
        const now = world.fee(m, (m.end ?? 0) - start);
        const then = world.fee(m, to - start);
        // One that waits for its tasks may take a quarter more than what was added.
        const margin = m.done ? Math.max((m.last ?? 0) - (m.end ?? 0), world.slack(to - (m.end ?? 0))) : 0;
        const adds = m.done ? Math.max(0, then - now) : Math.max(0, then - world.most(m));
        const most = adds ? m.done ? world.fee(m, to + margin - start) - now : adds : 0;
        const late = world.at(m.id).filter(j => !j.always && world.end(j) > to);
        return limited({ about: usd(adds || Math.min(0, then - now)), atMost: usd(most), endsAt: stamp(to), latestEndAt: stamp(to + margin), files: filesPlan(world, m, to + margin, action.value.copyFiles ?? m.erases !== true), consequences: late.map(j => ({ kind: 'task_ends', subject: j.name, subjectId: j.id })) }, adds ? m.provider : undefined, most);
      }
      case 'keep': {
        const m = machine(change.computerId);
        const month = OFFERS.find(o => o.provider === m.provider && m.name.startsWith(o.name))?.month ?? (m.rate ?? 0) * 587;
        return limited({ about: usd(world.rest(month)), monthly: usd(month) }, m.provider, world.rest(month));
      }
      case 'endNow': {
        const m = machine(change.computerId);
        const cannot = refusedEnd(m, action.value.copyFiles);
        if (cannot) return cannot;
        const canCopy = action.value.copyFiles && world.here !== undefined && (m.start ?? 0) <= NOW && m.state !== 'failed';
        const monthly = m.bill ? usd(-(m.month ?? 0)) : undefined;
        return { ...doorOf(m), about: usd(-(m.bill ? world.rest(m.month ?? 0) : Math.max(0, world.most(m) - world.spent(m)))), ...(monthly ? { monthly } : {}), consequences: [...fates(m, { copy: canCopy, waits: false }), ...stays()], ...(canCopy ? { files: { ...filesPlan(world, m, Number.MAX_SAFE_INTEGER / 1e6, true), whileOff: undefined, startsAt: stamp(NOW) } } : {}) };
      }
      case 'endAfterTasks': {
        const m = machine(change.computerId);
        const cannot = refusedEnd(m, action.value.copyFiles && !action.value.park);
        if (cannot) return cannot;
        const { end, adds } = world.whenDone(m);
        const parks = action.value.park;
        const consequences = fates(m, { copy: action.value.copyFiles && world.here !== undefined && m.kind !== 'own' && !parks, waits: true });
        if (m.kind !== 'hour') return { ...doorOf(m), ...(m.bill ? { monthly: usd((parks ? PARKED_MONTHLY : 0) - (m.month ?? 0)) } : {}), endsAt: stamp(Math.max(NOW, ...world.running(m).filter(j => !j.always).map(j => world.end(j)))), consequences };
        return limited({ about: usd(adds), atMost: usd(adds), endsAt: stamp(end), consequences: [...consequences, ...stays()] }, adds ? m.provider : undefined, adds);
      }
      case 'park': {
        const m = machine(change.computerId);
        return { ...doorOf(m), about: usd(world.rest(PARKED_MONTHLY - (m.month ?? 0))), monthly: usd(PARKED_MONTHLY - (m.month ?? 0)), backIn: lasts(BACK_MINUTES), consequences: fates(m, { copy: false, waits: false, parks: true }) };
      }
      case 'bringBack': {
        const m = world.machine(change.computerId);
        if (m) {
          const month = (m.wasMonth ?? 0) - (m.month ?? 0);
          return limited({ about: usd(world.rest(month)), monthly: usd(month), readyAbout: stamp(NOW + BACK_MINUTES) }, m.provider, world.rest(month));
        }
        const past = world.ended.find(e => e.id === change.computerId);
        if (!past) throw missing('rental');
        const month = past.machine.month;
        if (month !== undefined) return limited({ about: usd(world.rest(month)), monthly: usd(month), readyAbout: stamp(NOW + SETUP) }, past.machine.provider, world.rest(month));
        const o = backOffer(past.machine);
        const minutes = minutesOf(action.value.duration) || 180;
        return limited({ about: usd(world.usual(o, minutes)), atMost: usd(world.mostFor(o, minutes)), readyAbout: stamp(NOW + SETUP), endsAt: stamp(NOW + SETUP + minutes + 10) }, o.provider, world.mostFor(o, minutes));
      }
      case 'changeRounds': {
        const { j, o } = rentsFor(action.value.approvalId);
        const each = world.mostFor(o, j.dur);
        const thisMonth = action.value.add.filter(at => unstamp(at) < MONTH_ENDS).length;
        return limited({
          about: usd(world.usual(o, j.dur) * action.value.add.length), atMost: usd(each * action.value.add.length),
          rounds: { at: action.value.add, atMostEach: usd(each), atMost: usd(each * action.value.add.length) },
        }, o.provider, each * thisMonth);
      }
      case 'moveToSmaller': return { monthly: usd(SMALLER.month - (machine(change.computerId).month ?? 0)), readyAbout: stamp(NIGHT) };
      case 'deleteLeftover': return { monthly: usd(-4) };
      case 'stay': return {};
      default: throw refuse('Nothing was asked for.');
    }
  };
  /** The task a yes to later rounds is about, and what it rents. */
  const rentsFor = (approvalId: string) => {
    const j = job(approvalId.replace(/^yes-/, ''));
    return { j, o: offer(j.rents?.offer ?? '') };
  };
  const backOffer = (m: Machine): OfferData => OFFERS.find(o => m.name.startsWith(o.name) && o.provider === m.provider) ?? offer('g24');
  /** Prices can rise between looking and pressing. */
  const priced = (change: Change): ReviewInit => {
    const init = review(change);
    const up = (money: ReviewInit['about']) => money && { ...money, micros: BigInt(Math.round(Number(money.micros ?? 0n) * markup)) };
    return markup === 1 ? init : { ...init, ...(init.about ? { about: up(init.about) } : {}), ...(init.atMost ? { atMost: up(init.atMost) } : {}) };
  };
  const saidBy = (change: Change, { about, atMost }: ReviewInit): string => `d-${toJsonString(ChangeSchema, change)}|${String(about?.micros ?? '')}|${String(atMost?.micros ?? '')}`;
  const visitor = () => world.away && world.session !== 'proven';
  const reviewed = (change: Change | undefined): ReviewInit => {
    if (!change) throw refuse('Nothing was asked for.');
    if (visitor() && change.action.case !== 'rent') throw new ConnectError('sign in to change a computer', Code.Unauthenticated);
    const init = priced(change);
    if (visitor()) return { ...init, digest: '', change };
    const said = saidBy(change, init);
    const digest = `${said}.${String((uses.get(said) ?? 0) + 1)}`;
    reviews.set(digest, change);
    return { ...init, digest, change, expiresAt: stamp(NOW + 10) };
  };

  const track = (change: Change, computerId: string, state: OperationState, undo?: () => void): Operation => {
    const operation = create(OperationSchema, { id: world.fresh('op'), computerId, change, state, createdAt: stamp(NOW), updatedAt: stamp(NOW), askedBy: 'person' });
    done.set(operation.id, operation);
    if (![OperationState.DONE, OperationState.REFUSED].includes(state)) open.set(operation.id, { operation, ...(undo ? { undo } : {}) });
    return operation;
  };
  const finish = (operation: Operation) => {
    operation.state = OperationState.DONE;
    open.delete(operation.id);
  };

  const starting = (operation: Operation, m: Machine) => {
    if ((m.start ?? 0) > NOW) return;
    later(START_MS, () => {
      delete m.state;
      finish(operation);
    });
  };
  const leave = (operation: Operation, m: Machine, copy: boolean) => {
    if (m.bill) world.asIs(m);
    delete m.going;
    m.state = 'ending';
    operation.steps = (['copy_files', 'ask_provider', 'confirm_gone'] as const).map((kind, i) => ({ $typeName: 'vrooli.compute_manager.v1.rental.OperationStep', kind, state: i === (copy ? 0 : 1) ? 'working' : i === 0 && !copy ? 'done' : 'todo', detail: '' }));
    const tick = () => {
      const at = operation.steps.findIndex(step => step.state === 'working');
      const now = operation.steps[at];
      const next = operation.steps[at + 1];
      if (now) now.state = 'done';
      if (next) {
        next.state = 'working';
        later(STEP_MS, tick);
        return;
      }
      world.vanish(m, copy);
      finish(operation);
    };
    later(STEP_MS, tick);
  };
  const depart = (operation: Operation, m: Machine, how: 'end' | 'park' | 'remove', copy: boolean) => {
    if (how === 'park') {
      for (const j of world.at(m.id)) {
        if (j.always) world.free(j, "It's offline.");
        else if (world.live(j)) j.start = NOW + BACK_MINUTES;
      }
    } else {
      world.empty(m, `${m.name} is no longer here.`);
      for (const j of world.at(m.id)) world.free(j, j.always ? "It's offline." : 'It was stopped.');
    }
    if (how === 'end') {
      leave(operation, m, copy);
      return;
    }
    if (how === 'remove') {
      world.forget(m);
      finish(operation);
      return;
    }
    if (world.watcher === m.id) world.watcher = '';
    world.asIs(m);
    delete m.going;
    if (m.month !== undefined) m.wasMonth = m.month;
    m.state = 'parking';
    later(STEP_MS, () => {
      world.reprice(m, PARKED_MONTHLY);
      m.state = 'parked';
      world.record('parked', m, { amount: PARKED_MONTHLY });
      finish(operation);
    });
  };
  /** Anything waiting for its last task goes as soon as nothing is left to wait for. */
  const sweep = () => {
    for (const m of [...world.machines]) {
      if (!m.going || world.running(m).some(j => !j.always)) continue;
      const { how, copy } = m.going;
      const waiting = [...open.values()].find(live => live.operation.computerId === m.id && live.operation.state === OperationState.HELD);
      const operation = waiting?.operation ?? track(create(ChangeSchema, { computerId: m.id, action: { case: 'endAfterTasks', value: { park: how === 'park' } } }), m.id, OperationState.WORKING);
      operation.state = OperationState.WORKING;
      depart(operation, m, how, copy);
    }
  };

  const perform = (change: Change): Operation => {
    const { action } = change;
    switch (action.case) {
      case 'rent': {
        const o = offer(action.value.offerId);
        if (world.soldOut.has(o.id)) throw refuse(`${o.name} just sold out.`);
        const { term } = action.value;
        const m = world.rent(o, term.case === 'keep' ? undefined : minutesOf(term.case === 'forTasks' ? term.value.expected : term.value), action.value.startAt ? Math.max(NOW + SETUP, unstamp(action.value.startAt)) : undefined);
        if (term.case === 'forTasks') m.done = true;
        const operation = track(change, m.id, (m.start ?? 0) > NOW ? OperationState.HELD : OperationState.WORKING, () => { world.machines = world.machines.filter(other => other.id !== m.id); });
        starting(operation, m);
        return operation;
      }
      case 'changeEnd': {
        const m = machine(change.computerId);
        if (action.value.copyFiles !== undefined) m.erases = !action.value.copyFiles;
        if (!action.value.endsAt) return track(change, m.id, OperationState.DONE);
        const to = unstamp(action.value.endsAt);
        const margin = m.done ? Math.max((m.last ?? 0) - (m.end ?? 0), world.slack(to - (m.end ?? 0))) : 0;
        m.end = to + (m.done ? 10 : 0);
        m.last = m.end + margin;
        world.record('end_changed', m, { detail: 'end' });
        return track(change, m.id, OperationState.DONE);
      }
      case 'keep': {
        const m = machine(change.computerId);
        const month = OFFERS.find(o => o.provider === m.provider && m.name.startsWith(o.name))?.month ?? Math.round((m.rate ?? 0) * 587);
        Object.assign(m, { kind: 'month', month, bill: [{ price: month, spare: 0, from: TODAY - 1 }], done: false });
        world.record('kept', m, { amount: month });
        return track(change, m.id, OperationState.DONE);
      }
      case 'endAfterTasks': {
        const m = machine(change.computerId);
        if (m.kind === 'hour') {
          m.done = true;
          world.settle(m);
          return track(change, m.id, OperationState.DONE);
        }
        const undo = world.keep();
        world.empty(m, `${m.name} is going.`);
        m.going = { how: action.value.park ? 'park' : 'end', copy: action.value.copyFiles };
        const operation = track(change, m.id, OperationState.HELD, undo);
        sweep();
        return operation;
      }
      case 'endNow':
      case 'park': {
        const m = machine(change.computerId);
        if ((m.start ?? 0) > NOW || m.state === 'failed') {
          for (const j of world.at(m.id)) world.free(j, m.state === 'failed' ? '' : `${m.name} was cancelled.`);
          world.forget(m);
          world.record('ended', m, { amount: 0 });
          return track(change, m.id, OperationState.DONE);
        }
        const operation = track(change, m.id, OperationState.WORKING);
        depart(operation, m, action.case === 'park' ? 'park' : 'end', action.case === 'endNow' && action.value.copyFiles && world.here !== undefined);
        return operation;
      }
      case 'stay': {
        const m = machine(change.computerId);
        delete m.going;
        for (const live of open.values()) if (live.operation.computerId === m.id && live.operation.state === OperationState.HELD) finish(live.operation);
        return track(change, m.id, OperationState.DONE);
      }
      case 'bringBack': {
        const parked = world.machine(change.computerId);
        if (parked) {
          world.reprice(parked, parked.wasMonth ?? 0);
          parked.state = 'returning';
          const operation = track(change, parked.id, OperationState.WORKING);
          starting(operation, parked);
          return operation;
        }
        const past = world.ended.find(e => e.id === change.computerId);
        if (!past) throw missing('rental');
        let m: Machine;
        if (past.machine.month !== undefined) {
          m = { ...structuredClone(past.machine), id: world.fresh('new'), state: 'new', start: NOW, bill: [{ price: past.machine.month, spare: 0, from: TODAY - 1 }] };
          delete m.idle;
          delete m.smaller;
          world.machines.unshift(m);
        } else m = world.rent(backOffer(past.machine), minutesOf(action.value.duration) || 180);
        m.state = 'returning';
        past.back = m.id;
        world.record('brought_back', m, {});
        const operation = track(change, m.id, OperationState.WORKING);
        starting(operation, m);
        return operation;
      }
      case 'moveToSmaller': {
        const m = machine(change.computerId);
        m.smaller = true;
        const last = m.bill?.at(-1);
        if (last) last.to = TODAY;
        m.bill?.push({ price: SMALLER.month, spare: 0, from: TODAY });
        return track(change, m.id, OperationState.HELD, () => { world.asIs(m); });
      }
      case 'changeRounds': {
        const { j } = rentsFor(action.value.approvalId);
        const added = action.value.add.map(unstamp);
        j.skipped = j.skipped.filter(start => !added.includes(start));
        if (j.rents) j.rents.needsYes = false;
        return track(change, '', OperationState.DONE);
      }
      case 'deleteLeftover': {
        const operation = track(change, '', OperationState.WORKING);
        later(STEP_MS, () => {
          world.leftAddress = false;
          finish(operation);
        });
        return operation;
      }
      default: throw refuse('Nothing was asked for.');
    }
  };

  /** A review is good for one press. Another press of the same one gets the first result. */
  const applied = (digest: string, key: string): Operation => {
    const before = answers.get(key) ?? answers.get(digest);
    const known = before === undefined ? undefined : done.get(before);
    if (known) return known;
    const change = reviews.get(digest);
    const now = change && priced(change);
    const said = digest.slice(0, digest.lastIndexOf('.'));
    if (turnDown) {
      turnDown = false;
      throw refuse('the provider said no');
    }
    if (!change || !now || said !== saidBy(change, now)) throw new ConnectError('something changed since you looked, or this was already done. Look again before you decide', Code.Aborted);
    if (now.gate) throw refuse('This is not allowed yet.');
    const operation = perform(change);
    answers.set(key, operation.id);
    answers.set(digest, operation.id);
    uses.set(said, (uses.get(said) ?? 0) + 1);
    return operation;
  };

  // ---- tasks ----

  const whenOf = (when: When | undefined): { after: number; exact: boolean } => (when?.start.case === 'at' ? { after: Math.max(NOW, unstamp(when.start.value)), exact: unstamp(when.start.value) !== 1380 } : { after: NOW, exact: false });
  const placements = (spec: TaskSpec | undefined, taskId: string, includeOffers: boolean): Row[] => {
    const mine = world.job(taskId);
    const asked = askedFrom(spec, mine?.who ?? 'You');
    const { after, exact } = whenOf(spec?.when);
    const all = world.machines.map(m => world.place(m, asked, mine?.on ? mine.id : '', after, exact));
    const good = all.filter(isSpot).sort((a, b) => a.cost - b.cost || a.end - b.end);
    const begin = Math.max(NOW + SETUP, after);
    const fitting = includeOffers ? world.offersFor(asked, asked.always) : [];
    const rent = fitting.filter(o => !world.soldOut.has(o.id));
    const soldOut = fitting.find(o => world.soldOut.has(o.id));
    const costOf = (o: OfferData) => (asked.always ? o.month : world.usual(o, asked.dur));
    const first = rent[0];
    const cheap = Math.min(...good.map(s => s.cost), ...(first ? [costOf(first)] : []));
    const soon = Math.min(...good.map(s => s.end), ...(first ? [begin + asked.dur] : []));
    const suggested = good.find(s => s.cost === cheap && s.machine.id !== mine?.on)?.machine.id ?? good.find(s => s.machine.id === mine?.on && !s.cost)?.machine.id ?? good.find(s => s.machine.id !== mine?.on)?.machine.id ?? first?.id;
    return [
      ...good.map((s): Row => ({
        id: s.machine.id, computerName: s.machine.name, fits: true, startsAt: stamp(s.start), endsAt: stamp(s.end), about: usd(s.cost), atMost: usd(s.most),
        cheapest: !asked.always && s.cost === cheap, soonest: !asked.always && s.end === soon, suggested: s.machine.id === suggested,
        ...(s.cost ? { rentalChange: { computerId: s.machine.id, action: { case: 'changeEnd', value: { endsAt: stamp(s.end) } } } } : {}),
      })),
      ...rent.map((o): Row => ({
        id: o.id, computerName: o.name, offer: toOffer(world, o, asked.dur), fits: true, startsAt: stamp(begin), endsAt: stamp(begin + asked.dur), about: usd(costOf(o)), atMost: usd(asked.always ? o.month : world.mostFor(o, asked.dur)),
        cheapest: !asked.always && costOf(o) === cheap, soonest: !asked.always && o === first && begin + asked.dur === soon, suggested: o.id === suggested,
        rentalChange: { action: { case: 'rent', value: {
          offerId: o.id, name: o.name, term: asked.always ? { case: 'keep', value: true } : { case: 'forTasks', value: { taskIds: [], expected: lasts(asked.dur), atMost: lasts(asked.dur + world.slack(asked.dur)), repeats: asked.repeats !== '' } },
          ...(begin > NOW + SETUP ? { startAt: stamp(begin) } : {}), rounds: world.roundsLeft({ repeats: asked.repeats, start: begin }).map(stamp),
        } } },
      })),
      ...(soldOut ? [{ id: soldOut.id, computerName: soldOut.name, offer: toOffer(world, soldOut, asked.dur), fits: false } satisfies Row] : []),
      ...all.flatMap((s): Row[] => (isSpot(s) ? [] : [{
        id: s.machine.id, computerName: s.machine.name, fits: false,
        short: [{ kind: s.why.kind, needs: s.why.kind === 'cores' ? s.why.needs ?? 0 : Number(gb(s.why.needs ?? 0)), has: s.why.kind === 'cores' ? s.why.has ?? 0 : Number(gb(s.why.has ?? 0)), ...(s.why.at === undefined ? {} : { at: stamp(s.why.at) }) }],
      }])),
    ];
  };
  /** Puts a task on a computer, renting it first when a reviewed rental came with it. */
  const seat = (j: Job, computerId: string, digest: string, key: string, when: When | undefined) => {
    const paid = digest ? applied(digest, `${key}:rental`) : undefined;
    const m = machine(computerId || paid?.computerId || '');
    const was = world.machine(j.on);
    const { after, exact } = whenOf(when);
    const spot = m.state === 'new' ? undefined : world.place(m, world.askedOf(j), j.on ? j.id : '', after, exact);
    if (spot && !isSpot(spot)) throw refuse(`${m.name} no longer has room for this.`);
    if (spot?.cost && !paid) throw refuse('This would cost more. Look again.');
    Object.assign(j, { on: m.id, start: j.always ? NOW : spot?.start ?? m.ready ?? NOW, over: undefined, why: '', ask: 0, long: false });
    if (paid?.change?.action.case === 'rent') {
      m.done = !j.always;
      if (j.repeats) j.each = world.mostFor(offer(paid.change.action.value.offerId), j.dur);
    }
    const agent = world.agents[j.who];
    if (agent && paid) agent.spent += world.mostFor(OFFERS.find(o => o.name === m.name) ?? offer('g24'), j.dur);
    world.settle(m);
    if (was !== m) world.settle(was);
    sweep();
  };
  /** A repeating task goes on to its next round. */
  const onward = (j: Job) => {
    const next = world.rounds(j)[0];
    if (next !== undefined) j.start = next;
    j.long = false;
  };
  const update = (request: UpdateTaskRequest): Job => {
    const j = job(request.id);
    const m = world.machine(j.on);
    const { action } = request;
    switch (action.case) {
      case 'reschedule': {
        if (request.rentalDigest) applied(request.rentalDigest, `${request.idempotencyKey}:rental`);
        const to = action.value.start.case === 'at' ? unstamp(action.value.start.value) : NOW;
        if (!m || !world.fits(m, to, world.askedOf(j), j.id)) throw refuse('There is no room at that time.');
        j.start = to;
        world.settle(m);
        break;
      }
      case 'move':
        if (action.value.need) Object.assign(j, { cpu: action.value.need.cores, mem: toGb(action.value.need.memoryBytes), vram: toGb(action.value.need.gpuMemoryBytes), ...(action.value.need.expected ? { dur: minutesOf(action.value.need.expected) } : {}) });
        if (action.value.computerId || request.rentalDigest) seat(j, action.value.computerId, request.rentalDigest, request.idempotencyKey, action.value.when);
        else world.free(j, m ? `${m.name} stopped answering.` : '');
        break;
      case 'startNow': j.start = NOW; break;
      case 'stop':
      case 'cancel': {
        const on = world.live(j);
        if (on && j.repeats) onward(j);
        else if (on) Object.assign(j, { over: 'stopped', finished: NOW });
        else world.jobs = world.jobs.filter(other => other !== j);
        world.settle(m);
        sweep();
        break;
      }
      case 'skipNext': {
        const next = world.live(j) ? world.rounds(j)[0] : j.start;
        if (next === undefined) break;
        if (next === j.start) onward(j);
        j.skipped.push(next);
        break;
      }
      case 'restoreRound': {
        const round = unstamp(action.value);
        if (j.rents && !request.rentalDigest) throw refuse('This would cost more. Look again.');
        if (request.rentalDigest) applied(request.rentalDigest, `${request.idempotencyKey}:rental`);
        j.skipped = j.skipped.filter(start => start !== round);
        if (round < j.start) j.start = round;
        break;
      }
      case 'stopRepeating': j.repeats = ''; break;
      case 'keepGoing': {
        if (request.rentalDigest) applied(request.rentalDigest, `${request.idempotencyKey}:rental`);
        j.dur = (j.long ? (m?.last ?? NOW) - 10 - j.start : j.dur) + minutesOf(action.value);
        j.long = false;
        if (m?.kind === 'hour') m.end = m.last ?? m.end ?? NOW;
        break;
      }
      case 'retry': Object.assign(j, { over: undefined, start: NOW }); break;
      default: throw refuse('Nothing was asked for.');
    }
    return j;
  };

  // ---- accounts ----

  const account = (p: Provider, asked?: Permission): Account => {
    const joined = world.places.includes(p);
    const allowed = joined ? world.allowed[p] === 'rent' ? Permission.RENT : Permission.LOOK : Permission.NONE;
    const url = `https://${providerId(p)}.example/keys`;
    return create(AccountSchema, {
      providerId: providerId(p), providerName: p, permission: allowed, keyState: world.badKey === p ? 'refused' : joined ? 'ok' : 'missing', keyAllows: joined ? p === 'Kite' ? Permission.RENT : allowed : Permission.UNSPECIFIED,
      hasSmallKeys: p !== 'Kite', checkedAt: stamp(NOW - 6), monthSoFar: usd(world.spentAt(p)), computers: world.machines.filter(m => m.provider === p).length,
      consoleUrl: `https://${providerId(p)}.example`, hasGraphics: OFFERS.some(o => o.provider === p && o.vram > 0),
      ...(joined ? {} : { problem: world.noKey === p ? `There is no key for ${p} here yet. It needs one that can only look.` : '' }),
      steps: joined && !asked ? [] : [
        { id: 'open', title: `Open ${p}`, instructions: 'Make a key there for Compute Manager.', url, state: 'todo' },
        { id: 'scope', title: asked === Permission.RENT ? 'Let it create and delete servers' : 'Let it only read', instructions: '', url: '', state: 'todo' },
      ],
    });
  };
  const consequencesAt = (p: Provider): Fate[] => {
    const mine = world.machines.filter(m => m.provider === p);
    return [
      ...mine.map((m): Fate => ({ kind: 'keeps_charging', subject: m.name, subjectId: m.id, destination: p, ...(m.bill && m.month ? { monthly: usd(m.month) } : {}) })),
    ];
  };
  const spending = () => {
    const { due } = world.ledger();
    const over = world.limit === undefined ? 0 : Math.max(0, due - world.limit);
    return { ...(world.limit === undefined ? {} : { monthly: usd(world.limit) }), due: usd(due), ...(over ? { overBy: usd(over) } : {}), monthEndsAt: stamp(MONTH_ENDS), suggested: usd(50), withoutPrice: unpricedOf(world).map(m => m.name) };
  };
  const allowance = (name: string, { id, on, limit, above, spent }: AgentData) => ({
    agentId: id, name, enabled: on,
    ...(limit === undefined || above === undefined ? {} : { weekly: usd(limit), askAbove: usd(above), spentThisWeek: usd(spent) }),
  });
  /** The rent behind a computer that never started, with the next best one the server names for it. */
  const neverStartedOf = (m: Machine): Operation => {
    const tasks = world.jobs.filter(j => j.on === m.id).map(j => j.id);
    // Like the server: never one that is sold out, or that something stands in the way of.
    const best = OFFERS.find(o => !world.soldOut.has(o.id) && gateOf(world, o.provider) === Gate.UNSPECIFIED && o.vram >= m.vram && o.mem >= m.mem);
    return create(OperationSchema, {
      id: `never-${m.id}`, computerId: m.id, state: OperationState.REFUSED,
      change: { action: { case: 'rent', value: { offerId: 'g24', name: m.name, term: tasks.length ? { case: 'forTasks', value: { taskIds: tasks, expected: lasts(180) } } : { case: 'duration', value: lasts(180) } } } },
      ...(best ? { nextBest: toOffer(world, best, 180) } : {}),
    });
  };

  const operationOf = (ask: AskData): Operation => {
    const states = { waiting: OperationState.WAITING_FOR_ANSWER, yes: OperationState.WORKING, no: OperationState.REFUSED, late: OperationState.REFUSED };
    const reasons = { waiting: ask.reason, yes: '', no: 'A person said no.', late: LATE };
    return create(OperationSchema, { id: ask.id, computerId: ask.change.computerId ?? '', change: ask.change, state: states[ask.state], reason: reasons[ask.state], askedBy: ask.who, createdAt: stamp(ask.at), ...(ask.state === 'waiting' ? { answerBy: stamp(ask.at + 1440) } : {}) });
  };
  /** A yes does what was asked, or the cheaper choice, for no more than the agent said. */
  const answered = (ask: AskData, approve: boolean, offerId: string): Operation => {
    if (ask.state !== 'waiting') throw refuse('This request was already answered');
    if (!approve) {
      ask.state = 'no';
      return operationOf(ask);
    }
    if (ask.expired) {
      ask.state = 'late';
      return operationOf(ask);
    }
    const change = create(ChangeSchema, ask.change);
    if (offerId && change.action.case === 'rent') change.action.value.offerId = offerId;
    const { atMost, about } = priced(change);
    if (Number((atMost ?? about)?.micros ?? 0n) > Number(usd(ask.most).micros)) throw refuse('It costs more now than when the agent asked. Choose a cheaper offer or say no.');
    const operation = perform(change);
    ask.state = 'yes';
    const agent = world.agents[ask.who];
    if (agent) agent.spent += Number((atMost ?? about)?.micros ?? 0n) / 1e6;
    return create(OperationSchema, { ...operationOf(ask), computerId: operation.computerId, change });
  };

  const watcher = () => {
    const m = world.machine(world.watcher);
    return {
      state: m ? WatchState.WATCHING : WatchState.NONE, computerId: m?.id ?? '', computerName: m?.name ?? '', ...(m ? { lastHeardAt: stamp(NOW) } : {}), sentVersion: 4n, confirmedVersion: 4n,
      keys: world.places.filter(p => world.allowed[p] === 'rent').map(p => ({ providerId: providerId(p), providerName: p, scope: p === 'Kite' ? 'full' : 'look_and_delete', ready: true })),
    };
  };

  /** The least it could cost: a new rental, or more time on one that is here. */
  const leastFor = (j: Job, newOne: number): number => {
    const { after, exact } = whenOf(undefined);
    return Math.min(newOne, ...world.machines.map(m => world.place(m, world.askedOf(j), '', after, exact)).filter(isSpot).map(spot => spot.cost));
  };

  type EntryInit = MessageInitShape<typeof EntrySchema>;
  const needsYou = (): EntryInit[] => {
    const list: EntryInit[] = [];
    for (const m of world.machines) {
      const about = { subjectId: m.id, subjectName: m.name, providerName: m.provider ?? '' };
      if (m.state === 'stuck') list.push({ id: `stuck-${m.id}`, kind: 'still_charging', ...about, amount: usd(m.rate ?? 0), at: stamp(NOW - 4) });
      if (m.state === 'failed') list.push({ id: `failed-${m.id}`, kind: 'never_started', ...about, amount: usd(0), at: stamp(NOW - 2) });
      if (m.state === 'away') list.push({ id: `away-${m.id}`, kind: 'not_answering', ...about, at: stamp(m.lost ?? NOW) });
    }
    for (const j of world.jobs) if (j.ask) list.push({ id: `ask-${j.id}`, kind: 'agent_asks', subjectName: j.name, by: j.who, amount: usd(leastFor(j, j.ask)), operationId: `ask-${j.id}` });
    for (const ask of world.asks) {
      if (ask.state === 'waiting') list.push({ id: ask.id, kind: 'agent_asks', subjectId: ask.change.computerId || ask.id, subjectName: ask.who, by: ask.who, amount: usd(ask.most), detail: ask.reason, at: stamp(ask.at), operationId: ask.id });
    }
    for (const j of world.jobs) {
      const about = { subjectId: j.id, subjectName: j.name };
      if (j.rents?.needsYes) list.push({ id: `goes-on-${j.id}`, kind: 'rounds_end', ...about, amount: usd(world.mostFor(offer(j.rents.offer), j.dur) * 3), at: stamp(NOW - 60), operationId: `yes-${j.id}` });
      if (j.missed !== undefined) list.push({ id: `missed-${j.id}`, kind: 'round_missed', ...about, at: stamp(j.missed) });
    }
    if (world.badKey) list.push({ id: 'key', kind: 'key_refused', subjectId: providerId(world.badKey), subjectName: world.badKey, providerName: world.badKey, at: stamp(NOW - 30) });
    if (world.limit !== undefined && world.ledger().due > world.limit) list.push({ id: 'limit', kind: 'over_limit', amount: usd(world.limit) });
    if (!world.watcher && world.machines.some(m => m.kind === 'hour')) list.push({ id: 'guard', kind: 'nothing_watching', subjectId: world.here?.id ?? '', subjectName: world.here?.name ?? '' });
    const saving = world.savings().reduce((n, s) => n + s.month, 0);
    if (saving) list.push({ id: 'save', kind: 'saving', amount: usd(saving) });
    return list;
  };

  const routes = ({ service }: ConnectRouter) => {
    service(ComputersService, {
      listComputers: async () => {
        if (loading) {
          await new Promise<void>(resolve => { later(START_MS, resolve); });
          loading = false;
        }
        return { computers: world.machines.map(m => toComputer(world, m)), monthSoFar: usd(world.ledger().total), endedCount: world.ended.length, observedAt: stamp(NOW), joinUrl: 'https://bridge.example/setup', problems: world.servesTasks ? [] : [{ source: 'system-monitor', reason: 'It is not answering.' }] };
      },
      getComputer: ({ id }) => {
        // One that ended is off the list, but asked for by name the server still says that it ended.
        const over = world.machine(id) ? undefined : world.ended.find(e => e.machine.id === id);
        if (over) return { computer: toComputer(world, { ...over.machine, state: 'ended' }), history: [] };
        return { computer: toComputer(world, machine(id)), history: historyOf(world, machine(id)) };
      },
      updateComputer: request => {
        const m = machine(request.id);
        if (request.name !== undefined) m.name = request.name;
        if (request.neverSuggest !== undefined) m.neverSuggest = request.neverSuggest;
        if (request.neverRunTasks !== undefined) m.neverRun = request.neverRunTasks;
        if (request.agentsAllowed !== undefined) m.agentsBarred = !request.agentsAllowed;
        if (request.removeAfterTasks === false) delete m.going;
        if (request.removeAfterTasks) {
          world.empty(m, `${m.name} is going.`);
          m.going = { how: 'remove', copy: false };
        }
        return { computer: toComputer(world, m) };
      },
      setUpComputer: ({ id, what }) => {
        const m = machine(id);
        if (what === 'tasks' && !m.bare && (m.readOnly || m.ownLimit === 'look-only')) throw refuse(m.ownLimit ? 'a limit set on that computer keeps it from running tasks' : 'a limit set in Bridge keeps it from running tasks');
        m.settingUp = what === 'tasks' ? 'tasks' : 'system_monitor';
        later(1600, () => {
          delete m.settingUp;
          if (what === 'tasks') m.bare = false;
          else m.sm = true;
        });
        return { computer: toComputer(world, m) };
      },
      removeComputer: ({ id }) => {
        const m = machine(id);
        const busy = world.at(m.id);
        if (busy.length || !world.servesTasks) throw refuse(`it still has tasks: ${busy.map(j => j.name).join(', ')}`);
        world.forget(m);
        return {};
      },
    });
    service(RentalService, {
      listOffers: ({ need, duration, keep }) => {
        const minutes = minutesOf(duration) || 180;
        return { offers: world.offersFor({ cpu: need?.cores ?? 0, mem: toGb(need?.memoryBytes ?? 0n), vram: toGb(need?.gpuMemoryBytes ?? 0n) }, keep).map(o => toOffer(world, o, minutes)), pricesCheckedAt: stamp(NOW - 12), problems: world.pricesMissing.map(p => ({ source: providerId(p), reason: 'It is not answering.' })) };
      },
      reviewChange: ({ change }) => ({ review: reviewed(change) }),
      applyChange: ({ digest, idempotencyKey }) => {
        const operation = applied(digest, idempotencyKey);
        if (lost) {
          lost = false;
          throw new ConnectError('The connection was lost.', Code.Unavailable);
        }
        return { operation };
      },
      getOperation: ({ ref }) => {
        const ask = world.asks.find(one => ref.case === 'id' && one.id === ref.value);
        if (ask) return { operation: operationOf(ask) };
        const operation = done.get(ref.case === 'id' ? ref.value : answers.get(ref.value ?? '') ?? '');
        if (!operation) throw missing('change');
        return { operation };
      },
      listOperations: ({ computerId }) => ({ operations: [...world.asks.filter(ask => ask.state === 'waiting').map(operationOf), ...[...open.values()].map(live => live.operation), ...world.machines.filter(m => m.state === 'failed').map(neverStartedOf)].filter(o => !computerId || o.computerId === computerId) }),
      cancelOperation: ({ id }) => {
        const live = open.get(id);
        if (!live || live.operation.state !== OperationState.HELD) throw refuse('It has already begun.');
        live.undo?.();
        live.operation.state = OperationState.CANCELLED;
        open.delete(id);
        return { operation: live.operation };
      },
      answerRequest: ({ operationId, approve, offerId }) => {
        const ask = world.asks.find(one => one.id === operationId);
        if (ask) {
          const operation = answered(ask, approve, offerId);
          if (lost) {
            lost = false;
            throw new ConnectError('The connection was lost.', Code.Unavailable);
          }
          return { operation };
        }
        const j = job(operationId.replace(/^ask-/, ''));
        world.free(j, 'You said no to paying for it. It waits for a computer you own.');
        j.ask = 0;
        return { operation: create(OperationSchema, { id: operationId, state: OperationState.CANCELLED }) };
      },
      listEnded: ({ limit }) => ({ receipts: world.ended.slice(0, limit || undefined).map(e => toReceipt(world, e)) }),
      getReceipt: ({ rentalId }) => {
        const past = world.ended.find(e => e.id === rentalId);
        if (past) return { receipt: toReceipt(world, past) };
        const m = world.machines.find(x => `rental-${x.id}` === rentalId);
        if (!m) throw missing('rental');
        return { receipt: { rentalId, computerName: m.name, providerName: m.provider ?? '', startedAt: stamp(m.start ?? 0), cost: usd(world.spent(m)), basis: Basis.OUR_COUNT, gone: [{ kind: 'server' }], files: { state: m.state === 'stuck' ? 'copied' : 'waiting', place: world.here?.name ?? '' } } };
      },
    });
    service(WatchService, {
      getWatcher: () => ({ watcher: watcher() }),
      listCandidates: () => ({
        candidates: world.machines.filter(m => m.kind !== 'hour').map(m => ({
          computerId: m.id, name: m.name, kind: m.kind === 'own' ? 'own_computer' : world.at(m.id).some(j => j.always) ? 'server_with_website' : 'server', suggested: m.id === 'web', usable: !m.here && !world.down(m), reason: m.here ? 'this_computer' : world.down(m) ? 'not_answering' : '', keys: watcher().keys,
        })),
      }),
      chooseWatcher: ({ computerId }) => {
        world.watcher = computerId;
        world.record('watcher_changed', { id: computerId, name: world.machine(computerId)?.name ?? '' });
        return { watcher: watcher() };
      },
    });
    service(AccountsService, {
      listAccounts: () => ({ accounts: PROVIDERS.map(p => account(p)) }),
      connect: ({ providerId: id, permission }) => {
        const p = provider(id);
        const level = permission === Permission.RENT ? 'rent' : 'look';
        const joined = world.places.includes(p) && world.badKey !== p;
        if (joined && (level === 'look' || p === 'Kite')) {
          world.allowed[p] = level;
          return { account: account(p) };
        }
        later(STEP_MS * 2, () => { world.connect(p, level); });
        return { account: { ...account(p, permission), keyState: 'missing' }, keyPromptUrl: `${world.keyPage === 'here' ? '/embedded/onboarding' : 'https://onboarding.example'}/keys/${id}` };
      },
      checkAccount: ({ providerId: id }) => {
        const p = provider(id);
        return { account: account(p), found: world.machines.filter(m => m.found && m.provider === p).map(m => ({ computerId: m.id, name: m.name, summary: `${String(m.cores)} cores, ${String(m.mem)} GB memory`, monthly: usd(m.month ?? 0) })) };
      },
      reviewDisconnect: ({ providerId: id }) => {
        const p = provider(id);
        return { consequences: consequencesAt(p), blockedReason: world.machines.some(m => m.provider === p && m.kind === 'hour') ? `Something from ${p} is still on. End it first.` : '' };
      },
      disconnect: ({ providerId: id }) => {
        world.disconnect(provider(id));
        return { account: account(provider(id)) };
      },
      getLimit: () => ({ limit: spending() }),
      setLimit: ({ monthly }) => {
        world.limit = monthly ? Number(monthly.micros) / 1e6 : undefined;
        return { limit: spending() };
      },
      listAgentAllowances: () => (world.treasury === 'away' ? { unavailableReason: 'Treasury does not answer, so agents cannot spend anything now.' }
        : world.session !== 'proven' ? { unavailableReason: 'Sign in with your password to see what agents may spend.', signInNeeded: true }
          : { allowances: Object.entries(world.agents).map(([name, agent]) => allowance(name, agent)) }),
      setAgentAllowance: ({ agentId, weekly, askAbove, enabled }) => {
        const [name, agent] = Object.entries(world.agents).find(([, one]) => one.id === agentId) ?? [];
        if (!name || !agent) throw missing('agent');
        const [limit, above] = [weekly, askAbove].map(money => Number(money?.micros ?? 0n) / 1e6);
        if (limit === undefined || above === undefined || above > limit) throw refuse('It must ask within its week.');
        Object.assign(agent, { on: enabled, limit, above });
        return { allowance: allowance(name, agent) };
      },
    });
    service(CostsService, {
      getMonth: () => {
        const { rows, total, spare, due, days } = world.ledger();
        const evidence: Record<string, MessageInitShape<typeof SavingSchema>['evidence']> = {
          unused_computer: [{ kind: 'idle_days', days: 23 }],
          smaller: [{ kind: 'cpu', peak: 3, has: 8, smallerHas: 4, days: 30 }, { kind: 'memory', peak: Number(gb(9)), has: Number(gb(32)), smallerHas: Number(gb(16)), days: 30 }],
        };
        const changes: Record<string, MessageInitShape<typeof ChangeSchema>> = {
          smaller: { computerId: 'tests', action: { case: 'moveToSmaller', value: { offerId: SMALLER.id, startAt: stamp(NIGHT) } } },
        };
        return {
          month: '2026-06', timeZone: world.zone, soFar: usd(total), likely: usd(due), unused: usd(spare), checkedThrough: '2026-06-17', observedAt: stamp(NOW), nothingConnected: world.places.length === 0 && total === 0,
          days: days.map((d, i) => ({ date: `2026-06-${String(i + 1).padStart(2, '0')}`, used: usd(d.used), unused: usd(d.spare), basis: i === TODAY - 1 ? Basis.OUR_COUNT : Basis.PROVIDER_USAGE, shares: d.shares.map(s => ({ rowId: s.id, name: s.name, cost: usd(s.cost) })) })),
          rows: rows.map(r => ({ id: r.id, ...(r.id === LEFT_DISK && r.provider ? { providerUrl: `https://${providerId(r.provider)}.example/disks` } : {}), name: r.name, providerId: providerId(r.provider), providerName: r.provider ?? '', soFar: usd(r.soFar), unused: usd(r.spare), ...(r.month ? { monthly: usd(r.month) } : {}), basis: r.provider && r.provider === world.badKey ? Basis.OUR_COUNT : Basis.PROVIDER_USAGE, state: r.state, rentals: r.rentals })),
          savings: world.savings().map(s => {
            // Only what we rented can be deleted here, and never a disk.
            if (s.id === LEFT_ADDRESS) return { id: s.id, kind: s.kind, subjectId: s.id, monthly: usd(s.month), evidence: [{ kind: 'ended', endedAt: stamp(-66 * 1440) }], change: { action: { case: 'deleteLeftover', value: { leftoverId: s.id } } } };
            const change = changes[s.kind];
            return { id: s.id, kind: s.kind, subjectId: s.machine?.id ?? s.id, subjectName: s.machine?.name ?? '', monthly: usd(s.month), evidence: evidence[s.kind] ?? [], ...(change ? { change } : {}) };
          }),
          keep: world.machine('web') ? [{ computerId: 'web', name: 'Web server', pays: usd(14), today: usd(21) }] : [],
        };
      },
    });
    service(ActivityService, {
      listActivity: () => ({
        needsYou: needsYou(),
        happened: world.events.map(e => ({ id: e.id, kind: e.kind, subjectId: e.subjectId, subjectName: e.name, providerName: e.provider ?? '', at: stamp(e.at), detail: e.detail ?? '', by: e.by ?? 'person', ...(e.amount === undefined ? {} : { amount: usd(e.amount) }) })),
      }),
      getNotices: () => ({ notices: world.notices }),
      setNotices: ({ notices }) => {
        if (notices) world.notices = { needsYou: notices.needsYou, rentalEnded: notices.rentalEnded, savings: notices.savings };
        return { notices: world.notices };
      },
    });
    service(TaskService, {
      listTasks: ({ computerId }) => ({ tasks: world.jobs.filter(j => !computerId || j.on === computerId).map(j => toTask(world, j)), observedAt: stamp(NOW), unreadApps: world.unread }),
      getTask: ({ id }) => ({ task: toTask(world, job(id)) }),
      listKinds: () => ({
        kinds: KINDS.map(k => ({
          id: k.id, name: k.name, icon: k.icon, need: needFor(k), takes: k.takes, gives: k.gives, alwaysOn: k.always === true, typed: k.id === 'other',
          inputs: k.id === 'chat' ? [{ id: 'model', label: 'Which model', type: 'choice', required: true, choices: MODELS.map(([id, name, vram]) => ({ id, name, need: needFor({ ...k, vram, mem: modelMemory(vram) }) })) }] : [],
        })),
      }),
      estimate: () => ({ need: needFor({ cpu: 4, mem: 16, vram: 0, dur: 60, basis: NeedBasis.GUESS, runs: 0 }) }),
      findPlaces: ({ spec, taskId, includeOffers }) => ({ placements: placements(spec, taskId, includeOffers) }),
      findRentalChange: ({ taskId, wish }) => {
        const j = job(taskId);
        const m = world.machine(j.on);
        if (j.rents && (wish.case === 'restoreRound' || wish.case === 'goOn')) {
          const add = wish.case === 'restoreRound' ? [wish.value] : [0, 1, 2].map(day => stamp(MONTH_ENDS + 120 + day * 1440));
          return { rentalChange: { action: { case: 'changeRounds', value: { approvalId: `yes-${j.id}`, add } } } };
        }
        if (m?.kind !== 'hour') return {};
        if (wish.case === 'keepGoing') return { rentalChange: { computerId: m.id, action: { case: 'changeEnd', value: { endsAt: stamp((m.last ?? NOW) + minutesOf(wish.value) - (m.done ? 10 : 0)) } } } };
        if (wish.case !== 'reschedule' || wish.value.start.case !== 'at') return {};
        const spot = world.place(m, world.askedOf(j), j.id, unstamp(wish.value.start.value), true);
        return isSpot(spot) && spot.cost ? { rentalChange: { computerId: m.id, action: { case: 'changeEnd', value: { endsAt: stamp(spot.end) } } } } : {};
      },
      planTask: ({ idempotencyKey, spec, computerId, rentalDigest }) => {
        const before = answers.get(idempotencyKey);
        const known = before === undefined ? undefined : world.job(before);
        if (known) return { task: toTask(world, known) };
        const asked = askedFrom(spec, 'You');
        const kind = KINDS.find(k => k.id === spec?.kindId);
        const j: Job = {
          id: world.fresh('made'), name: spec?.title ?? '', kindId: spec?.kindId ?? '', on: '', start: 0, dur: asked.always ? 1e6 : asked.dur, always: asked.always, cpu: asked.cpu, mem: asked.mem, vram: asked.vram, who: 'You',
          repeats: asked.repeats as Repeats, skipped: [], takes: spec?.files?.sendPath || (kind?.takes ?? ''), gives: spec?.files?.returnPath || (kind?.gives ?? ''), ...(spec?.command ? { command: spec.command.argv } : {}),
        };
        if (computerId || rentalDigest) seat(j, computerId, rentalDigest, idempotencyKey, spec?.when);
        world.jobs.push(j);
        world.settle(world.machine(j.on));
        answers.set(idempotencyKey, j.id);
        return { task: toTask(world, j) };
      },
      updateTask: request => {
        const known = answers.get(request.idempotencyKey);
        const j = known === undefined ? update(request) : job(request.id);
        answers.set(request.idempotencyKey, j.id);
        return { task: toTask(world, j) };
      },
      startTrial: () => {
        const trial = create(TrialSchema, { id: world.fresh('trial'), state: 'running', endsAt: stamp(NOW + 5) });
        trials.set(trial.id, trial);
        later(1500, () => { trials.set(trial.id, create(TrialSchema, { id: trial.id, state: 'measured', measured: needFor({ cpu: 4, mem: 8, vram: 8, dur: 90, basis: NeedBasis.MEASURED, runs: 0 }) })); });
        return { trial };
      },
      getTrial: ({ id }) => {
        const trial = trials.get(id);
        if (!trial) throw missing('trial');
        return { trial };
      },
    });
    service(PairingService, {
      issuePairingCode: () => {
        if (!pairing.issued) later(1800, () => { pairing.waiting = !world.machine('office'); });
        pairing.issued = true;
        return { code: '7K4 M2Q', expiresAt: stamp(NOW + 10) };
      },
      listPairingRequests: () => ({
        requests: pairing.waiting && !pairing.decided ? [{ id: `join-${String(pairing.round)}`, name: 'Office Mac mini', os: 'darwin', arch: 'arm64', status: PairingRequestStatus.PENDING, confirmationWords: ['amber', 'river', 'nine'], ...(pairing.like ? { looksLikeNodeId: `node-${pairing.like.id}`, looksLikeNodeName: pairing.like.name } : {}) }] : [],
        presets: [{ name: 'See it', scopes: ['readings.read'] }, { name: 'Run tasks on it', scopes: ['readings.read', 'tasks.run'] }, { name: 'Everything', scopes: ['*'] }],
      }),
      approvePairing: ({ approve, scopes, sameComputerAsNodeId }) => {
        if (approve) pairing.decided = true;
        // The next code can be typed on the same computer again.
        else Object.assign(pairing, { issued: false, waiting: false, round: pairing.round + 1 });
        const before = world.machines.find(m => sameComputerAsNodeId === `node-${m.id}`);
        if (approve && before) {
          if (!world.down(before)) throw refuse(`${before.name} is answering, so this is another computer.`);
          delete before.state;
        } else if (approve) world.addMini(!scopes.includes('*'));
        return { nodeId: approve ? before ? sameComputerAsNodeId : 'node-office' : '', status: approve ? PairingRequestStatus.APPROVED : PairingRequestStatus.REJECTED };
      },
    });
  };

  const transport = createRouterTransport(routes, {
    transport: { interceptors: [next => request => {
      calls.push(request.method.name);
      if (!world.servesTasks && request.service.typeName === TaskService.typeName) throw new ConnectError('404 page not found', Code.Unimplemented);
      if (visitor() && (request.service.typeName === TaskService.typeName || ['CheckAccount', 'ListPairingRequests'].includes(request.method.name))) throw new ConnectError('sign in to see this', Code.Unauthenticated);
      if (world.session !== 'proven' && MONEY.includes(request.method.name)) throw new ConnectError('sign in to show this is you', Code.Unauthenticated);
      return next(request);
    }] },
  });
  return {
    transport,
    controls: {
      loseNextAnswer: () => { lost = true; },
      turnDownNextPress: () => { turnDown = true; },
      raisePrices: by => { markup *= by; },
      calls,
      filesAreHome: () => {
        for (const { operation } of open.values()) {
          const [copy, ask] = operation.steps;
          if (copy?.state !== 'working' || !ask) continue;
          copy.state = 'done';
          ask.state = 'working';
        }
      },
      someoneJoins: like => {
        pairing.waiting = true;
        pairing.like = like === undefined ? undefined : machine(like);
      },
    },
  };
}
