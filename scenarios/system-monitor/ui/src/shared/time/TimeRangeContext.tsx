import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';

interface TimeRangeOption {
  key: string;
  label: string;
  seconds: number;
  since: string;
  until: string;
}

export const TIME_RANGE_OPTIONS = [
  { key: '15m', label: '15 minutes', seconds: 15 * 60, since: '15m ago', until: 'now' },
  { key: '1h', label: '1 hour', seconds: 60 * 60, since: '1h ago', until: 'now' },
  { key: '6h', label: '6 hours', seconds: 6 * 60 * 60, since: '6h ago', until: 'now' },
  { key: '24h', label: '24 hours', seconds: 24 * 60 * 60, since: '24h ago', until: 'now' },
] as const satisfies readonly TimeRangeOption[];

export type TimeRange = (typeof TIME_RANGE_OPTIONS)[number];
export type TimeRangeKey = TimeRange['key'];

export function isTimeRangeKey(key: string): key is TimeRangeKey {
  return TIME_RANGE_OPTIONS.some(option => option.key === key);
}

interface TimeRangeContextValue {
  range: TimeRange;
  setRange: (key: TimeRangeKey) => void;
  paused: boolean;
  setPaused: (paused: boolean) => void;
}

const defaultTimeRange: TimeRange = (() => {
  const option = TIME_RANGE_OPTIONS.find((candidate) => candidate.key === '1h');
  if (!option) throw new Error('Time range options must include the default 1h window');
  return option;
})();
const TimeRangeContext = createContext<TimeRangeContextValue | null>(null);

export function TimeRangeProvider({ children }: { children: ReactNode }) {
  const [range, setRangeValue] = useState<TimeRange>(defaultTimeRange);
  const [paused, setPaused] = useState(false);
  const setRange = useCallback((key: TimeRangeKey) => {
    const next = TIME_RANGE_OPTIONS.find(option => option.key === key);
    if (!next) throw new Error(`Unknown time range: ${key}`);
    setRangeValue(next);
  }, []);
  const value = useMemo<TimeRangeContextValue>(() => ({
    range,
    setRange,
    paused,
    setPaused,
  }), [paused, range, setRange]);
  return <TimeRangeContext.Provider value={value}>{children}</TimeRangeContext.Provider>;
}

export function useTimeRange(): TimeRangeContextValue {
  const context = useContext(TimeRangeContext);
  if (!context) throw new Error('useTimeRange must be used within TimeRangeProvider');
  return context;
}
