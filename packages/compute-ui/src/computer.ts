import type { Computer, Hardware, Reading } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState, Tenure } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Format } from './format.js';
import { toDate } from './format.js';
import type { Words } from './words/index.js';

/** What every sentence about a computer needs. */
export interface Say {
  f: Format;
  w: Words;
  now: Date;
}

export type Tone = 'plain' | 'calm' | 'hot';
export type Part = 'cpu' | 'memory' | 'graphics' | 'disk';

/** A reading older than this is history. It is never shown as now. */
const FRESH_MS = 3 * 60_000;
/** An unused computer is worth a red label after two weeks, not after a quiet weekend. */
const IDLE_DAYS = 14;

export const isRented = (c: Computer): boolean => c.tenure !== Tenure.OWNED && c.tenure !== Tenure.UNSPECIFIED;

/** Not working for the person right now, so its picture is greyed and it takes no tasks. */
export const isDown = (c: Computer): boolean =>
  [ComputerState.NOT_ANSWERING, ComputerState.ENDING, ComputerState.STILL_CHARGING, ComputerState.NEVER_STARTED,
    ComputerState.PARKING, ComputerState.PARKED, ComputerState.ENDED].includes(c.state);

/** It has joined, and Bridge only lets this one look at it. */
export const looksOnly = (c: Computer): boolean => c.nodeId !== '' && !c.thisComputer && ['none', 'read'].includes(c.grantLevel);
export const canTakeTasks = (c: Computer): boolean => c.state === ComputerState.ON && c.nodeId !== '' && !looksOnly(c);

/** One that is ending still runs, so its readings stay true until it stops sending them. */
const SENDS_NOTHING = [ComputerState.PLANNED, ComputerState.NOT_ANSWERING, ComputerState.NEVER_STARTED, ComputerState.PARKED, ComputerState.ENDED];

export const freshReading = (c: Computer, now: Date): Reading | undefined => {
  const at = c.reading?.at;
  if (!at || SENDS_NOTHING.includes(c.state)) return undefined;
  return now.getTime() - toDate(at).getTime() <= FRESH_MS ? c.reading : undefined;
};

/** How much of this part is in use, or undefined when nobody knows. */
export function usedPercent(reading: Reading | undefined, hardware: Hardware | undefined, part: Part): number | undefined {
  if (!reading || !hardware) return undefined;
  const share = (used: bigint | undefined, whole: bigint): number | undefined =>
    used === undefined || whole <= 0n ? undefined : Math.min(100, (Number(used) / Number(whole)) * 100);
  switch (part) {
    case 'cpu': return reading.cpuPercent === undefined ? undefined : Math.min(100, reading.cpuPercent);
    case 'memory': return share(reading.memoryUsedBytes, hardware.memoryBytes);
    case 'graphics': return share(reading.gpuMemoryUsedBytes, hardware.gpuMemoryBytes);
    case 'disk': return share(reading.diskUsedBytes, hardware.diskBytes);
  }
}

export const partsOf = (hardware: Hardware | undefined): Part[] =>
  hardware && hardware.gpuMemoryBytes > 0n ? ['cpu', 'memory', 'graphics', 'disk'] : ['cpu', 'memory', 'disk'];

/** "RTX 4080 · 24 cores · 64 GB memory". A part nobody told us about is left out. */
export function specs(hardware: Hardware | undefined, { f, w }: Say): string {
  if (!hardware) return '';
  return f.dots([
    hardware.gpuName,
    hardware.cores > 0 ? w.size.cores(hardware.cores, f.number(hardware.cores)) : '',
    hardware.memoryBytes > 0n ? w.size.memory(f.bytes(hardware.memoryBytes)) : '',
  ]);
}

/** Who rents it out, and where it stands. The same size in two places is two offers. */
export const whence = (offer: { providerName: string; regionName: string }, { f, w }: Say): string =>
  f.dots([w.computer.from(offer.providerName), offer.regionName]);

export function terms(c: Computer, { f, w }: Say): string {
  if (!isRented(c)) return w.computer.yours;
  const price = c.rental?.price;
  const byMonth = c.tenure !== Tenure.UNTIL;
  if (byMonth && price?.monthly) return w.computer.aMonth(f.money(price.monthly));
  if (price?.hourly) return w.computer.anHour(f.money(price.hourly));
  if (price?.monthly) return w.computer.aMonth(f.money(price.monthly));
  return w.computer.noPrice;
}

const running = (c: Computer) => c.tasks.filter(t => t.state === 'running' || t.state === 'always_on');

/** The one label on a computer: what it is doing, or what is wrong with it. */
export function pill(c: Computer, say: Say): { text: string; tone: Tone } {
  const { f, w } = say;
  const s = w.state;
  const calm = (text: string) => ({ text, tone: 'calm' as const });
  const hot = (text: string) => ({ text, tone: 'hot' as const });
  const plain = (text: string) => ({ text, tone: 'plain' as const });
  switch (c.state) {
    case ComputerState.PLANNED: return calm(c.rental?.startsAt ? s.starts(f.when(c.rental.startsAt)) : s.starting);
    case ComputerState.STARTING: return calm(s.starting);
    case ComputerState.NEVER_STARTED: return hot(s.neverStarted);
    case ComputerState.NOT_ANSWERING: return hot(s.notAnswering);
    case ComputerState.ENDING: return calm(s.ending);
    case ComputerState.STILL_CHARGING: return hot(s.stillCharging);
    case ComputerState.PARKING: return calm(s.parking);
    case ComputerState.PARKED: return calm(s.parked);
    case ComputerState.RETURNING: return calm(s.returning);
    case ComputerState.ENDED: return calm(s.ended);
    case ComputerState.LEAVING: {
      const at = c.leaving?.aboutAt;
      if (!at) return plain(s.ending);
      const when = f.when(at);
      return plain(c.leaving?.how === 'park' ? s.parksAbout(when) : c.leaving?.how === 'remove' ? s.leavesAbout(when) : s.endsAbout(when));
    }
    default: break;
  }
  if (c.rental?.endsAt) return plain((c.rental.endsWhenTasksFinish ? s.endsAbout : s.endsAt)(f.when(c.rental.endsAt)));
  if (c.idleDays !== undefined && isWasted(c)) return hot(s.notUsed(c.idleDays, f.number(c.idleDays)));
  const busy = running(c);
  if (busy.some(t => t.alwaysOn)) return plain(s.alwaysOn);
  if (busy.length) return plain(s.busy);
  return c.tasksKnown ? calm(s.ready) : calm(s.on);
}

export const isBusy = (c: Computer): boolean => running(c).length > 0;

/** A computer paid for and unused for days still shows, because it costs money. */
const isWasted = (c: Computer): boolean => c.idleDays !== undefined && c.idleDays >= IDLE_DAYS;

/** On, with nothing to do and nothing to say, so a long list can fold it away. */
export const isIdle = (c: Computer): boolean =>
  c.state === ComputerState.ON && c.tasksKnown && c.tasks.length === 0 && !c.thisComputer && !isWasted(c);

/** What it is doing now, or next. */
export function doing(c: Computer, say: Say): string {
  const { f, w } = say;
  if (c.state === ComputerState.NOT_ANSWERING) return seen(c, say);
  if (!c.tasksKnown) return w.computer.tasksUnknown;
  const now = running(c)[0];
  if (now) return now.title;
  const next = c.tasks
    .flatMap(t => (t.startsAt && toDate(t.startsAt) > say.now ? [{ title: t.title, at: t.startsAt }] : []))
    .sort((a, b) => Number(a.at.seconds - b.at.seconds))[0];
  return next ? w.computer.nextTask(next.title, f.when(next.at)) : w.computer.nothingPlanned;
}

export function seen(c: Computer, { f, w, now }: Say): string {
  switch (c.state) {
    case ComputerState.PLANNED: return w.computer.notStarted;
    case ComputerState.STARTING: return w.state.starting;
    case ComputerState.PARKED: return w.state.parked;
    default: break;
  }
  if (!c.lastSeenAt) return w.computer.neverJoined;
  return c.state !== ComputerState.NOT_ANSWERING && now.getTime() - toDate(c.lastSeenAt).getTime() <= FRESH_MS
    ? w.computer.seenNow
    : w.computer.lastSeen(f.when(c.lastSeenAt));
}

/** Said in place of the meters when there is no reading to show. */
export function noReading(c: Computer, { w }: Say): string {
  if (c.state === ComputerState.PARKED || c.state === ComputerState.PARKING) return w.computer.filesKept;
  if ([ComputerState.PLANNED, ComputerState.STARTING, ComputerState.RETURNING].includes(c.state)) return w.computer.readingSoon;
  return w.computer.noReading;
}

export const providerOf = (c: Computer, w: Words): string => c.rental?.providerName || w.gate.provider;

/** Compute Manager's own computer, by its name. */
export const hereName = (computers: readonly Computer[] | undefined, w: Words): string =>
  computers?.find(c => c.thisComputer)?.name || w.common.thisComputer;
