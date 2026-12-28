import { useMemo } from 'react';
import { useCompute } from './context.js';
import { Pick } from './primitives.js';

const HALF_HOUR = 30 * 60_000;
const AHEAD = 48 * 3_600_000;

interface PickTimeProps {
  value: Date;
  /** The earliest that may be picked. A little after now when left out. */
  from?: Date;
  onChange: (value: Date) => void;
}

/** Every half hour of the next two days, each said with its day. */
export function PickTime({ value, from, onChange }: PickTimeProps) {
  const { f, w, now } = useCompute();
  const times = useMemo(() => {
    const first = Math.ceil((from?.getTime() ?? now.getTime() + 10 * 60_000) / HALF_HOUR) * HALF_HOUR;
    const list: number[] = [];
    for (let time = first; time < now.getTime() + AHEAD; time += HALF_HOUR) list.push(time);
    if (!list.includes(value.getTime())) list.push(value.getTime());
    return list.sort((a, b) => a - b);
  }, [from, now, value]);
  return (
    <Pick
      label={w.task.startAt}
      value={String(value.getTime())}
      options={times.map(time => ({ value: String(time), label: f.when(new Date(time)) }))}
      onChange={next => { onChange(new Date(Number(next))); }}
    />
  );
}
