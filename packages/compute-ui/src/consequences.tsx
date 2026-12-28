import type { Consequence } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ArrowRightLeft, CircleHelp, Clock, HardDrive } from 'lucide-react';
import { useSay } from './computers.js';
import { toMs } from './format.js';
import { Note } from './primitives.js';

/** Where a task goes, in one short line. */
export function useFate(): (item: Consequence) => string {
  const { f, w } = useSay();
  return item => {
    if (item.kind === 'task_moves') return item.at ? w.end.movesToAt(item.destination, f.when(item.at)) : w.end.movesTo(item.destination);
    switch (item.kind) {
      case 'task_ends': return w.task.wontFinish;
      case 'task_stays': return w.end.staysThere;
      case 'task_starts_over': return item.destination ? w.end.startsOverOn(item.destination) : w.end.startsOverThere;
      case 'task_misses': return item.at ? w.end.missesTime(f.when(item.at)) : w.end.staysThere;
      case 'task_may_repeat': return w.end.mayRepeat;
      default: return w.end.waits;
    }
  };
}

/** The other tasks a change would touch. */
export function Consequences({ items }: { items: readonly Consequence[] }) {
  const fate = useFate();
  return items.filter(item => item.kind.startsWith('task_')).map(item => (
    <Note key={`${item.kind}${item.subjectId}`} icon={item.kind === 'task_moves' ? ArrowRightLeft : Clock}><b>{item.subject}</b>. {fate(item)}</Note>
  ));
}

/** What to know about the money: what else costs some, what the limit can't count, and when it ends by itself. */
export function AlsoKnow({ items }: { items: readonly Consequence[] }) {
  const { f, w } = useSay();
  return items.map(item => {
    if (item.kind === 'stays_yours') {
      return <Note key={item.subjectId} icon={HardDrive}>{item.monthly ? w.change.staysYoursFor(item.subject, f.money(item.monthly)) : w.change.staysYours(item.subject)}</Note>;
    }
    if (item.kind === 'ends_without_tasks') return item.takes && <Note key={item.kind} icon={Clock}>{w.change.endsWithoutTasks(f.span(toMs(item.takes)))}</Note>;
    return item.kind === 'price_unknown' ? <Note key={item.subjectId} icon={CircleHelp}>{w.change.unpriced(item.subject)}</Note> : null;
  });
}
