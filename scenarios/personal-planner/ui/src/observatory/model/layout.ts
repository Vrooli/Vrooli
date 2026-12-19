/**
 * Geometry helpers for time grids: overnight spill-over and side-by-side lanes
 * for overlapping blocks.
 */
import { addDays, MINUTES_PER_DAY, type IsoDate } from "./time";

export type Timed = { date: IsoDate; start: number; end: number };

/** The part of an item that falls on `date`; items may run past midnight (end > 1440). */
export type Segment<T> = { item: T; start: number; end: number; continues: boolean; fromPreviousDay: boolean };

export function segmentsOn<T extends Timed>(items: readonly T[], date: IsoDate): Segment<T>[] {
  const previous = addDays(date, -1);
  const out: Segment<T>[] = [];
  for (const item of items) {
    if (item.date === date) out.push({ item, start: item.start, end: Math.min(item.end, MINUTES_PER_DAY), continues: item.end > MINUTES_PER_DAY, fromPreviousDay: false });
    else if (item.date === previous && item.end > MINUTES_PER_DAY) out.push({ item, start: 0, end: item.end - MINUTES_PER_DAY, continues: false, fromPreviousDay: true });
  }
  return out;
}

export type Laned<T> = T & { lane: number; lanes: number };

/** Greedy lanes: each block takes the first lane free at its start; `lanes` is the width of its overlap group. */
export function laneLayout<T extends { start: number; end: number }>(items: readonly T[]): Laned<T>[] {
  const sorted = [...items].sort((a, b) => a.start - b.start || b.end - a.end);
  const laneEnds: number[] = [];
  const placed = sorted.map((it) => {
    let lane = laneEnds.findIndex((end) => end <= it.start);
    if (lane < 0) { lane = laneEnds.length; laneEnds.push(0); }
    laneEnds[lane] = it.end;
    return { ...it, lane, lanes: 1 };
  });
  for (const it of placed) {
    it.lanes = Math.max(...placed.filter((o) => o.start < it.end && o.end > it.start).map((o) => o.lane)) + 1;
  }
  return placed;
}

/** Open gaps of at least `minGap` minutes between busy spans, from `from` to `until`. */
export function freeGaps(busy: ReadonlyArray<readonly [number, number]>, from: number, until: number, minGap = 20): Array<[number, number]> {
  const spans = [...busy].sort((a, b) => a[0] - b[0]);
  const out: Array<[number, number]> = [];
  let cursor = from;
  for (const [s, e] of spans) {
    if (s >= until) break;
    if (s - cursor >= minGap) out.push([cursor, s]);
    cursor = Math.max(cursor, e);
  }
  if (until - cursor >= minGap) out.push([cursor, until]);
  return out;
}
