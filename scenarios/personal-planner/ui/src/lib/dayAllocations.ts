import type { Allocation } from "../api/calendar";

export function projectDayAllocations(allocations: readonly Allocation[] = []) {
  const dated = allocations.filter((allocation) => allocation.dated);
  const intervals = allocations
    .filter((allocation) => !allocation.dated)
    .map((entry) => ({ entry, start: entry.startMinutes, end: entry.startMinutes + entry.durationMinutes + (entry.setupMinutes ?? 0) }));
  const timed = placeTimelineLanes(intervals);
  return {
    dated,
    timed,
    startHour: Math.min(9, Math.floor((timed[0]?.start ?? 540) / 60)),
    endHour: timed.reduce((hour, item) => Math.max(hour, Math.ceil(item.end / 60)), 19),
    laneCount: timed.reduce((lanes, item) => Math.max(lanes, item.lane + 1), 1),
  };
}

export function placeTimelineLanes<T extends { start: number; end: number }>(intervals: readonly T[]) {
  const laneEnds: number[] = [];
  const ordered = [...intervals].sort((left, right) => left.start - right.start || right.end - left.end);
  return ordered.map((item) => {
    const availableLane = laneEnds.findIndex((end) => end <= item.start);
    const lane = availableLane === -1 ? laneEnds.length : availableLane;
    laneEnds[lane] = item.end;
    return { ...item, lane };
  });
}
